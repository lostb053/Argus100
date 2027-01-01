package fix

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/lostb053/Argus100/agent/internal/collect"
	"github.com/lostb053/Argus100/agent/internal/watched"
)

// DoFix has one of the fixes run that somebody wrote for a service. The ID of that
// follows.
const DoFix = "fix:"

const (
	// maxFixTries is how often that is done by itself, before it is given up.
	maxFixTries = 1
	// maxOwn is how many fixes a service can have.
	maxOwn = 20
)

var errNoFix = errors.New("this service has no such fix")

// Own is one of the fixes that somebody wrote for one service: a name, and the script
// that is run on the service's machine. Others, see Custom, belong to no service.
type Own struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Script string `json:"script"`
	// Host is the machine it was written for. It doesn't run on another one, should
	// the service move.
	Host string `json:"host"`
}

// PublicOwn is what everybody may know who may see how things are.
type PublicOwn struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Can means that it can be run right now.
	Can bool `json:"can"`
	// Ran is how it went the last time. That is for the agent's own computer only.
	Ran *Outcome `json:"ran,omitempty"`
}

// own returns the fix of the service with this ID, or nil.
func (c Choice) own(id string) *Own {
	for i := range c.Fixes {
		if c.Fixes[i].ID == id {
			return &c.Fixes[i]
		}
	}
	return nil
}

// checkScript completes a name and a script, or says what is wrong with them.
func checkScript(name, script string) (string, string, error) {
	name, script = strings.TrimSpace(name), strings.TrimSpace(strings.ReplaceAll(script, "\r\n", "\n"))
	switch {
	case name == "":
		return "", "", errors.New("give it a name")
	case utf8.RuneCountInString(name) > maxCustomName || strings.ContainsAny(name, "\n\r\t\x00"):
		return "", "", fmt.Errorf("the name can have one line of up to %d characters", maxCustomName)
	case script == "":
		return "", "", errors.New("write what it should run")
	case len(script) > maxScript || strings.Contains(script, "\x00"):
		return "", "", errors.New("the script is too long; put it in a file and run that")
	}
	return name, script, nil
}

// runsOn returns what runs the fix on m, where its service is, or why nothing can.
func (o *Own) runsOn(m *Machine) (collect.Scripter, error) {
	s := m.scripter()
	switch {
	case o == nil:
		return nil, errNoFix
	case s == nil:
		return nil, errors.New("the agent can't run a script on this machine")
	case m.Name != o.Host:
		return nil, fmt.Errorf("%s was written for %s, and the service is on %s now; save it again to have it run there", o.Name, o.Host, m.Name)
	}
	return s, nil
}

// PutOwn adds a fix to a service, or changes the one with the same ID.
func (f *Fixer) PutOwn(id string, o Own) error {
	t, err := f.thing(id)
	if err != nil {
		return err
	}
	if t.machine.scripter() == nil {
		return errors.New("the agent can't run a script on this machine")
	}
	if !customID.MatchString(o.ID) {
		return errors.New("that is not an ID")
	}
	if o.Name, o.Script, err = checkScript(o.Name, o.Script); err != nil {
		return err
	}
	o.Host = t.machine.Name
	return f.changeOwn(id, o.ID, func(c *Choice) error {
		fixes := slices.Clone(c.Fixes)
		if slices.ContainsFunc(fixes, func(x Own) bool { return x.ID != o.ID && strings.EqualFold(x.Name, o.Name) }) {
			return fmt.Errorf("this service has a fix called %s already", o.Name)
		}
		if i := slices.IndexFunc(fixes, func(x Own) bool { return x.ID == o.ID }); i >= 0 {
			fixes[i] = o
		} else if fixes = append(fixes, o); len(fixes) > maxOwn {
			return fmt.Errorf("no more than %d fixes for one service", maxOwn)
		}
		c.Fixes = fixes
		return nil
	})
}

// DeleteOwn removes a fix. If it was the one that is run by itself, the service is
// left alone from then on.
func (f *Fixer) DeleteOwn(id, own string) error {
	if _, err := f.thing(id); err != nil {
		return err
	}
	return f.changeOwn(id, own, func(c *Choice) error {
		if c.own(own) == nil {
			return errNoFix
		}
		c.Fixes = slices.DeleteFunc(slices.Clone(c.Fixes), func(x Own) bool { return x.ID == own })
		if c.AutoFix == own {
			c.AutoFix = ""
		}
		return nil
	})
}

// changeOwn saves another choice, in which one fix is another now.
func (f *Fixer) changeOwn(id, own string, edit func(*Choice) error) error {
	auto := ""
	err := f.change(id, func(c *Choice) error {
		err := edit(c)
		auto = c.AutoFix
		return err
	})
	if err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.last, ranKey("service:"+id, own))
	if auto == own {
		delete(f.watched, id) // another script may help
	}
	return nil
}

// ranKey is where the outcome of a service's fix is kept.
func ranKey(key, own string) string { return key + "/" + own }

// runOwn runs a fix of a service and waits until that is well.
func (f *Fixer) runOwn(ctx context.Context, key, own, from string) (string, error) {
	j, o, s, err := f.beginOwn(key, own)
	if err != nil {
		return "", err
	}
	text, err := inTime(ctx, fixTimeout+wellTimeout, func(ctx context.Context) (string, error) {
		j.began = f.now()
		sctx, cancel := context.WithTimeout(ctx, fixTimeout)
		out, err := s.Script(sctx, o.Script)
		cancel()
		took := f.now().Sub(j.began)
		if errors.Is(err, context.DeadlineExceeded) {
			err = tooLong()
		}
		ran := outcome(j.began, out, err)
		_, err = customText(Custom{Name: o.Name}, from, out, took, err)
		if err == nil && !j.wellSoon(ctx) {
			err = fmt.Errorf("%s was run, but %s still isn't well", o.Name, j.thing.name)
		}
		f.endOwn(j, o, from, ran, err)
		return fmt.Sprintf("%s is done after %s, and %s is well", o.Name, seconds(took), j.thing.name), err
	})
	switch {
	case errors.Is(err, ErrSlow):
		return "", ErrStillRuns
	case err != nil:
		return "", err
	}
	return text, nil
}

func (f *Fixer) beginOwn(key, own string) (*job, *Own, collect.Scripter, error) {
	id, ok := strings.CutPrefix(key, "service:")
	t, err := f.thing(id)
	if !ok || err != nil {
		return nil, nil, nil, ErrUnknown
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.on {
		return nil, nil, nil, ErrOff
	}
	o := f.chosen[id].own(own)
	s, err := o.runsOn(t.machine)
	switch {
	case err != nil:
		return nil, nil, nil, err
	case f.busy[key]:
		return nil, nil, nil, fmt.Errorf("something is being done about %s already", t.name)
	}
	f.busy[key] = true
	return &job{Fixer: f, thing: t, what: DoFix + own}, o, s, nil
}

func (f *Fixer) endOwn(j *job, o *Own, from string, ran *Outcome, err error) {
	kind, text := watched.EventFix, fmt.Sprintf("had its fix %q run by Argus", o.Name)
	if err != nil {
		kind, text = watched.EventUnfixed, fmt.Sprintf("wasn't helped by its fix %q, run by Argus", o.Name)
	}
	text += from
	// Not what it printed: there may be a password in it.
	f.log.Info("fix", "what", j.thing.name, "host", o.Host, "kind", "script", "result", text)
	if err := watched.Add(f.db, watched.Event{At: j.began.Unix(), Key: j.thing.key, Kind: kind, Name: j.thing.name, Host: j.thing.host, Text: text}); err != nil {
		f.log.Error("remembering a fix", "err", err)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.busy, j.thing.key)
	f.last[ranKey(j.thing.key, o.ID)] = ran
	if from != ByItself {
		f.byHand(j, err)
	}
}

func tooLong() error {
	return fmt.Errorf("it took longer than %d minutes, so it was ended", int(fixTimeout.Minutes()))
}

// outcome is how a script went, for the agent's own computer.
func outcome(began time.Time, out string, err error) *Outcome {
	if err != nil && !errors.Is(err, collect.ErrScript) {
		out = strings.TrimSpace(out + "\n" + sentence(err))
	}
	return &Outcome{At: began, Well: err == nil, Output: out}
}

// readyForFix reports whether a fix of a service should be run by itself. As there
// is only one try, the service has to count as down for that, and not just be
// missing for a moment.
func (f *Fixer) readyForFix(id, own string) (ready bool, later time.Duration) {
	t, err := f.thing(id)
	if err != nil || !t.machine.inReach(f.snaps()) {
		return false, time.Minute
	}
	f.mu.Lock()
	o := f.chosen[id].own(own)
	f.mu.Unlock()
	if _, err := o.runsOn(t.machine); err != nil {
		return false, time.Minute
	}
	return f.isDown(id), settle
}

func (f *Fixer) isDown(id string) bool {
	for _, s := range f.services.Now().Services {
		if s.ID == id {
			return s.Status != nil && s.Status.Down
		}
	}
	return false
}
