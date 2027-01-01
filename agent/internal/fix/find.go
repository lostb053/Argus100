package fix

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/lostb053/Argus100/agent/internal/collect"
	"github.com/lostb053/Argus100/agent/internal/data"
)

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
