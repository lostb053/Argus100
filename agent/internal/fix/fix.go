// Package fix gets things going again that stopped, the way they ran while they
// were well. The agent finds out by itself which way that is. It is off until
// someone turns it on at the agent's own computer.
package fix

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/lostb053/Argus100/agent/internal/collect"
	"github.com/lostb053/Argus100/agent/internal/data"
	"github.com/lostb053/Argus100/agent/internal/elevated"
	"github.com/lostb053/Argus100/agent/internal/eyes"
	"github.com/lostb053/Argus100/agent/internal/health"
	"github.com/lostb053/Argus100/agent/internal/services"
)

// What can be done about a problem.
const (
	Start   = "start"   // it isn't running
	Restart = "restart" // it may still run
	Busy    = "busy"    // that is happening right now
)

const (
	firstLook = time.Minute // the services have been checked by then
	lookEvery = 10 * time.Minute
	// goodFor is how long what was found out counts. What wasn't found is
	// looked for again earlier.
	goodFor    = 24 * time.Hour
	retryAfter = 6 * time.Hour
	// deniedFor is how long a "may not" counts on another machine. On the agent's
	// own it is looked at each time, as that costs next to nothing.
	deniedFor      = time.Hour
	askTimeout     = 30 * time.Second
	refreshTimeout = 8 * time.Second
	fixTimeout     = 3 * time.Minute // to stop, start, and answer
	wellTimeout    = time.Minute     // of that, to answer
	wellEvery      = 2 * time.Second
)

var (
	// ErrOff means that fixes are switched off.
	ErrOff = errors.New("fixes are switched off in the agent")
	// ErrUnknown means that there is nothing to be done about it.
	ErrUnknown = errors.New("the agent doesn't know how to fix that")
	// ErrSlow means that it is still being tried.
	ErrSlow = errors.New("it is still starting; have another look in a minute")
)

// Machine is one where the agent can start things.
type Machine struct {
	Name string
	// Local means it is the agent's own computer.
	Local bool
	// Address is where it is reached otherwise.
	Address string
	Starter collect.Starter
	// Look lists its containers and services again.
	Look func(ctx context.Context)
}

// inReach reports whether something can be run there right now.
func (m *Machine) inReach(snaps []collect.Snapshot) bool {
	return m != nil && (m.Local || slices.ContainsFunc(snaps, func(s collect.Snapshot) bool { return s.Name == m.Name && s.OK }))
}

// Services are the watched ones.
type Services interface {
	Now() *services.List
	// Check looks after one of them right now.
	Check(ctx context.Context, id string) (online bool)
}

// known is what was found out about how something runs.
type known struct {
	Machine string      `json:"machine"`
	Way     collect.Way `json:"way"` // empty when it was looked for in vain
	At      time.Time   `json:"at"`
}

// saved is all of that, by the key of the problem, and what has to be done on a
// machine so that the agent may restart more there. It is kept as a secret,
// since there may be passwords in a command line.
type saved struct {
	Ways  map[string]known  `json:"ways"`
	Allow map[string]string `json:"allow"`
}

// Fixer finds out how things run, and starts them again.
type Fixer struct {
	db       *data.DB
	log      *slog.Logger
	now      func() time.Time
	started  time.Time // when the agent was
	machines []Machine
	services Services
	snaps    func() []collect.Snapshot
	pause    time.Duration // between two looks at whether it is well

	looking sync.Mutex // held while finding out

	mu    sync.Mutex
	on    bool
	saved saved
	busy  map[string]bool
	// chosen is what people set for a service, and watched how it goes with
	// those that start again by themselves. Both are by the service's ID.
	chosen  map[string]Choice
	watched map[string]*watched
	// custom are the fixes that people wrote and that belong to no service. With
	// customErr they are there, but can't be read. last is how each went, by its ID,
	// and how those of services went, see ranKey.
	custom    []Custom
	customErr error
	// chosenErr is the same for what people set for services.
	chosenErr error
	// armed are the services last saved as watched.armed, sorted.
	armed []string
	// Paused reports whether a service is to be left alone for now, and Stopped is
	// told about a container that somebody stopped. Set both before Run.
	Paused  func(id string) bool
	Stopped func(host, name string)
	last    map[string]*Outcome
}

// New returns a fixer. snaps are the latest snapshots of all machines.
func New(db *data.DB, machines []Machine, svc Services, snaps func() []collect.Snapshot, log *slog.Logger) (*Fixer, error) {
	f := &Fixer{db: db, log: log, now: time.Now, started: time.Now(), machines: machines, services: svc, snaps: snaps, pause: wellEvery, busy: map[string]bool{}, chosen: map[string]Choice{}, watched: map[string]*watched{}, last: map[string]*Outcome{}, Paused: func(string) bool { return false }, Stopped: func(string, string) {}}
	if err := data.Setting(db, data.SettingFixes, &f.on); err != nil {
		return nil, err
	}
	raw, err := db.Secret(db, data.SecretWays)
	if err == nil {
		err = json.Unmarshal(raw, &f.saved)
	}
	if err != nil && !errors.Is(err, data.ErrNoSecret) {
		log.Warn("finding out again how things run", "err", err)
		f.saved = saved{}
	}
	f.saved.fill()
	f.loadChoices()
	f.loadCustom()
	return f, f.loadArmed()
}

func (s *saved) fill() {
	if s.Ways == nil {
		s.Ways = map[string]known{}
	}
	if s.Allow == nil {
		s.Allow = map[string]string{}
	}
}

// Run finds out how things run until ctx is cancelled.
func (f *Fixer) Run(ctx context.Context) {
	timer, ticker := time.NewTimer(firstLook), time.NewTicker(tick)
	defer timer.Stop()
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			f.find(ctx, false)
			timer.Reset(lookEvery)
		case <-ticker.C:
			f.watch(ctx)
		}
	}
}

// Switch turns fixes on or off. Turned on, it finds out how everything runs;
// turned off, it forgets that.
func (f *Fixer) Switch(ctx context.Context, on bool) error {
	f.mu.Lock()
	err := data.SetSetting(f.db, data.SettingFixes, on)
	if err == nil {
		f.on = on
	}
	f.mu.Unlock()
	if err != nil {
		return err
	}
	if on {
		f.find(ctx, true)
		return nil
	}
	f.looking.Lock() // whoever is finding out would save it again
	defer f.looking.Unlock()
	f.mu.Lock()
	defer f.mu.Unlock()
	f.saved = saved{}
	f.saved.fill()
	return f.db.DeleteSecret(f.db, data.SecretWays)
}

// Find finds out anew how everything runs.
func (f *Fixer) Find(ctx context.Context) { f.find(ctx, true) }

// thing is something that may need a fix one day.
type thing struct {
	key, name string
	machine   *Machine // or nil, when the agent has no way in
	host      string   // what it is called otherwise
	// port and names are those of a service that has an address, unit is the
	// name of one that belongs to the system.
	port  int
	names []string
	unit  string
	// container is the one it runs in right now.
	container string
	up        bool
	// way is the one that somebody chose, if any. It still has to be asked whether
	// the agent may use it.
	way *collect.Way
}

// things lists the services and the units that are watched.
func (f *Fixer) things() []thing {
	var out []thing
	snaps := f.snaps()
	list := f.services.Now()
	here := ownAddresses()
	f.mu.Lock()
	chosen := maps.Clone(f.chosen)
	f.mu.Unlock()
	for _, s := range list.Services {
		t := thing{key: "service:" + s.ID, name: s.Name, port: s.Port, names: append([]string{s.Name}, services.TypeNames(s.Type)...), up: s.Status != nil && s.Status.Online}
		if i := slices.IndexFunc(list.Hosts, func(h services.Host) bool { return h.ID == s.Host }); i >= 0 {
			t.host, t.machine = list.Hosts[i].Name, f.machineOf(list.Hosts[i], here)
		}
		if t.machine != nil {
			t.container = containerAt(snaps, t.machine.Name, s.Port)
			if c := chosen[s.ID]; c.on(t.machine) {
				w := c.way(s.Port)
				t.way, t.container, t.unit = &w, "", ""
				switch {
				case w.Kind == collect.UnitDocker:
					t.container = w.Name
				case w.Kind != collect.WayProgram && !w.Own:
					t.unit = w.Name
				}
			}
		}
		out = append(out, t)
	}
	for _, s := range snaps {
		m := f.machine(s.Name)
		known := m.inReach(snaps) // or else this is how they were
		for _, u := range s.Units {
			if !u.Watched || m == nil {
				continue
			}
			t := thing{key: unitKey(s.Name, u), name: u.Name, machine: m, host: s.Name, up: u.Up && known}
			switch {
			case u.Kind == collect.UnitDocker:
				t.container = u.Name
			case known:
				t.unit = u.Name
			}
			out = append(out, t)
		}
	}
	return out
}

func unitKey(host string, u collect.Unit) string { return host + ":unit:" + u.Name }

func (f *Fixer) machine(name string) *Machine {
	for i := range f.machines {
		if f.machines[i].Name == name {
			return &f.machines[i]
		}
	}
	return nil
}

// ownAddresses returns what this computer goes by.
func ownAddresses() []string {
	out := []string{"localhost"}
	if name, err := os.Hostname(); err == nil {
		out = append(out, name)
	}
	addrs, _ := net.InterfaceAddrs()
	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok {
			out = append(out, n.IP.String())
		}
	}
	return out
}

// machineOf finds the machine that services run on: the one with the same
// address, or else with the same name.
func (f *Fixer) machineOf(h services.Host, here []string) *Machine {
	for i := range f.machines {
		m := &f.machines[i]
		by := []string{m.Address}
		if m.Local {
			by = here
		}
		if slices.ContainsFunc(h.Addresses, func(a services.Address) bool {
			return slices.ContainsFunc(by, func(b string) bool { return strings.EqualFold(a.Address, b) })
		}) {
			return m
		}
	}
	for i := range f.machines {
		if m := &f.machines[i]; strings.EqualFold(h.Name, m.Name) {
			return m
		}
	}
	return nil
}

// containerAt names the running container behind a port.
func containerAt(snaps []collect.Snapshot, machine string, port int) string {
	for _, s := range snaps {
		if s.Name != machine {
			continue
		}
		for _, u := range s.Units {
			if u.Up && u.Publishes(port) {
				return u.Name
			}
		}
	}
	return ""
}

// find finds out how things run: everything, or only what isn't known or was
// found out long ago.
func (f *Fixer) find(ctx context.Context, all bool) {
	f.looking.Lock()
	defer f.looking.Unlock()
	if all {
		f.lookAgain(ctx)
	}
	f.findOut(ctx, false, func(t thing, k known) bool { return all || f.due(k, t.machine) })
}

// refresh finds out anew about one thing, so that nobody is told what was true
// yesterday. Only what the agent may not do is worth asking another machine for.
func (f *Fixer) refresh(ctx context.Context, key string) {
	f.mu.Lock()
	k, ok := f.saved.Ways[key]
	m := f.machine(k.Machine)
	f.mu.Unlock()
	if !ok || m == nil || !k.Way.Denied && !m.Local || !f.looking.TryLock() {
		return // or everything is being looked at right now
	}
	defer f.looking.Unlock()
	ctx, cancel := context.WithTimeout(ctx, refreshTimeout)
	defer cancel()
	f.findOut(ctx, true, func(t thing, _ known) bool { return t.key == key })
}

// findOut asks about all things that are due. With keep, what isn't found stays
// as it was: it may have stopped a moment ago. Call it with f.looking held.
func (f *Fixer) findOut(ctx context.Context, keep bool, due func(thing, known) bool) {
	f.mu.Lock()
	on, was := f.on, f.saved
	f.mu.Unlock()
	if !on {
		return
	}
	snaps := f.snaps()
	next := saved{Ways: map[string]known{}, Allow: maps.Clone(was.Allow)}
	asked := map[string][]thing{}
	for _, t := range f.things() {
		if k, ok := was.Ways[t.key]; ok {
			next.Ways[t.key] = k
			// While a service is down, only its name leads to it.
			if !t.up && t.way == nil && t.container == "" && k.Way.Denied && !k.othersOwn() && t.machine.inReach(snaps) {
				t.unit = k.Way.Name
			}
		}
		switch {
		case t.machine == nil:
			delete(next.Ways, t.key)
		case t.container != "":
			next.Ways[t.key] = known{t.machine.Name, collect.Way{Kind: collect.UnitDocker, Name: t.container}, f.now()}
		case t.way != nil && t.way.Own:
			next.Ways[t.key] = known{t.machine.Name, *t.way, f.now()}
		case t.way != nil && t.unit == "":
			k := was.Ways[t.key]
			k.Machine, k.Way = t.machine.Name, merge(*t.way, k.Way)
			next.Ways[t.key] = k
			if t.up && due(t, k) {
				asked[t.machine.Name] = append(asked[t.machine.Name], t)
			}
		// What is behind a port shows only while it is well.
		case (t.up || t.unit != "") && due(t, was.Ways[t.key]):
			asked[t.machine.Name] = append(asked[t.machine.Name], t)
		}
	}
	for i := range f.machines {
		if m := &f.machines[i]; len(asked[m.Name]) > 0 {
			if err := f.ask(ctx, m, asked[m.Name], &next); err != nil && ctx.Err() == nil {
				f.log.Warn("finding out how things run", "host", m.Name, "err", err)
			}
		}
	}
	if ctx.Err() != nil {
		return
	}
	if keep {
		for key, k := range was.Ways {
			if now, ok := next.Ways[key]; ok && now.Way.Kind == "" && now.Machine == k.Machine {
				next.Ways[key] = k
			}
		}
	}
	if err := f.keep(next); err != nil {
		f.log.Error("remembering how things run", "err", err)
	}
}

// lookAgain checks what was down a moment ago. Somebody may just have started it
// by hand, and only what runs shows how it does.
func (f *Fixer) lookAgain(ctx context.Context) {
	var wg sync.WaitGroup
	for _, t := range f.things() {
		if id, ok := strings.CutPrefix(t.key, "service:"); ok && !t.up {
			wg.Go(func() { f.services.Check(ctx, id) })
		}
	}
	wg.Wait()
}

const stillLooking = "Argus is still finding out. Look again in a minute"

// early reports whether the agent has just started. The machines tell what
// containers they have only after a while.
func (f *Fixer) early() bool { return f.now().Sub(f.started) < 2*time.Minute }

// othersOwn reports whether something can't be started because of whom it
// belongs to. No command changes that.
func (k known) othersOwn() bool {
	return k.Way.Denied && (k.Way.Kind == collect.WayProgram || k.Way.Own)
}

func (f *Fixer) due(k known, m *Machine) bool {
	age := f.now().Sub(k.At)
	return k.Machine != m.Name || k.Way.Denied && (m.Local || age >= deniedFor) || age < 0 || age >= goodFor || k.Way.Kind == "" && age >= retryAfter
}

// ask has a machine say how these things run there.
func (f *Fixer) ask(ctx context.Context, m *Machine, things []thing, next *saved) error {
	ctx, cancel := context.WithTimeout(ctx, askTimeout)
	defer cancel()
	var ports []collect.Served
	var units []string
	for _, t := range things {
		if t.unit != "" {
			units = append(units, t.unit)
		} else {
			ports = append(ports, collect.Served{Port: t.port, Names: t.names})
		}
	}
	byPort, byUnit, err := m.Starter.Ways(ctx, ports, units)
	if err != nil {
		return err
	}
	for _, t := range things {
		w := byPort[t.port]
		if t.unit != "" {
			w = byUnit[t.unit]
		}
		switch {
		case t.way != nil && t.unit == "":
			w = merge(*t.way, w)
		case w.Kind == collect.UnitDocker:
			w.Name = f.containerName(m.Name, w.Name)
		}
		if w.Name == "" && t.way != nil {
			w = *t.way
		} else if w.Name == "" {
			w = collect.Way{}
		}
		next.Ways[t.key] = known{m.Name, w, f.now()}
	}
	return f.askLeave(ctx, m, next)
}

// containerName finds the name of a container by its ID, among those that are
// listed: the agent leaves the others alone.
func (f *Fixer) containerName(machine, id string) string {
	for _, s := range f.snaps() {
		if s.Name != machine {
			continue
		}
		for _, u := range s.Units {
			if u.Kind == collect.UnitDocker && u.ID != "" && strings.HasPrefix(id, u.ID) {
				return u.Name
			}
		}
	}
	return ""
}

// askLeave finds out what lets the agent restart what it may not yet.
func (f *Fixer) askLeave(ctx context.Context, m *Machine, next *saved) error {
	var names []string
	denied := false
	for _, key := range slices.Sorted(maps.Keys(next.Ways)) {
		k := next.Ways[key]
		if k.Machine != m.Name || k.Way.Own || k.Way.Kind != collect.UnitSystemd && k.Way.Kind != collect.UnitWindows || slices.Contains(names, k.Way.Name) {
			continue
		}
		// All of them: the new rule replaces the last one.
		names = append(names, k.Way.Name)
		denied = denied || k.Way.Denied
	}
	delete(next.Allow, m.Name)
	if !denied {
		return nil
	}
	command, err := m.Starter.Allow(ctx, names)
	if err == nil && command != "" {
		next.Allow[m.Name] = command
	}
	return err
}

func (f *Fixer) keep(next saved) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.on {
		return nil // switched off meanwhile
	}
	same := maps.Equal(f.saved.Allow, next.Allow) && maps.EqualFunc(f.saved.Ways, next.Ways, func(a, b known) bool {
		return a.Machine == b.Machine && a.Way == b.Way && b.At.Sub(a.At) < goodFor/2
	})
	f.saved = next
	if same {
		return nil // which spares the disk
	}
	raw, err := json.Marshal(next)
	if err != nil {
		return err
	}
	return f.db.SetSecret(f.db, data.SecretWays, raw)
}

// way returns how to fix a problem, and where. Call it with f.mu held.
func (f *Fixer) way(key string, snaps []collect.Snapshot) (known, bool) {
	k, ok := f.saved.Ways[key]
	if c := f.chosen[strings.TrimPrefix(key, "service:")]; c.Kind != "" && !c.made(k) {
		return known{Machine: c.Machine, Way: c.way(0)}, true // not looked at yet
	}
	if ok {
		return k, k.Way.Kind != ""
	}
	// Every container can be started, also one that nobody chose to watch.
	for _, s := range snaps {
		if !strings.HasPrefix(key, s.Name+":unit:") || f.machine(s.Name) == nil {
			continue
		}
		for _, u := range s.Units {
			if u.Kind == collect.UnitDocker && unitKey(s.Name, u) == key {
				return known{Machine: s.Name, Way: collect.Way{Kind: u.Kind, Name: u.Name}}, true
			}
		}
	}
	return known{}, false
}

// Mark says for each problem in snaps, and with the services, what can be done
// about it.
func (f *Fixer) Mark(problems []health.Problem, snaps []collect.Snapshot) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.on {
		return
	}
	for i := range problems {
		p := &problems[i]
		if f.busy[p.Key] {
			p.Fix = Busy
		} else if k, ok := f.way(p.Key, snaps); ok && !k.Way.Denied && f.machine(k.Machine).inReach(snaps) {
			p.Fix = whatFor(k, snaps)
		}
		if id, ok := strings.CutPrefix(p.Key, "service:"); ok && f.watched[id] != nil && f.watched[id].gaveUp {
			if f.chosen[id].AutoFix != "" {
				p.Text += ". Argus ran its fix, which didn't help"
			} else {
				p.Text += fmt.Sprintf(". Argus tried %d times to start it", maxTries)
			}
		}
	}
}

func whatFor(k known, snaps []collect.Snapshot) string {
	if k.Way.Kind == collect.WayProgram {
		return Start
	}
	for _, s := range snaps {
		for _, u := range s.Units {
			if s.Name == k.Machine && u.Kind == k.Way.Kind && strings.TrimSuffix(u.Name, ".service") == strings.TrimSuffix(k.Way.Name, ".service") && !u.Up {
				return Start
			}
		}
	}
	return Restart
}

// Public is what can be done about something, for the agent's own computer.
type Public struct {
	Key  string `json:"key"`
	Name string `json:"name"`
	Host string `json:"host"`
	// Kind is that of a unit or collect.WayProgram, and empty if it isn't known
	// how it runs.
	Kind string `json:"kind,omitempty"`
	// Does is the command that is run, or the program that is started.
	Does string `json:"does,omitempty"`
	// Denied means that the agent may not do that yet.
	Denied bool `json:"denied,omitempty"`
	// Note says why nothing can be done.
	Note string `json:"note,omitempty"`
}

// Allow is what has to be run on a machine once so that the agent may restart
// more there.
type Allow struct {
	Host    string `json:"host"`
	Command string `json:"command"`
	// Windows says that it takes a terminal of an administrator.
	Windows bool `json:"windows,omitempty"`
	// Ask means that Argus can have Windows ask for one instead.
	Ask bool `json:"ask,omitempty"`
}

// List is the body of GET /v1/fixes.
type List struct {
	On    bool     `json:"on"`
	Fixes []Public `json:"fixes"`
	Allow []Allow  `json:"allow"`
	// Custom are those that people wrote, and Machines where a script can run.
	Custom   []PublicCustom `json:"custom"`
	Machines []string       `json:"machines"`
}

// List returns what can be done about everything that is watched.
func (f *Fixer) List() List {
	things := f.things()
	f.mu.Lock()
	defer f.mu.Unlock()
	l := List{On: f.on, Fixes: []Public{}, Allow: []Allow{}, Custom: f.customs(), Machines: f.scriptable()}
	if !f.on {
		return l
	}
	for _, t := range things {
		p := Public{Key: t.key, Name: t.name, Host: t.host}
		k, asked := f.saved.Ways[t.key]
		p.Kind, p.Denied = k.Way.Kind, k.Way.Denied
		switch {
		case t.machine == nil:
			p.Note = "The agent can't run anything on this machine"
		case p.Kind != "":
			p.Host, p.Does = t.machine.Name, does(k.Way)
			if k.othersOwn() {
				p.Note = "It runs as another user or as administrator"
			}
		case asked && f.early():
			p.Note = stillLooking
		case asked:
			p.Note = "Nothing was found that Argus could start"
		case t.up:
			p.Note = "Not found out yet"
		default:
			p.Note = "Argus can only find out while it runs"
		}
		l.Fixes = append(l.Fixes, p)
	}
	for i := range f.machines {
		m := &f.machines[i]
		if c := f.saved.Allow[m.Name]; c != "" {
			l.Allow = append(l.Allow, m.allow(c))
		}
	}
	return l
}

// does says what a fix does. The options of a program stay out of it: there may
// be a password among them.
func does(w collect.Way) string {
	switch w.Kind {
	case collect.UnitDocker:
		return "docker restart " + w.Name
	case collect.UnitWindows:
		return "Restart-Service " + w.Name
	case collect.WayProgram:
		if w.Path == "" {
			return w.Name
		}
		return filepath.Clean(w.Path)
	}
	if w.Own {
		return "systemctl --user restart " + w.Name
	}
	return "systemctl restart " + w.Name
}

// Who asked for something, besides someone at the agent's computer.
const (
	FromPhone = ", from a phone"
	ByItself  = ", all by itself"
)

// Fix gets what has this problem going again, and waits until it is well. The
// text says how that went. from is empty, FromPhone or ByItself.
func (f *Fixer) Fix(ctx context.Context, key, from string) (string, error) {
	return f.Do(ctx, key, "", from)
}

// Do starts, stops or restarts something, whether or not there is a problem, or
// runs a fix of a service. Without what it is Fix.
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
		kind, text := eyes.EventFix, done(j.what)
		switch {
		case err != nil:
			kind, text = eyes.EventUnfixed, "couldn't be "+text
		case j.what == collect.DoStop:
			kind = eyes.EventStopped
		}
		if j.what == "" {
			text += " again"
		}
		text += " by Argus" + from
		f.log.Info("fix", "what", j.thing.name, "host", j.thing.machine.Name, "kind", j.known.Way.Kind, "result", text, "err", err)
		if err := eyes.Add(f.db, eyes.Event{At: j.began.Unix(), Key: j.thing.key, Kind: kind, Name: j.thing.name, Host: j.thing.host, Text: text}); err != nil {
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
