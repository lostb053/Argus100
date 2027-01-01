package fix

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/lostb053/Argus100/agent/internal/collect"
	"github.com/lostb053/Argus100/agent/internal/elevated"
	"github.com/lostb053/Argus100/agent/internal/health"
	"github.com/lostb053/Argus100/agent/internal/watched"
)

// Who asked for something, besides someone at the agent's computer.
const (
	FromPhone = ", from a phone"
	ByItself  = ", all by itself"
)

// Do starts, stops or restarts something, whether or not there is a problem, or
// runs a fix of a service. Without what it gets what has the problem key going
// again, and waits until it is well. The text says how that went. from is empty,
// FromPhone or ByItself.
func (f *Fixer) Do(ctx context.Context, key, what, from string) (string, error) {
	if id, ok := strings.CutPrefix(key, customPrefix); ok {
		if what != "" {
			return "", ErrUnknown // a script is only run
		}
		return f.runCustom(ctx, id, from)
	}
	if own, ok := strings.CutPrefix(what, DoFix); ok {
		return f.runOwn(ctx, key, own, from)
	}
	if what != "" && !slices.Contains([]string{collect.DoStart, collect.DoStop, collect.DoRestart}, what) {
		return "", ErrUnknown
	}
	return f.do(ctx, key, what, from)
}

func (f *Fixer) do(ctx context.Context, key, what, from string) (string, error) {
	f.mu.Lock()
	denied := f.on && f.saved.Ways[key].Way.Denied
	f.mu.Unlock()
	if denied {
		f.refresh(ctx, key)
	}
	j, err := f.begin(key, what)
	if err != nil {
		return "", err
	}
	return inTime(ctx, fixTimeout, func(ctx context.Context) (string, error) {
		text, err := j.run(ctx)
		f.end(j, from, err)
		return text, err
	})
}

// inTime does something to its end, even if whoever asked for it is gone before.
func inTime(ctx context.Context, limit time.Duration, do func(context.Context) (string, error)) (string, error) {
	type outcome struct {
		text string
		err  error
	}
	done := make(chan outcome, 1)
	go func(ctx context.Context) {
		ctx, cancel := context.WithTimeout(ctx, limit)
		defer cancel()
		text, err := do(ctx)
		done <- outcome{text, err}
	}(context.WithoutCancel(ctx))
	select {
	case o := <-done:
		return o.text, o.err
	case <-ctx.Done():
		return "", ErrSlow
	}
}

// job is one fix.
type job struct {
	*Fixer
	thing thing
	known known
	what  string    // see Do
	began time.Time // when it was started; zero if there was no need
}

func (f *Fixer) begin(key, what string) (*job, error) {
	things := f.things()
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.on {
		return nil, ErrOff
	}
	k, ok := f.way(key, f.snaps())
	m := f.machine(k.Machine)
	if !ok || m == nil {
		return nil, ErrUnknown
	}
	t := thing{key: key, name: k.Way.Name, machine: m, host: m.Name}
	if i := slices.IndexFunc(things, func(t thing) bool { return t.key == key }); i >= 0 {
		t = things[i]
		t.machine = m
	}
	switch {
	case k.Way.Denied && what != takeOver:
		return nil, fmt.Errorf("the agent may not start %s; its settings say what allows it", t.name)
	case f.busy[key]:
		return nil, fmt.Errorf("something is being done about %s already", t.name)
	}
	f.busy[key] = true
	return &job{Fixer: f, thing: t, known: k, what: what}, nil
}

func (j *job) run(ctx context.Context) (string, error) {
	name := j.thing.name
	if j.what == "" && j.well(ctx) {
		return name + " is fine again already", nil
	}
	j.began = j.now()
	err := j.act(ctx)
	switch {
	case errors.Is(err, collect.ErrRuns) && j.what == "":
		return "", fmt.Errorf("%s still runs, it just doesn't answer. Open it and choose Restart to have it ended and started again: %w", name, err)
	case errors.Is(err, collect.ErrRuns):
		return name + " runs already", nil
	case err != nil:
		return "", fmt.Errorf("%s couldn't be %s: %w", name, done(j.what), err)
	case j.what == collect.DoStop:
		j.thing.machine.Look(ctx)
		return name + " is stopped", nil
	}
	if !j.wellSoon(ctx) {
		return "", fmt.Errorf("%s was started, but isn't well after a minute. Its own log may say why", name)
	}
	verb := "runs"
	if j.thing.port != 0 {
		verb = "answers"
	}
	took := j.now().Sub(j.began)
	if j.thing.port != 0 && j.known.Way.Kind != collect.WayProgram {
		j.thing.machine.Look(ctx) // it is in the list there, too
	}
	return fmt.Sprintf("%s %s again after %s", name, verb, seconds(took)), nil
}

// wellSoon waits for up to a minute until the problem is gone.
func (j *job) wellSoon(ctx context.Context) bool {
	for late := time.After(wellTimeout); ; {
		if j.well(ctx) {
			return true
		}
		select {
		case <-ctx.Done():
			return false
		case <-late:
			return false
		case <-time.After(j.pause):
		}
	}
}

// act does what was asked for. A fix ends no program.
func (j *job) act(ctx context.Context) error {
	if j.what == "" {
		return j.thing.machine.Starter.Start(ctx, j.known.Way)
	}
	if j.what == takeOver {
		return j.thing.machine.elevator().TakeOver(ctx, j.known.Way)
	}
	c, ok := j.thing.machine.Starter.(collect.Controller)
	if !ok {
		return ErrUnknown
	}
	return c.Do(ctx, j.known.Way, j.what)
}

// done is what has happened after doing what.
func done(what string) string {
	switch what {
	case collect.DoStop:
		return "stopped"
	case collect.DoRestart:
		return "restarted"
	case takeOver:
		return "taken over"
	}
	return "started"
}

// end notes how it went.
func (f *Fixer) end(j *job, from string, err error) {
	if !j.began.IsZero() && !errors.Is(err, collect.ErrUpdating) && !errors.Is(err, elevated.ErrDeclined) {
		kind, text := watched.EventFix, done(j.what)
		switch {
		case err != nil:
			kind, text = watched.EventUnfixed, "couldn't be "+text
		case j.what == collect.DoStop:
			kind = watched.EventStopped
		}
		if j.what == "" {
			text += " again"
		}
		text += " by Argus" + from
		f.log.Info("fix", "what", j.thing.name, "host", j.thing.machine.Name, "kind", j.known.Way.Kind, "result", text, "err", err)
		if err := watched.Add(f.db, watched.Event{At: j.began.Unix(), Key: j.thing.key, Kind: kind, Name: j.thing.name, Host: j.thing.host, Text: text}); err != nil {
			f.log.Error("remembering a fix", "err", err)
		}
	}
	if j.what == collect.DoStop && err == nil && j.known.Way.Kind == collect.UnitDocker {
		f.Stopped(j.known.Machine, j.known.Way.Name)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.busy, j.thing.key)
	if from != ByItself {
		f.byHand(j, err)
	}
}

func seconds(d time.Duration) string {
	switch n := int(d.Round(time.Second).Seconds()); n {
	case 0:
		return "a moment"
	case 1:
		return "a second"
	default:
		return fmt.Sprintf("%d seconds", n)
	}
}

// well looks whether the problem is gone.
func (j *job) well(ctx context.Context) bool {
	if id, ok := strings.CutPrefix(j.thing.key, "service:"); ok {
		return j.services.Check(ctx, id)
	}
	j.thing.machine.Look(ctx)
	for _, s := range j.snaps() {
		for _, u := range s.Units {
			if s.Name == j.thing.machine.Name && unitKey(s.Name, u) == j.thing.key {
				l, _ := health.UnitLevel(u)
				return l == health.OK
			}
		}
	}
	return false
}
