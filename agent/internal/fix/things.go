package fix

import (
	"maps"
	"slices"

	"github.com/lostb053/Argus100/agent/internal/collect"
	"github.com/lostb053/Argus100/agent/internal/services"
)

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
	here := services.OwnAddresses()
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

// machineOf finds the machine that services run on.
func (f *Fixer) machineOf(h services.Host, here []string) *Machine {
	places := make([]services.Place, len(f.machines))
	for i, m := range f.machines {
		places[i] = services.Place{Name: m.Name, Address: m.Address, Local: m.Local}
	}
	if i := services.PlaceOf(h, places, here); i >= 0 {
		return &f.machines[i]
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
