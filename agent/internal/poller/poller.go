// Package poller collects every host on a fixed interval and keeps the latest
// snapshot of each, so API requests never wait on a slow host.
package poller

import (
	"context"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/lostb053/Argus100/agent/internal/collect"
	"github.com/lostb053/Argus100/agent/internal/health"
)

// Target is one host to poll.
type Target struct {
	Name      string
	Collector collect.Collector
	// Second is another route to the same host, or nil. It is polled every time
	// too, to compare the routes, and its data is used when Collector fails.
	Second collect.Collector
}

func (t Target) collectors() []collect.Collector {
	if t.Second == nil {
		return []collect.Collector{t.Collector}
	}
	return []collect.Collector{t.Collector, t.Second}
}

// Local reports whether this is the machine the agent runs on.
func (t Target) Local() bool { return t.Collector.Source() == collect.SourceLocal }

// Folders returns a way to look into the machine's folders, or nil.
func (t Target) Folders() collect.FolderReader {
	for _, c := range t.collectors() {
		if r, ok := c.(collect.FolderReader); ok {
			return r
		}
	}
	return nil
}

// Starter returns a way to start things there, or nil.
func (t Target) Starter() collect.Starter {
	for _, c := range t.collectors() {
		if s, ok := c.(collect.Starter); ok {
			return s
		}
	}
	return nil
}

// Keys returns a way to change which SSH keys the machine lets in, or nil.
func (t Target) Keys() collect.KeyWriter {
	for _, c := range t.collectors() {
		if w, ok := c.(collect.KeyWriter); ok {
			return w
		}
	}
	return nil
}

// Close closes every route.
func (t Target) Close() {
	for _, c := range t.collectors() {
		_ = c.Close()
	}
}

// Result is the outcome of one poll, for the reliability log.
type Result struct {
	Host   string
	Source string
	At     time.Time
	Took   time.Duration
	Err    error // nil when the poll succeeded
	// Reconnected is true when the route's connection had been lost and was set
	// up again during this poll.
	Reconnected bool
	// Snapshot is what it collected, or nil.
	Snapshot *collect.Snapshot
}

// connector is implemented by collectors that hold a connection.
type connector interface {
	// Connects returns how many connections have been set up so far.
	Connects() int64
}

// Poller runs the collectors and caches their results.
type Poller struct {
	targets  []Target
	interval time.Duration
	timeout  time.Duration
	log      *slog.Logger
	now      func() time.Time
	record   func(Result)
	annotate func([]collect.Snapshot)

	mu     sync.RWMutex
	latest map[string]*collect.Snapshot
	drives map[string]driveState
	units  map[string]unitState
}

const (
	// drivesEvery is how often SMART data is read. It changes slowly.
	drivesEvery = 30 * time.Minute
	// drivesTimeout is longer than a poll's: every drive is asked in turn.
	drivesTimeout = 60 * time.Second
	// unitsEvery is how often containers and services are listed.
	unitsEvery   = time.Minute
	unitsTimeout = 20 * time.Second
)

type unitState struct {
	units []collect.Unit
	err   string
}

type driveState struct {
	drives []collect.Drive
	at     *time.Time
	err    string
}

// New returns a poller. timeout bounds each single collection.
func New(targets []Target, interval, timeout time.Duration, log *slog.Logger) *Poller {
	return &Poller{
		targets:  targets,
		interval: interval,
		timeout:  timeout,
		log:      log,
		now:      time.Now,
		latest:   map[string]*collect.Snapshot{},
		drives:   map[string]driveState{},
		units:    map[string]unitState{},
	}
}

// OnResult sets a function called after every poll, from the polling goroutines.
// Set it before Run.
func (p *Poller) OnResult(f func(Result)) { p.record = f }

// OnRead sets a function that adds to the snapshots whenever they are read. It
// must not change what they point to. Set it before Run.
func (p *Poller) OnRead(f func([]collect.Snapshot)) { p.annotate = f }

// Run polls every target until ctx is cancelled, then closes the collectors.
func (p *Poller) Run(ctx context.Context) {
	var wg sync.WaitGroup
	for _, t := range p.targets {
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer t.Close()
			ticker := time.NewTicker(p.interval)
			defer ticker.Stop()
			var lastDrives, lastUnits time.Time
			// A tick comes a moment early as often as late. Without some slack,
			// what is due every minute would wait for the tick after it.
			due := func(last time.Time, every time.Duration) bool {
				return p.now().Sub(last) >= every-p.interval/2
			}
			for {
				p.PollOnce(ctx, t)
				if due(lastDrives, drivesEvery) {
					lastDrives = p.now()
					p.PollDrives(ctx, t)
				}
				if due(lastUnits, unitsEvery) {
					lastUnits = p.now()
					p.PollUnits(ctx, t)
				}
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
				}
			}
		}()
	}
	wg.Wait()
}

// outcome is what one route's poll gave.
type outcome struct {
	source      string
	snap        *collect.Snapshot
	err         error
	took        time.Duration
	reconnected bool
}

// PollOnce collects one target and stores the result. On failure the previous
// data is kept, marked stale, so a client still sees the last known state.
func (p *Poller) PollOnce(ctx context.Context, t Target) {
	cctx, cancel := context.WithTimeout(ctx, p.timeout)
	defer cancel()

	start := p.now()
	routes := t.collectors()
	outcomes := make([]outcome, len(routes))
	var wg sync.WaitGroup
	for i, c := range routes {
		wg.Go(func() { outcomes[i] = p.poll(cctx, c) })
	}
	wg.Wait()

	best := outcomes[0]
	for _, o := range outcomes {
		if o.err != nil && ctx.Err() != nil {
			return // shutting down, not a host failure
		}
		if best.err != nil && o.err == nil {
			best = o
		}
	}
	for _, o := range outcomes {
		if p.record != nil {
			// The same time on every route is what lets the log compare them.
			p.record(Result{Host: t.Name, Source: o.source, At: start, Took: o.took, Err: o.err, Reconnected: o.reconnected, Snapshot: o.snap})
		}
	}
	p.store(t.Name, best, outcomes, start)
}

func (p *Poller) poll(ctx context.Context, c collect.Collector) outcome {
	before, start := connects(c), p.now()
	snap, err := c.Collect(ctx)
	after := connects(c)
	return outcome{source: c.Source(), snap: snap, err: err, took: p.now().Sub(start), reconnected: after > before && after > 1}
}

// PollDrives reads one target's SMART data, if its collector can. Failures are
// kept out of the reliability log: they are about smartctl, not the route.
func (p *Poller) PollDrives(ctx context.Context, t Target) {
	cctx, cancel := context.WithTimeout(ctx, drivesTimeout)
	defer cancel()
	drives, err, ok := readDrives(cctx, t)
	if !ok || ctx.Err() != nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	st := p.drives[t.Name]
	if err != nil {
		p.log.Warn("reading drives failed", "host", t.Name, "err", err)
		st.err = err.Error()
		p.drives[t.Name] = st
		return
	}
	// A sleeping drive is not woken, so show what was last known about it.
	for i, d := range drives {
		if !d.Asleep {
			continue
		}
		for _, old := range st.drives {
			if old.Device == d.Device && old.Passed != nil {
				drives[i] = old
				drives[i].Asleep = true
			}
		}
	}
	now := p.now()
	p.drives[t.Name] = driveState{drives: drives, at: &now}
}

// PollUnits lists one target's containers and services, if a route can.
func (p *Poller) PollUnits(ctx context.Context, t Target) {
	cctx, cancel := context.WithTimeout(ctx, unitsTimeout)
	defer cancel()
	var st unitState
	found := false
	for _, c := range t.collectors() {
		r, can := c.(collect.UnitReader)
		if !can {
			continue
		}
		units, err := r.ReadUnits(cctx)
		if !found || err == nil {
			st, found = unitState{units: units}, true
			if err != nil {
				st.err = err.Error()
			}
		}
		if err == nil {
			break
		}
	}
	if !found || ctx.Err() != nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	prev := p.units[t.Name]
	if st.err != "" && st.err != prev.err {
		p.log.Warn("listing containers and services", "host", t.Name, "err", st.err)
	}
	if st.err != "" && st.units == nil {
		st.units = prev.units // nothing new was learned
	}
	p.units[t.Name] = st
}

// readDrives asks each route in turn until one can read a drive. ok is false
// when no route can read SMART data at all.
func readDrives(ctx context.Context, t Target) (drives []collect.Drive, err error, ok bool) { //nolint:revive,staticcheck // ok qualifies err
	for _, c := range t.collectors() {
		r, can := c.(collect.DriveReader)
		if !can {
			continue
		}
		d, e := r.ReadDrives(ctx)
		if !ok || e == nil {
			drives, err, ok = d, e, true
		}
		if e == nil && slices.ContainsFunc(d, func(x collect.Drive) bool { return x.Passed != nil || x.Asleep }) {
			return d, nil, true
		}
	}
	return drives, err, ok
}

func connects(c collect.Collector) int64 {
	if x, ok := c.(connector); ok {
		return x.Connects()
	}
	return 0
}

// store makes the best outcome the host's latest snapshot.
func (p *Poller) store(name string, best outcome, all []outcome, start time.Time) {
	p.mu.Lock()
	defer p.mu.Unlock()
	prev := p.latest[name]
	next := best.snap
	if best.err != nil && prev != nil && prev.OK && !prev.Missed {
		// One look that failed says little, so it takes two.
		once := *prev
		once.Missed, once.Routes = true, p.routes(name, prev, all)
		p.latest[name] = &once
		return
	}
	if best.err != nil {
		next = &collect.Snapshot{}
		if prev != nil {
			*next = *prev
		}
		next.Error = best.err.Error()
	} else {
		okAt := start
		next.LastOKAt = &okAt
		next.Error = ""
		next.Risen = risen(prev, next)
	}
	next.Name = name
	next.Source = best.source
	next.OK, next.Missed = best.err == nil, false
	next.CollectedAt = start
	next.DurationMs = best.took.Milliseconds()
	next.Routes = p.routes(name, prev, all)
	p.latest[name] = next
}

// risen lists what became too full just now. Memory may be so for a moment.
func risen(prev, next *collect.Snapshot) []string {
	if prev == nil {
		return nil
	}
	var out []string
	if full(next.Memory) && !full(prev.Memory) {
		out = append(out, collect.RisenMemory)
	}
	for _, d := range next.Disks {
		if d.UsedPercent >= health.CritPercent && !slices.ContainsFunc(prev.Disks, func(o collect.Disk) bool {
			return o.Mount == d.Mount && o.UsedPercent >= health.CritPercent
		}) {
			out = append(out, d.Mount)
		}
	}
	return out
}

func full(m *collect.Memory) bool { return m != nil && m.UsedPercent >= health.CritPercent }

// routes summarises every route of a host that has more than one, and logs the
// ones that broke or recovered.
func (p *Poller) routes(name string, prev *collect.Snapshot, all []outcome) []collect.Route {
	routes := make([]collect.Route, len(all))
	for i, o := range all {
		routes[i] = collect.Route{Source: o.source, OK: o.err == nil, DurationMs: o.took.Milliseconds()}
		wasOK := prev == nil || prev.OK
		if prev != nil && i < len(prev.Routes) {
			wasOK = prev.Routes[i].OK
		}
		switch {
		case o.err != nil:
			routes[i].Error = o.err.Error()
			p.log.Warn("collect failed", "host", name, "source", o.source, "err", o.err, "took", o.took)
		case !wasOK:
			p.log.Info("collect recovered", "host", name, "source", o.source)
		}
	}
	if len(all) == 1 {
		return nil
	}
	return routes
}

// Snapshots returns copies of the latest snapshots, in config order. Hosts not
// polled yet are left out.
func (p *Poller) Snapshots() []collect.Snapshot {
	out := p.snapshots()
	if p.annotate != nil {
		p.annotate(out)
	}
	return out
}

func (p *Poller) snapshots() []collect.Snapshot {
	p.mu.RLock()
	defer p.mu.RUnlock()
	out := make([]collect.Snapshot, 0, len(p.targets))
	for _, t := range p.targets {
		if s := p.latest[t.Name]; s != nil {
			c := *s
			d := p.drives[t.Name]
			c.Drives, c.DrivesAt, c.DrivesError = d.drives, d.at, d.err
			u := p.units[t.Name]
			c.Units, c.UnitsError = u.units, u.err
			out = append(out, c)
		}
	}
	return out
}
