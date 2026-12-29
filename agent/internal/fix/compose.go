package fix

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/lostb053/Argus100/agent/internal/collect"
	"github.com/lostb053/Argus100/agent/internal/compose"
	"github.com/lostb053/Argus100/agent/internal/services"
)

// ComposeFile is one that containers were made from.
type ComposeFile struct {
	Machine string `json:"machine"`
	Path    string `json:"path"`
}

// Composes is where Compose files may be, and those that are known.
type Composes struct {
	Machines []ComposeMachine `json:"machines"`
	Files    []ComposeFile    `json:"files"`
}

// ComposeMachine is one whose files can be read.
type ComposeMachine struct {
	Name  string `json:"name"`
	Local bool   `json:"local"`
}

// Composed is what a Compose file says about the services on its machine.
type Composed struct {
	ComposeFile
	Rows []ComposeRow `json:"rows"`
	// Services are all that a row can be about.
	Services []LogName `json:"services"`
}

// ComposeRow is one entry of the file, and the service that it seems to be. An
// entry behind several services has a row for each.
type ComposeRow struct {
	Entry     string   `json:"entry"`
	Container string   `json:"container"`
	Image     string   `json:"image,omitempty"`
	Ports     []int    `json:"ports"`
	Logs      []string `json:"logs"`
	// Service is the ID of the one that fits, or empty.
	Service string `json:"service,omitempty"`
	// Set means that this service has all of that already.
	Set bool `json:"set,omitempty"`
}

// ComposeMatch is what somebody decided about one row.
type ComposeMatch struct {
	Entry   string `json:"entry"`
	Service string `json:"service"`
}

// Composes lists the Compose files that are known on all machines.
func (f *Fixer) Composes(ctx context.Context) Composes {
	out := Composes{Machines: []ComposeMachine{}, Files: []ComposeFile{}}
	ctx, cancel := context.WithTimeout(ctx, askTimeout)
	defer cancel()
	snaps := f.snaps()
	for i := range f.machines {
		m := &f.machines[i]
		ctl := m.controller()
		if ctl == nil || !m.inReach(snaps) {
			continue
		}
		out.Machines = append(out.Machines, ComposeMachine{m.Name, m.Local})
		files, err := ctl.Composes(ctx)
		if err != nil {
			f.log.Debug("looking for Compose files", "host", m.Name, "err", err) // most have no Docker
		}
		for _, p := range files {
			out.Files = append(out.Files, ComposeFile{m.Name, p})
		}
	}
	return out
}

// ReadCompose finds the services that are in a Compose file.
func (f *Fixer) ReadCompose(ctx context.Context, file ComposeFile) (*Composed, error) {
	m := f.machine(file.Machine)
	ctl := m.controller()
	if ctl == nil {
		return nil, errors.New("the agent can't read files on this machine")
	}
	ctx, cancel := context.WithTimeout(ctx, optionsTimeout)
	defer cancel()
	text, err := ctl.Read(ctx, file.Path)
	if err != nil {
		return nil, err
	}
	env, err := ctl.Read(ctx, compose.Beside(file.Path, ".env"))
	if err != nil {
		env = nil // few have one
	}
	entries, err := compose.Parse(text, env, file.Path)
	if err != nil {
		return nil, err
	}
	var folders []string
	for _, e := range entries {
		folders = append(folders, e.Folders...)
	}
	slices.Sort(folders)
	folders = slices.Compact(folders)
	logs, err := ctl.LogsIn(ctx, folders)
	if err != nil {
		return nil, fmt.Errorf("looking for logs: %w", err)
	}

	var here []thing
	out := &Composed{ComposeFile: file, Rows: []ComposeRow{}, Services: []LogName{}}
	for _, t := range f.things() {
		if id, ok := strings.CutPrefix(t.key, "service:"); ok && t.machine != nil && t.machine.Name == m.Name {
			here = append(here, t)
			out.Services = append(out.Services, LogName{id, t.name})
		}
	}
	f.rename(entries, m.Name)
	fits := match(entries, here)
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, e := range entries {
		row := ComposeRow{Entry: e.Name, Container: e.Container, Image: e.Image, Ports: e.Ports, Logs: []string{}}
		if row.Ports == nil {
			row.Ports = []int{}
		}
		for _, d := range e.Folders {
			for _, l := range logs[d] {
				if !slices.Contains(row.Logs, l) {
					row.Logs = append(row.Logs, l)
				}
			}
		}
		found := false
		for _, t := range here {
			id := strings.TrimPrefix(t.key, "service:")
			c := f.chosen[id]
			// What somebody chose by hand stays, unless it is this one.
			if fits[t.key] != e.Name || c.on(m) && (c.Kind != collect.UnitDocker || c.Name != e.Container) {
				continue
			}
			row.Service, found = id, true
			row.Set = c.on(m) && !slices.ContainsFunc(row.Logs, func(l string) bool { return !slices.Contains(c.Logs, l) })
			out.Rows = append(out.Rows, row)
		}
		if !found {
			out.Rows = append(out.Rows, row)
		}
	}
	return out, nil
}

// rename uses the names that the containers really have, which older versions of
// Compose made with other signs.
func (f *Fixer) rename(entries []compose.Entry, machine string) {
	for _, s := range f.snaps() {
		if s.Name != machine {
			continue
		}
		for i := range entries {
			for _, u := range s.Units {
				if u.Kind == collect.UnitDocker && strings.ReplaceAll(u.Name, "_", "-") == strings.ReplaceAll(entries[i].Container, "_", "-") {
					entries[i].Container = u.Name
				}
			}
		}
	}
}

// match finds the entry behind each service, by the key of the thing. Where
// more than one may be, it is left open.
func match(entries []compose.Entry, things []thing) map[string]string {
	fits := func(e compose.Entry, t thing) bool {
		image := e.Image[strings.LastIndex(e.Image, "/")+1:]
		image, _, _ = strings.Cut(image, ":")
		return slices.ContainsFunc([]string{e.Name, e.Container, image}, func(n string) bool { return collect.Fits(n, t.names) })
	}
	out := map[string]string{}
	for _, t := range things {
		var by, named []compose.Entry
		runsIn := ""
		for _, e := range entries {
			if t.container != "" && t.container == e.Container && len(e.Behind) == 0 {
				runsIn = e.Name
			}
			if slices.Contains(e.Ports, t.port) {
				by = append(by, e)
				for _, b := range entries {
					if slices.Contains(e.Behind, b.Name) {
						by = append(by, b)
					}
				}
			} else if e.Unlisted && fits(e, t) {
				named = append(named, e)
			}
		}
		if len(by) > 1 {
			by = slices.DeleteFunc(by, func(e compose.Entry) bool { return !fits(e, t) })
		} else if len(by) == 0 {
			by = named
		}
		switch {
		case runsIn != "":
			out[t.key] = runsIn
		case len(by) == 1:
			out[t.key] = by[0].Name
		}
	}
	// Without a port, two services can't be told apart by their kind.
	for _, e := range entries {
		var same []string
		for _, t := range things {
			if out[t.key] == e.Name && !slices.Contains(e.Ports, t.port) && e.Unlisted && t.container != e.Container {
				same = append(same, t.key)
			}
		}
		if len(same) > 1 {
			for _, k := range same {
				delete(out, k)
			}
		}
	}
	return out
}

// UseCompose sets services to run in the containers of a Compose file, and adds
// their logs. The rest of what was set for them stays.
func (f *Fixer) UseCompose(ctx context.Context, file ComposeFile, matches []ComposeMatch) error {
	read, err := f.ReadCompose(ctx, file)
	if err != nil {
		return err
	}
	err = f.choose(func(was map[string]Choice) (map[string]Choice, error) { return f.fromCompose(file, read, matches, was) })
	if err != nil {
		return err
	}
	f.find(ctx, false)
	return nil
}

func (f *Fixer) fromCompose(file ComposeFile, read *Composed, matches []ComposeMatch, was map[string]Choice) (map[string]Choice, error) {
	changed := map[string]Choice{}
	for _, m := range matches {
		i := slices.IndexFunc(read.Rows, func(r ComposeRow) bool { return r.Entry == m.Entry })
		if i < 0 {
			return nil, fmt.Errorf("%q is not in the file", m.Entry)
		}
		if !slices.ContainsFunc(read.Services, func(s LogName) bool { return s.ID == m.Service }) {
			return nil, services.ErrNotFound
		}
		if _, twice := changed[m.Service]; twice {
			return nil, errors.New("a service can only be one of the containers")
		}
		c := was[m.Service]
		c.Kind, c.Name, c.Logs = collect.UnitDocker, read.Rows[i].Container, slices.Concat(c.Logs, read.Rows[i].Logs)
		if err := c.check(f.machine(file.Machine)); err != nil {
			return nil, err
		}
		changed[m.Service] = c
	}
	return changed, nil
}
