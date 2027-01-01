// Package pause keeps Argus from crying wolf: what somebody works on can be
// paused, and a machine that is down is one problem instead of one for each
// service on it.
package pause

import (
	"errors"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/lostb053/Argus100/agent/internal/collect"
	"github.com/lostb053/Argus100/agent/internal/data"
	"github.com/lostb053/Argus100/agent/internal/health"
	"github.com/lostb053/Argus100/agent/internal/services"
)

const (
	servicePrefix = "service:"
	machinePrefix = "machine:"
)

// longest is how long a pause may be, so that nothing is forgotten for good.
const longest = 24 * time.Hour

// ErrUnknown means there is nothing with that key to pause.
var ErrUnknown = errors.New("there is no such service or machine")

// Pause is a service or a machine that is left alone for a while.
type Pause struct {
	Key   string    `json:"key"` // "service:" and its ID, or "machine:" and its name
	Name  string    `json:"name"`
	Until time.Time `json:"until"`
	// Covers are the keys of the services on a machine, which are paused with it.
	Covers []string `json:"covers,omitempty"`
}

// Keeper knows what is paused, and what runs where.
type Keeper struct {
	db     *data.DB
	places []services.Place
	list   func() *services.List
	now    func() time.Time
	here   []string

	mu    sync.Mutex
	until map[string]int64 // in Unix seconds
}

// New returns a keeper for the machines at places. list returns the services, or
// nil.
func New(db *data.DB, places []services.Place, list func() *services.List) (*Keeper, error) {
	k := &Keeper{db: db, places: places, list: list, now: time.Now, here: services.OwnAddresses(), until: map[string]int64{}}
	return k, data.Setting(db, data.SettingPauses, &k.until)
}

// Machine is one that the agent reads, for choosing where a service runs.
type Machine struct {
	Name string `json:"name"`
	// Addresses are where it is reached. Here they are empty for the agent's own
	// computer, which has several.
	Addresses []services.Address `json:"addresses"`
	Local     bool               `json:"local,omitempty"`
	// Host is the ID of the host of services that it is, if there is one yet.
	Host string `json:"host,omitempty"`
}

// Machines returns those the agent reads, and which of hosts each of them is.
func (k *Keeper) Machines(hosts []services.Host) []Machine {
	out := []Machine{}
	if k == nil {
		return out
	}
	for _, p := range k.places {
		m := Machine{Name: p.Name, Local: p.Local, Addresses: []services.Address{}}
		if !p.Local && p.Address != "" {
			m.Addresses = []services.Address{{Address: p.Address, Priority: 1}}
		}
		out = append(out, m)
	}
	for _, h := range hosts {
		if i := services.PlaceOf(h, k.places, k.here); i >= 0 && out[i].Host == "" {
			out[i].Host = h.ID
		}
	}
	return out
}

// machineOf names the machine that a host of services is, or nothing.
func (k *Keeper) machineOf(h services.Host) string {
	if i := services.PlaceOf(h, k.places, k.here); i >= 0 {
		return k.places[i].Name
	}
	return ""
}

// known are the services by the key of their problem.
type known struct{ name, machine string }

func (k *Keeper) known() map[string]known {
	out := map[string]known{}
	l := k.list()
	if l == nil {
		return out
	}
	machines := map[string]string{}
	for _, h := range l.Hosts {
		machines[h.ID] = k.machineOf(h)
	}
	for _, s := range l.Services {
		out[servicePrefix+s.ID] = known{s.Name, machines[s.Host]}
	}
	return out
}

func (k *Keeper) paused(key string) bool { return k.until[key] > k.now().Unix() }

// Paused reports whether a service is, by itself or with its machine.
func (k *Keeper) Paused(service string) bool {
	if k == nil {
		return false
	}
	machine := k.known()[servicePrefix+service].machine
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.paused(servicePrefix+service) || machine != "" && k.paused(machinePrefix+machine)
}

// Awake returns the machines that are not paused.
func (k *Keeper) Awake(snaps []collect.Snapshot) []collect.Snapshot {
	if k == nil {
		return snaps
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	return slices.DeleteFunc(slices.Clone(snaps), func(s collect.Snapshot) bool { return k.paused(machinePrefix + s.Name) })
}

// Pauses lists them, the one that ends first at the top.
func (k *Keeper) Pauses() []Pause {
	out := []Pause{}
	if k == nil {
		return out
	}
	names := k.known()
	k.mu.Lock()
	defer k.mu.Unlock()
	for key, until := range k.until {
		if !k.paused(key) {
			continue
		}
		p := Pause{Key: key, Until: time.Unix(until, 0)}
		if m, ok := strings.CutPrefix(key, machinePrefix); ok {
			p.Name = m
			for service, on := range names {
				if on.machine == m {
					p.Covers = append(p.Covers, service)
				}
			}
			slices.Sort(p.Covers)
		} else if s, ok := names[key]; ok {
			p.Name = s.name
		} else {
			continue // it was deleted
		}
		out = append(out, p)
	}
	slices.SortFunc(out, func(a, b Pause) int {
		if c := a.Until.Compare(b.Until); c != 0 {
			return c
		}
		return strings.Compare(a.Key, b.Key)
	})
	return out
}

// Set pauses something for so long, or ends its pause when that is 0.
func (k *Keeper) Set(key string, lasts time.Duration) error {
	machine, isMachine := strings.CutPrefix(key, machinePrefix)
	_, isService := k.known()[key]
	switch {
	case isMachine && !slices.ContainsFunc(k.places, func(p services.Place) bool { return p.Name == machine }), !isMachine && !isService:
		return ErrUnknown
	case lasts < 0 || lasts > longest:
		return errors.New("a pause can last up to 24 hours")
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	next := maps.Clone(k.until)
	maps.DeleteFunc(next, func(_ string, until int64) bool { return until <= k.now().Unix() })
	delete(next, key)
	if lasts > 0 {
		next[key] = k.now().Add(lasts).Unix()
	}
	if err := data.SetSetting(k.db, data.SettingPauses, next); err != nil {
		return err
	}
	k.until = next
	return nil
}

// Quiet leaves out what is paused, and puts the services on a machine that is
// down into the problem of that machine.
func (k *Keeper) Quiet(all []health.Problem) []health.Problem {
	if k == nil {
		return all
	}
	on := k.known()
	k.mu.Lock()
	defer k.mu.Unlock()
	down := map[string]int{}
	out := make([]health.Problem, 0, len(all))
	for _, p := range all {
		host := p.Host
		if s, ok := on[p.Key]; ok {
			host = s.machine
		}
		if k.paused(p.Key) || host != "" && k.paused(machinePrefix+host) {
			continue
		}
		if p.Key == p.Host+":down" {
			down[p.Host] = len(out)
		}
		out = append(out, p)
	}
	if len(down) == 0 {
		return out
	}
	with := map[string][]string{}
	for _, p := range out {
		if s, ok := on[p.Key]; ok {
			if i, ok := down[s.machine]; ok {
				with[s.machine] = append(with[s.machine], s.name)
				out[i].Covers = append(out[i].Covers, p.Key)
			}
		}
	}
	for m, names := range with {
		out[down[m]].Text += ", and so " + is(names) + " down"
	}
	return slices.DeleteFunc(out, func(p health.Problem) bool {
		s, ok := on[p.Key]
		_, isDown := down[s.machine]
		return ok && isDown
	})
}

func is(names []string) string {
	last := len(names) - 1
	if last == 0 {
		return names[0] + " is"
	}
	return strings.Join(names[:last], ", ") + " and " + names[last] + " are"
}

// Doubtful returns the services whose machine missed the last look. It will be
// clear in a moment whether the machine is what is down.
func (k *Keeper) Doubtful(snaps []collect.Snapshot) map[string]bool {
	out := map[string]bool{}
	if k == nil {
		return out
	}
	missed := map[string]bool{}
	for _, s := range snaps {
		missed[s.Name] = s.Missed
	}
	for key, s := range k.known() {
		if missed[s.machine] {
			out[key] = true
		}
	}
	return out
}
