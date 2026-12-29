package fix

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/lostb053/Argus100/agent/internal/collect"
	"github.com/lostb053/Argus100/agent/internal/data"
)

// Choice is what somebody set for a service: how it runs, whether it is started
// again by itself, and where its logs are.
type Choice struct {
	// Machine is where that is. On another one, the choice means nothing.
	Machine string `json:"machine,omitempty"`
	// Kind is that of a unit or collect.WayProgram, and empty to have Argus find
	// out by itself.
	Kind string `json:"kind"`
	// Name is that of the container or service.
	Name string `json:"name,omitempty"`
	Own  bool   `json:"own,omitempty"` // see collect.Way
	// Path is that of a program, and Options what it is started with. Without
	// them it is started like the last time that Argus saw it.
	Path    string `json:"path,omitempty"`
	Options string `json:"options,omitempty"`
	// Auto has it started again by itself. AutoFix is the ID of the one of its
	// Fixes that is run instead, so only one of them is ever set.
	Auto    bool     `json:"auto"`
	AutoFix string   `json:"autoFix,omitempty"`
	Fixes   []Own    `json:"fixes,omitempty"`
	Logs    []string `json:"logs"`
}

// byItself reports whether anything is done about the service by itself.
func (c Choice) byItself() bool { return c.Auto || c.AutoFix != "" }

const maxLogs = 20

// on reports whether it says how something runs on m.
func (c Choice) on(m *Machine) bool { return c.Kind != "" && m != nil && c.Machine == m.Name }

func (c Choice) way(port int) collect.Way {
	w := collect.Way{Kind: c.Kind, Name: c.Name, Own: c.Own}
	if c.Kind == collect.WayProgram {
		w.Name, w.Path, w.Dir, w.Port = base(c.Path), c.Path, folder(c.Path), port
		if c.Options != "" {
			w.Line = `"` + c.Path + `" ` + c.Options
		}
	}
	return w
}

// made reports whether k follows from the choice.
func (c Choice) made(k known) bool {
	w := c.way(0)
	return k.Machine == c.Machine && k.Way.Kind == w.Kind && strings.EqualFold(k.Way.Name, w.Name) && strings.EqualFold(k.Way.Path, w.Path) && (w.Line == "" || w.Line == k.Way.Line)
}

// merge completes what was chosen with what was found out about the same program.
func merge(chosen, found collect.Way) collect.Way {
	if chosen.Kind != collect.WayProgram || found.Kind != chosen.Kind {
		return chosen
	}
	if found.Path == "" { // that is not told about the programs of others
		chosen.Denied = found.Denied && strings.EqualFold(found.Name, chosen.Name)
		return chosen
	}
	if !strings.EqualFold(found.Path, chosen.Path) {
		return chosen
	}
	chosen.Denied = found.Denied
	if found.Dir != "" {
		chosen.Dir = found.Dir
	}
	if chosen.Line == "" {
		chosen.Line = found.Line
	}
	return chosen
}

// Paths may be those of another system.
func base(p string) string { return p[strings.LastIndexAny(p, `/\`)+1:] }

func folder(p string) string { return p[:max(strings.LastIndexAny(p, `/\`), 0)] }

func absolute(p string) bool {
	return path.IsAbs(p) || filepath.IsAbs(p) || len(p) > 2 && p[1] == ':' && (p[2] == '\\' || p[2] == '/')
}

// check completes a choice, or says what is wrong with it.
func (c *Choice) check(m *Machine) error {
	c.Name, c.Path, c.Options = strings.TrimSpace(c.Name), strings.Trim(strings.TrimSpace(c.Path), `"`), strings.TrimSpace(c.Options)
	c.Machine = ""
	if m != nil {
		c.Machine = m.Name
	}
	switch c.Kind {
	case "":
		c.Name, c.Path, c.Options, c.Own = "", "", "", false
	case collect.WayProgram:
		c.Name, c.Own = "", false
		if !absolute(c.Path) {
			return errors.New("choose the program's file")
		}
		if m != nil && m.Local {
			info, err := os.Stat(c.Path)
			if err != nil || info.IsDir() {
				return errors.New("there is no such program")
			}
		}
	case collect.UnitDocker, collect.UnitSystemd, collect.UnitWindows:
		c.Path, c.Options = "", ""
		if !collect.SafeName(c.Name, c.Kind) {
			return errors.New("choose what it is called")
		}
	default:
		return fmt.Errorf("there is no kind %q", c.Kind)
	}
	if c.Kind != "" && m == nil {
		return errors.New("the agent can't run anything on this machine")
	}
	logs := []string{}
	for _, l := range c.Logs {
		if l = strings.Trim(strings.TrimSpace(l), `"`); l == "" || slices.Contains(logs, l) {
			continue
		}
		if !absolute(l) {
			return fmt.Errorf("%q is not the whole path of a log", l)
		}
		logs = append(logs, l)
	}
	if len(logs) > maxLogs {
		return fmt.Errorf("no more than %d logs", maxLogs)
	}
	c.Logs = logs
	return nil
}

func (f *Fixer) loadChoices() {
	raw, err := f.db.Secret(f.db, data.SecretChoices)
	if err == nil {
		err = json.Unmarshal(raw, &f.chosen)
	}
	if err != nil && !errors.Is(err, data.ErrNoSecret) {
		f.chosenErr = fmt.Errorf("what was set for the services can't be read: %w", err)
		f.log.Error("reading how services were set to run", "err", err)
	}
	if f.chosen == nil {
		f.chosen = map[string]Choice{}
	}
}

// Broken says what was saved but can't be read, if anything.
func (f *Fixer) Broken() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	return errors.Join(f.chosenErr, f.customErr)
}

// change saves another choice for one service.
func (f *Fixer) change(id string, edit func(*Choice) error) error {
	return f.choose(func(was map[string]Choice) (map[string]Choice, error) {
		c := was[id]
		err := edit(&c)
		return map[string]Choice{id: c}, err
	})
}

// choose saves choices by the ID of their service, all of them or none. edit makes
// the new ones from those there are, which it must not change. Nobody else can
// change one meanwhile.
func (f *Fixer) choose(edit func(was map[string]Choice) (map[string]Choice, error)) error {
	there := f.services.Now().Services
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.chosenErr != nil {
		return f.chosenErr // or they would be replaced
	}
	changed, err := edit(f.chosen)
	if err != nil {
		return err
	}
	next := map[string]Choice{}
	for _, s := range there { // those of deleted services go
		c, ok := changed[s.ID]
		if !ok {
			c, ok = f.chosen[s.ID]
		}
		if ok && (c.Kind != "" || c.byItself() || len(c.Fixes) > 0 || len(c.Logs) > 0) {
			next[s.ID] = c
		}
	}
	raw, err := json.Marshal(next)
	if err != nil {
		return err
	}
	if err := f.db.SetSecret(f.db, data.SecretChoices, raw); err != nil {
		return fmt.Errorf("saving it: %w", err)
	}
	f.saved.Ways = maps.Clone(f.saved.Ways) // find works with the one before
	for id, c := range changed {
		if was := f.chosen[id]; was.Kind != c.Kind || c.Kind != "" && !c.made(f.saved.Ways["service:"+id]) {
			delete(f.saved.Ways, "service:"+id)
		}
		if was := f.chosen[id]; !c.byItself() || c.Auto != was.Auto || c.AutoFix != was.AutoFix {
			delete(f.watched, id)
		}
	}
	f.chosen = next
	return nil
}
