// Package watched lists everything the agent watches, one item for each: what the
// apps draw as the hundred eyes of Argus. It also remembers how each of them
// was, so they can be looked at as they were.
package watched

import (
	"fmt"
	"slices"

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

	// See package guard for these.
	KindLogin  = "login"  // an address that must ask for a login
	KindBackup = "backup" // a folder that must keep getting new files
)

// Item is one thing that is watched.
type Item struct {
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

// Look lists every service, then the checks, then every machine with its disks
// and drives, then the containers and watched system services. Those that nobody
// watches, such as a failed systemd unit that never mattered, are left out.
func Look(snaps []collect.Snapshot, list *services.List, checks []Item) []Item {
	out := []Item{}
	if list != nil {
		for _, s := range list.Services {
			out = append(out, ofService(s, list.Hosts))
		}
	}
	out = append(out, checks...)
	for _, s := range snaps {
		see := func(kind, key, name string, l health.Level, note string) {
			if !s.OK && kind != KindMachine {
				l, note = health.Unknown, noNews
			}
			out = append(out, Item{Key: s.Name + ":" + key, Kind: kind, Name: name, Host: s.Name, Level: l, Note: note})
		}
		l, note := ofMachine(s)
		see(KindMachine, KindMachine, s.Name, l, note)
		for _, d := range s.Disks {
			l, note := health.DiskLevel(d)
			if l == health.Crit && slices.Contains(s.Risen, d.Mount) {
				l = health.Warn
			}
			see(KindDisk, "disk:"+d.Mount, d.Mount, l, note)
		}
		for _, d := range s.Drives {
			l, note := ofDrive(d)
			if n := noteOn(s, "drive:"+d.Device); n != nil {
				l, note = health.NoteLevel(*n), n.Text
			}
			see(KindDrive, "drive:"+d.Device, health.DriveName(d), l, note)
		}
	}
	for _, s := range snaps {
		out = append(out, missing(s)...)
		for _, u := range s.Units {
			if !isEye(u) {
				continue
			}
			e := Item{Key: unitKey(s.Name, u), Kind: KindUnit, Name: u.Name, Host: s.Name}
			if u.Kind == collect.UnitDocker {
				e.Kind = KindContainer
			}
			e.Level, e.Note = ofUnit(u)
			if n := noteOn(s, "unit:"+u.Name); n != nil {
				e.Level, e.Note = health.NoteLevel(*n), n.Text
			}
			if !s.OK {
				e.Level, e.Note = health.Unknown, noNews
			}
			out = append(out, e)
		}
	}
	return out
}

func noteOn(s collect.Snapshot, key string) *collect.Note {
	if i := slices.IndexFunc(s.Notes, func(n collect.Note) bool { return n.Key == key }); i >= 0 {
		return &s.Notes[i]
	}
	return nil
}

// missing returns items for the disks and drives that were there before.
func missing(s collect.Snapshot) []Item {
	var out []Item
	for _, n := range s.Notes {
		here := n.Kind == collect.NoteDrive && slices.ContainsFunc(s.Drives, func(d collect.Drive) bool { return "drive:"+d.Device == n.Key })
		if n.Kind != collect.NoteDisk && n.Kind != collect.NoteDrive || here {
			continue
		}
		e := Item{Key: s.Name + ":" + n.Key, Kind: KindDisk, Name: n.Name, Host: s.Name, Level: health.NoteLevel(n), Note: n.Text}
		if n.Kind == collect.NoteDrive {
			e.Kind = KindDrive
		}
		if !s.OK {
			e.Level, e.Note = health.Unknown, noNews
		}
		out = append(out, e)
	}
	return out
}

// isEye leaves out services nobody asked to watch.
func isEye(u collect.Unit) bool { return u.Kind == collect.UnitDocker || u.Watched }

// noNews is the note of everything on a machine that is not reporting.
const noNews = "no news"

func serviceKey(id string) string { return "service:" + id }

func unitKey(host string, u collect.Unit) string { return host + ":unit:" + u.Name }

func ofService(s services.Public, hosts []services.Host) Item {
	e := Item{Key: serviceKey(s.ID), Kind: KindService, Name: s.Name, Host: hostName(hosts, s.Host)}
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
		if l := health.MemoryLevel(s); l > health.OK {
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
