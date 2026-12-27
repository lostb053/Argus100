package fix

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/lostb053/Argus100/agent/internal/collect"
	"github.com/lostb053/Argus100/agent/internal/data"
	"github.com/lostb053/Argus100/agent/internal/eyes"
)

// customPrefix is before the ID of a fix that somebody wrote, in its key.
const customPrefix = "custom:"

const (
	maxCustom     = 100
	maxCustomName = 60
	maxScript     = 64 << 10
)

var (
	// ErrNoCustom means that there is no such fix.
	ErrNoCustom = errors.New("there is no such fix")
	// ErrStillRuns means that a script takes longer than whoever asked can wait.
	ErrStillRuns = errors.New("it is still running; what happened will be listed with the events")

	customID = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
)

// Custom is a fix that somebody wrote: a name, and the script that is run for it.
type Custom struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Host is the machine it runs on. Empty means the agent's own computer.
	Host   string `json:"host"`
	Script string `json:"script"`
}

// Outcome is how the last run of a script went. It is not kept for longer than the
// agent runs.
type Outcome struct {
	At     time.Time `json:"at"`
	Well   bool      `json:"well"`
	Output string    `json:"output"`
}

// PublicCustom is one of them for the agent's own computer.
type PublicCustom struct {
	Custom
	Key  string   `json:"key"`
	Busy bool     `json:"busy,omitempty"`
	Last *Outcome `json:"last,omitempty"`
}

// Offer is one of them for everybody who may see how things are. What it does stays
// on the agent's own computer.
type Offer struct {
	Key  string `json:"key"`
	Name string `json:"name"`
	Host string `json:"host"`
	Busy bool   `json:"busy,omitempty"`
}

func (f *Fixer) loadCustom() {
	raw, err := f.db.Secret(f.db, data.SecretCustom)
	if err == nil {
		err = json.Unmarshal(raw, &f.custom)
	}
	if err != nil && !errors.Is(err, data.ErrNoSecret) {
		f.customErr = fmt.Errorf("the saved fixes can't be read: %w", err)
		f.log.Error("reading the fixes that were added", "err", err)
	}
}

func (m *Machine) scripter() collect.Scripter {
	if m == nil {
		return nil
	}
	s, _ := m.Starter.(collect.Scripter)
	return s
}

// scriptable names the machines that scripts can run on, the agent's own first.
func (f *Fixer) scriptable() []string {
	own, others := []string{}, []string{}
	for i := range f.machines {
		switch m := &f.machines[i]; {
		case m.scripter() == nil:
		case m.Local:
			own = append(own, m.Name)
		default:
			others = append(others, m.Name)
		}
	}
	return append(own, others...)
}

// PutCustom adds a fix, or changes the one with the same ID.
func (f *Fixer) PutCustom(c Custom) error {
	c.Name, c.Script = strings.TrimSpace(c.Name), strings.TrimSpace(strings.ReplaceAll(c.Script, "\r\n", "\n"))
	hosts := f.scriptable()
	if c.Host == "" && len(hosts) > 0 {
		c.Host = hosts[0]
	}
	switch {
	case !customID.MatchString(c.ID):
		return errors.New("that is not an ID")
	case c.Name == "":
		return errors.New("give it a name")
	case utf8.RuneCountInString(c.Name) > maxCustomName || strings.ContainsAny(c.Name, "\n\r\t\x00"):
		return fmt.Errorf("the name can have one line of up to %d characters", maxCustomName)
	case c.Script == "":
		return errors.New("write what it should run")
	case len(c.Script) > maxScript || strings.Contains(c.Script, "\x00"):
		return errors.New("the script is too long; put it in a file and run that")
	case !slices.Contains(hosts, c.Host):
		return fmt.Errorf("the agent can't run a script on %q", c.Host)
	}
	return f.changeCustom(func(all []Custom) ([]Custom, error) {
		if slices.ContainsFunc(all, func(o Custom) bool { return o.ID != c.ID && strings.EqualFold(o.Name, c.Name) }) {
			return nil, fmt.Errorf("there is a fix called %s already", c.Name)
		}
		if i := slices.IndexFunc(all, func(o Custom) bool { return o.ID == c.ID }); i >= 0 {
			all[i] = c
			return all, nil
		}
		if len(all) >= maxCustom {
			return nil, fmt.Errorf("no more than %d fixes", maxCustom)
		}
		return append(all, c), nil
	})
}

// DeleteCustom removes a fix.
func (f *Fixer) DeleteCustom(id string) error {
	return f.changeCustom(func(all []Custom) ([]Custom, error) {
		rest := slices.DeleteFunc(all, func(c Custom) bool { return c.ID == id })
		if len(rest) == len(f.custom) {
			return nil, ErrNoCustom
		}
		return rest, nil
	})
}

// changeCustom saves what change makes of a copy of them.
func (f *Fixer) changeCustom(change func([]Custom) ([]Custom, error)) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.customErr != nil {
		return f.customErr // or they would be replaced
	}
	next, err := change(slices.Clone(f.custom))
	if err != nil {
		return err
	}
	raw, err := json.Marshal(next)
	if err != nil {
		return err
	}
	if err := f.db.SetSecret(f.db, data.SecretCustom, raw); err != nil {
		return fmt.Errorf("saving it: %w", err)
	}
	f.custom = next
	return nil
}

// Offers lists the fixes that people added, as long as fixes are on.
func (f *Fixer) Offers() []Offer {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := []Offer{}
	if !f.on {
		return out
	}
	for _, c := range f.custom {
		out = append(out, Offer{Key: customPrefix + c.ID, Name: c.Name, Host: c.Host, Busy: f.busy[customPrefix+c.ID]})
	}
	return out
}

// customs is Offers with everything. Call it with f.mu held.
func (f *Fixer) customs() []PublicCustom {
	out := []PublicCustom{}
	for _, c := range f.custom {
		key := customPrefix + c.ID
		out = append(out, PublicCustom{Custom: c, Key: key, Busy: f.busy[key], Last: f.last[c.ID]})
	}
	return out
}

// runCustom runs the script of a fix, and says how that went.
func (f *Fixer) runCustom(ctx context.Context, id, from string) (string, error) {
	c, s, err := f.beginCustom(id)
	if err != nil {
		return "", err
	}
	text, err := inTime(ctx, func(ctx context.Context) (string, error) {
		began := f.now()
		out, err := s.Script(ctx, c.Script)
		took := f.now().Sub(began)
		if errors.Is(err, context.DeadlineExceeded) {
			err = fmt.Errorf("it took longer than %d minutes, so it was ended", int(fixTimeout.Minutes()))
		}
		f.endCustom(c, from, began, out, err)
		return customText(c, from, out, took, err)
	})
	if errors.Is(err, ErrSlow) {
		err = ErrStillRuns
	}
	return text, err
}

func (f *Fixer) beginCustom(id string) (Custom, collect.Scripter, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.on {
		return Custom{}, nil, ErrOff
	}
	i := slices.IndexFunc(f.custom, func(c Custom) bool { return c.ID == id })
	if i < 0 {
		return Custom{}, nil, ErrUnknown
	}
	c := f.custom[i]
	s := f.machine(c.Host).scripter()
	switch {
	case s == nil:
		return Custom{}, nil, fmt.Errorf("the agent can't run anything on %s any more", c.Host)
	case f.busy[customPrefix+id]:
		return Custom{}, nil, fmt.Errorf("%s is running already", c.Name)
	}
	f.busy[customPrefix+id] = true
	return c, s, nil
}

// customText says how it went. What a script prints can be anything, and the
// connection of a phone isn't encrypted, so it stays on the agent's own computer.
func customText(c Custom, from, out string, took time.Duration, err error) (string, error) {
	last := collect.LastLine(out)
	if from == FromPhone {
		last = ""
	}
	switch {
	case err != nil && from == FromPhone && errors.Is(err, collect.ErrScript):
		return "", fmt.Errorf("%s didn't work: %w. What it printed is in the agent's window", c.Name, err)
	case err != nil && last != "":
		return "", fmt.Errorf("%s didn't work: %w: %s", c.Name, err, last)
	case err != nil:
		return "", fmt.Errorf("%s didn't work: %w", c.Name, err)
	case last != "":
		return fmt.Sprintf("%s is done after %s: %s", c.Name, seconds(took), last), nil
	}
	return fmt.Sprintf("%s is done after %s", c.Name, seconds(took)), nil
}

func (f *Fixer) endCustom(c Custom, from string, began time.Time, out string, err error) {
	kind, text := eyes.EventFix, "was run by Argus"
	if err != nil {
		kind, text = eyes.EventUnfixed, "didn't work when it was run by Argus"
	}
	text += from
	// Not what it printed: there may be a password in it.
	f.log.Info("fix", "what", c.Name, "host", c.Host, "kind", "script", "result", text, "err", err)
	if err := eyes.Add(f.db, eyes.Event{At: began.Unix(), Key: customPrefix + c.ID, Kind: kind, Name: c.Name, Host: c.Host, Text: text}); err != nil {
		f.log.Error("remembering a fix", "err", err)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.busy, customPrefix+c.ID)
	if err != nil && !errors.Is(err, collect.ErrScript) {
		out = strings.TrimSpace(out + "\n" + sentence(err))
	}
	f.last[c.ID] = &Outcome{At: began, Well: err == nil, Output: out}
}
