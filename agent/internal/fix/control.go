package fix

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/lostb053/Argus100/agent/internal/collect"
	"github.com/lostb053/Argus100/agent/internal/services"
)

// What Do doesn't do itself, but Set does.
const (
	AutoOn  = "auto-on" // it is started again
	AutoOff = "auto-off"
	AutoFix = "auto-fix:" // the one of its fixes with the ID that follows is run instead
)

// OwnLog is the ID of the log that a container or systemd service has anyway.
const OwnLog = "own"

const (
	// runsTimeout is for asking whether something runs. Without an answer in time
	// everything is offered.
	runsTimeout = 8 * time.Second
	// optionsTimeout is for looking around on a machine.
	optionsTimeout = 40 * time.Second
	logTimeout     = 30 * time.Second
)

// Control is what can be done with a service.
type Control struct {
	Key string `json:"key"`
	On  bool   `json:"on"` // whether fixes are
	// Kind is how it runs, and empty if that isn't known. Name is that of the
	// container, service or program.
	Kind string `json:"kind,omitempty"`
	Name string `json:"name,omitempty"`
	Host string `json:"host,omitempty"`
	// State is "running", "stopped", or empty if that isn't known.
	State string `json:"state,omitempty"`
	// Do is what can be done, in the words of Do.
	Do   []string `json:"do"`
	Busy bool     `json:"busy,omitempty"`
	Auto bool     `json:"auto"`
	// CanAuto means that Auto would do something.
	CanAuto bool `json:"canAuto"`
	// Fixes are those that somebody wrote for it, and AutoFix is the ID of the one that
	// is run by itself. Then Auto is not set.
	Fixes   []PublicOwn `json:"fixes"`
	AutoFix string      `json:"autoFix,omitempty"`
	// GaveUp means that what was done by itself didn't help.
	GaveUp bool `json:"gaveUp,omitempty"`
	// Note says why something can't be done.
	Note string    `json:"note,omitempty"`
	Logs []LogName `json:"logs"`
	// Choice, with the scripts of its fixes, and all that follows are for the agent's own
	// computer only. CanWrite means that a fix can be written.
	Choice   *Choice `json:"choice,omitempty"`
	CanWrite bool    `json:"canWrite,omitempty"`
	Does     string  `json:"does,omitempty"`
	Allow    *Allow  `json:"allow,omitempty"`
	// TakeOver means that Argus can have it run as its own user, once an
	// administrator agrees.
	TakeOver bool `json:"takeOver,omitempty"`
}

// LogName is one log of a service.
type LogName struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// ForPhones leaves out what is nobody's business elsewhere.
func (c Control) ForPhones() Control {
	c.Choice, c.CanWrite, c.Does, c.Allow, c.TakeOver = nil, false, "", nil, false
	c.Fixes = slices.Clone(c.Fixes)
	for i := range c.Fixes {
		c.Fixes[i].Ran = nil
	}
	return c
}

func (f *Fixer) thing(id string) (thing, error) {
	things := f.things()
	i := slices.IndexFunc(things, func(t thing) bool { return t.key == "service:"+id })
	if i < 0 {
		return thing{}, services.ErrNotFound
	}
	return things[i], nil
}

func (m *Machine) controller() collect.Controller {
	if m == nil {
		return nil
	}
	c, _ := m.Starter.(collect.Controller)
	return c
}

// Control says what can be done with a service.
func (f *Fixer) Control(ctx context.Context, id string) (Control, error) {
	t, err := f.thing(id)
	if err != nil {
		return Control{}, err
	}
	f.refresh(ctx, t.key)
	snaps := f.snaps()
	f.mu.Lock()
	k, ok := f.way(t.key, snaps)
	c := f.chosen[id]
	out := Control{Key: t.key, On: f.on, Host: t.host, Do: []string{}, Busy: f.busy[t.key], Auto: c.Auto, AutoFix: c.AutoFix, Choice: &c, CanWrite: t.machine.scripter() != nil, Fixes: []PublicOwn{}}
	for i := range c.Fixes {
		o := &c.Fixes[i]
		_, err := o.runsOn(t.machine)
		out.Fixes = append(out.Fixes, PublicOwn{ID: o.ID, Name: o.Name, Can: err == nil && f.on && t.machine.inReach(snaps), Ran: f.last[ranKey(t.key, o.ID)]})
	}
	if w := f.watched[id]; w != nil {
		out.GaveUp = w.gaveUp
	}
	if ok {
		out.Kind, out.Name, out.Does = k.Way.Kind, k.Way.Name, does(k.Way)
	}
	allow := f.saved.Allow[k.Machine]
	f.mu.Unlock()
	if c.Logs == nil {
		c.Logs = []string{}
	}
	out.Logs = logNames(k.Way, c)

	ctl := t.machine.controller()
	switch {
	case ctl == nil:
		out.Note = "The agent can't run anything on this machine"
	case !t.machine.inReach(snaps):
		out.Note = t.machine.Name + " doesn't answer right now"
	case !ok && !out.On:
		out.Note = "Choose how it runs, or switch on fixes to have Argus find out"
	case !ok && f.early():
		out.Note = stillLooking
	case !ok:
		out.Note = "Argus couldn't find out how it runs. Choose it yourself"
	case k.Way.Denied && allow != "" && !k.othersOwn():
		out.Note = "Argus may not do that yet"
		may := t.machine.allow(allow)
		out.Allow = &may
	case k.Way.Denied && t.machine.elevator() != nil && k.Way.Kind == collect.WayProgram:
		out.Note = "It runs as administrator or as Windows itself, so Argus has to take it over first, on that computer"
		out.TakeOver = out.On
	case k.Way.Denied:
		out.Note = "It runs as another user or as administrator, so Argus can't start or stop it"
	default:
		out.CanAuto = true
		ctx, cancel := context.WithTimeout(ctx, runsTimeout)
		defer cancel()
		out.ask(ctx, ctl, k.Way)
	}
	return out, nil
}

// ask finds out whether it runs, and so what can be done.
func (c *Control) ask(ctx context.Context, ctl collect.Controller, w collect.Way) {
	runs, err := ctl.Runs(ctx, w)
	switch {
	case ctx.Err() != nil:
		c.Do = []string{collect.DoStart, collect.DoRestart, collect.DoStop}
	case err != nil:
		c.Note = sentence(err)
		c.CanAuto = false
	case runs:
		c.State, c.Do = "running", []string{collect.DoRestart, collect.DoStop}
	default:
		c.State, c.Do = "stopped", []string{collect.DoStart}
	}
	if !c.On {
		c.Do = []string{}
	}
}

func sentence(err error) string {
	s := err.Error()
	return strings.ToUpper(s[:1]) + s[1:]
}

// logNames lists the logs of something that runs like w.
func logNames(w collect.Way, c Choice) []LogName {
	out := []LogName{}
	switch w.Kind {
	case collect.UnitDocker:
		out = append(out, LogName{OwnLog, "Container"})
	case collect.UnitSystemd:
		out = append(out, LogName{OwnLog, "Journal"})
	}
	for i, l := range c.Logs {
		out = append(out, LogName{strconv.Itoa(i), base(strings.TrimRight(l, `/\`))})
	}
	return out
}

// Log returns the end of a log of a service.
func (f *Fixer) Log(ctx context.Context, id, log string) (string, error) {
	t, err := f.thing(id)
	if err != nil {
		return "", err
	}
	ctl := t.machine.controller()
	if ctl == nil {
		return "", errors.New("the agent can't read anything on this machine")
	}
	f.mu.Lock()
	k, _ := f.way(t.key, f.snaps())
	logs := f.chosen[id].Logs
	f.mu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, logTimeout)
	defer cancel()
	if log == OwnLog && k.Way.Kind != "" {
		return ctl.Log(ctx, collect.Log{Kind: k.Way.Kind, Name: k.Way.Name, Own: k.Way.Own})
	}
	i, err := strconv.Atoi(log)
	if err != nil || i < 0 || i >= len(logs) {
		return "", collect.ErrNoLog
	}
	return ctl.Log(ctx, collect.Log{Path: logs[i]})
}

// Options lists what a service may be run by, on its machine.
func (f *Fixer) Options(ctx context.Context, id string) (*collect.Options, error) {
	t, err := f.thing(id)
	if err != nil {
		return nil, err
	}
	ctl := t.machine.controller()
	if ctl == nil {
		return nil, errors.New("the agent can't look around on this machine")
	}
	f.mu.Lock()
	snaps := f.snaps()
	k, _ := f.way(t.key, snaps)
	taken := map[string]bool{}
	for key := range f.saved.Ways {
		if its, ok := f.way(key, snaps); ok && key != t.key && strings.HasPrefix(key, "service:") && its.Machine == k.Machine {
			taken[called(its.Way.Kind, its.Way.Name, its.Way.Path)] = true
		}
	}
	f.mu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, optionsTimeout)
	defer cancel()
	o, err := ctl.Options(ctx, t.names, k.Way)
	if err != nil {
		return nil, err
	}
	if k.Way.Kind == collect.UnitDocker {
		// It writes its files elsewhere. Those that go by its name are of
		// another one, such as a second Sonarr.
		o.Logs = []string{}
	}
	service := collect.UnitSystemd
	if slices.Contains(o.Kinds, collect.UnitWindows) {
		service = collect.UnitWindows
	}
	now := called(k.Way.Kind, k.Way.Name, k.Way.Path)
	for kind, list := range map[string][]collect.Option{collect.WayProgram: o.Programs, service: o.Services, collect.UnitDocker: o.Containers} {
		rank(list, kind, now, taken)
	}
	return o, nil
}

// called tells apart all that can run on a machine. Programs often have the same
// name, but not in the same folder.
func called(kind, name, path string) string { return kind + " " + strings.ToLower(cmp.Or(path, name)) }

// rank puts what a service runs as first, and doesn't suggest what is another's.
func rank(list []collect.Option, kind, now string, taken map[string]bool) {
	place := func(o collect.Option) int {
		switch its := called(kind, o.Name, o.Path); {
		case its == now:
			return 0
		case taken[its]:
			return 2
		}
		return 1
	}
	for i := range list {
		switch place(list[i]) {
		case 0:
			list[i].Fits = true
		case 2:
			list[i].Fits = false
		}
	}
	slices.SortStableFunc(list, func(a, b collect.Option) int { return place(a) - place(b) })
}

// Choose sets how a service runs. What was written to fix it stays.
func (f *Fixer) Choose(ctx context.Context, id string, c Choice) error {
	t, err := f.thing(id)
	if err != nil {
		return err
	}
	if err := c.check(t.machine); err != nil {
		return err
	}
	f.mu.Lock()
	was := f.chosen[id]
	f.mu.Unlock()
	c.Fixes, c.AutoFix = was.Fixes, was.AutoFix
	if c.Auto {
		c.AutoFix = ""
	}
	if err := f.choose(map[string]Choice{id: c}); err != nil {
		return fmt.Errorf("saving it: %w", err)
	}
	f.find(ctx, false)
	return nil
}

// Set says what is done by itself once a service is down: it is started again,
// one of its fixes is run, or nothing.
func (f *Fixer) Set(id, what string) error {
	if _, err := f.thing(id); err != nil {
		return err
	}
	f.mu.Lock()
	c := f.chosen[id]
	f.mu.Unlock()
	own, byFix := strings.CutPrefix(what, AutoFix)
	if !byFix {
		own = ""
	} else if c.own(own) == nil {
		return errNoFix
	}
	c.Auto, c.AutoFix = what == AutoOn, own
	return f.choose(map[string]Choice{id: c})
}
