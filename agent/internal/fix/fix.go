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
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/lostb053/Argus100/agent/internal/collect"
	"github.com/lostb053/Argus100/agent/internal/data"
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
	watched map[string]*autoRestart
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
	f := &Fixer{db: db, log: log, now: time.Now, started: time.Now(), machines: machines, services: svc, snaps: snaps, pause: wellEvery, busy: map[string]bool{}, chosen: map[string]Choice{}, watched: map[string]*autoRestart{}, last: map[string]*Outcome{}, Paused: func(string) bool { return false }, Stopped: func(string, string) {}}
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
