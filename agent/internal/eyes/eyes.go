// Package eyes lists everything the agent watches, one eye for each: what the
// apps draw as the hundred eyes of Argus. It also remembers how each of them
// was, so they can be looked at as they were.
package eyes

import (
	"fmt"

	"github.com/lostb053/Argus100/agent/internal/collect"
	"github.com/lostb053/Argus100/agent/internal/health"
	"github.com/lostb053/Argus100/agent/internal/services"
)

// Kinds of things to watch.
const (
	KindService   = "service"
	KindMachine   = "machine"
	KindDisk      = "disk"  // a filesystem: how full it is
	KindDrive     = "drive" // the hardware: how healthy it is
	KindContainer = "container"
	KindUnit      = "unit" // a watched system service
)

// Eye is one thing that is watched.
type Eye struct {
	// Key stays the same as long as it is watched, e.g. "server:disk:/".
	Key  string `json:"key"`
	Kind string `json:"kind"`
	Name string `json:"name"`
	// Host is where it is.
	Host string `json:"host,omitempty"`
	// Level is unknown when it can't be seen or was switched off on purpose.
	Level health.Level `json:"level"`
	// Note says how it is in a few words, such as "71% full". It leaves out
	// what changes all the time.
	Note string `json:"note"`
}

// Look lists every service, then every machine with its disks and drives, then
// the containers and watched system services. Those that nobody watches, such as
// a failed systemd unit that never mattered, are left out.
func Look(snaps []collect.Snapshot, list *services.List) []Eye {
	out := []Eye{}
	if list != nil {
		for _, s := range list.Services {
			out = append(out, ofService(s, list.Hosts))
		}
	}
	for _, s := range snaps {
		see := func(kind, key, name string, l health.Level, note string) {
			if !s.OK && kind != KindMachine {
				l, note = health.Unknown, "no news"
			}
			out = append(out, Eye{Key: s.Name + ":" + key, Kind: kind, Name: name, Host: s.Name, Level: l, Note: note})
		}
		l, note := ofMachine(s)
		see(KindMachine, KindMachine, s.Name, l, note)
		for _, d := range s.Disks {
			l, note := health.DiskLevel(d)
			see(KindDisk, "disk:"+d.Mount, d.Mount, l, note)
		}
		for _, d := range s.Drives {
			l, note := ofDrive(d)
			see(KindDrive, "drive:"+d.Device, health.DriveName(d), l, note)
		}
	}
	for _, s := range snaps {
		for _, u := range s.Units {
			if u.Kind != collect.UnitDocker && !u.Watched {
				continue
			}
			e := Eye{Key: s.Name + ":unit:" + u.Name, Kind: KindUnit, Name: u.Name, Host: s.Name}
			if u.Kind == collect.UnitDocker {
				e.Kind = KindContainer
			}
			if e.Level, e.Note = ofUnit(u); !s.OK {
				e.Level, e.Note = health.Unknown, "no news"
			}
			out = append(out, e)
		}
	}
	return out
}

func ofService(s services.Public, hosts []services.Host) Eye {
	e := Eye{Key: "service:" + s.ID, Kind: KindService, Name: s.Name}
	for _, h := range hosts {
		if h.ID == s.Host {
			e.Host = h.Name
		}
	}
	switch st := s.Status; {
	case st == nil:
		e.Note = "not checked yet"
	case st.Down:
		e.Level, e.Note = health.Crit, "down: "+st.Error
	case !st.Online: // only once so far
		e.Level, e.Note = health.Warn, "did not answer: "+st.Error
	default:
		e.Level, e.Note = health.OK, "up"
	}
	return e
}

func ofMachine(s collect.Snapshot) (health.Level, string) {
	if !s.OK {
		return health.Down, "not reporting"
	}
	if s.Memory != nil {
		if l := health.PercentLevel(s.Memory.UsedPercent); l > health.OK {
			return l, fmt.Sprintf("memory %.0f%% full", s.Memory.UsedPercent)
		}
	}
	return health.OK, "reporting"
}

func ofDrive(d collect.Drive) (health.Level, string) {
	l, why := health.DriveLevel(d)
	switch {
	case l > health.OK:
		return l, why
	case l == health.OK:
		return l, "healthy"
	case d.Asleep:
		return l, "asleep"
	case d.Error != "":
		return l, d.Error
	}
	return l, "can't be read"
}

func ofUnit(u collect.Unit) (health.Level, string) {
	l, why := health.UnitLevel(u)
	switch {
	case l > health.OK:
		return l, why
	case !u.Up:
		return health.Unknown, "not running (" + u.State + ")"
	}
	return l, "running"
}
