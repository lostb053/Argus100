// Package missing calls the roll: it remembers what each machine had, and says when
// something is missing that was there, or stopped that ran. A list of what is
// there now can't show that.
package missing

import (
	"fmt"
	"log/slog"
	"regexp"
	"strconv"
	"sync"
	"time"

	"github.com/lostb053/Argus100/agent/internal/collect"
	"github.com/lostb053/Argus100/agent/internal/data"
	"github.com/lostb053/Argus100/agent/internal/health"
)

const (
	// atHome is how long a disk must have been there to be missed. A stick that
	// is plugged in for an afternoon is not.
	atHome = 24 * time.Hour
	// goneFor is how long it must be gone: it may only be mounted again.
	goneFor = 2 * time.Minute
	// Containers are read every minute, and drives every half an hour. Both have
	// to fail a few times in a row.
	unitsFor  = 5 * time.Minute
	drivesFor = 65 * time.Minute
	// saveEvery is how often to save that everything is still there.
	saveEvery = time.Hour
)

// seen is a disk or a drive. Times are in Unix seconds.
type seen struct {
	Name  string `json:"name"`
	First int64  `json:"first"`
	Last  int64  `json:"last"`
	Gone  int64  `json:"gone,omitempty"` // since when it is, or 0
	// Read means that a drive once told how it is, and Bad since when it doesn't.
	Read bool  `json:"read,omitempty"`
	Bad  int64 `json:"bad,omitempty"`
}

// reading is whether something can be read that could be before.
type reading struct {
	Worked bool  `json:"worked,omitempty"`
	Bad    int64 `json:"bad,omitempty"` // since when it doesn't, or 0
}

type machine struct {
	Disks  map[string]*seen `json:"disks,omitempty"`  // by mount
	Drives map[string]*seen `json:"drives,omitempty"` // by device
	// Ran are the containers that were seen running, and not dismissed since.
	Ran       map[string]bool `json:"ran,omitempty"`
	Units     reading         `json:"units"`
	DriveInfo reading         `json:"driveInfo"`
}

// Tracker is what is remembered of all machines.
type Tracker struct {
	db  *data.DB
	log *slog.Logger
	now func() time.Time

	mu       sync.Mutex
	machines map[string]*machine
	changed  bool
	saved    time.Time
}

// Open returns the book kept in db.
func Open(db *data.DB, log *slog.Logger) (*Tracker, error) {
	b := &Tracker{db: db, log: log, now: time.Now, machines: map[string]*machine{}}
	return b, data.Setting(db, data.SettingRoll, &b.machines)
}

// Look takes in what is there now, and adds to the snapshots what isn't.
func (b *Tracker) Look(snaps []collect.Snapshot) {
	b.mu.Lock()
	defer b.mu.Unlock()
	now := b.now()
	for i := range snaps {
		s := &snaps[i]
		if !s.OK {
			continue
		}
		m := b.machines[s.Name]
		if m == nil {
			m = &machine{}
			b.machines[s.Name] = m
		}
		if m.Disks == nil {
			m.Disks = map[string]*seen{}
		}
		if m.Drives == nil {
			m.Drives = map[string]*seen{}
		}
		if m.Ran == nil {
			m.Ran = map[string]bool{}
		}
		var notes []collect.Note
		if !s.Missed && len(s.Disks) > 0 {
			notes = append(notes, b.disks(m, s.Disks, now)...)
		}
		notes = append(notes, b.drives(m, s, now)...)
		notes = append(notes, b.units(m, s, now)...)
		s.Notes = notes
	}
	if !b.changed && now.Sub(b.saved) < saveEvery {
		return
	}
	if err := data.SetSetting(b.db, data.SettingRoll, b.machines); err != nil {
		b.log.Error("remembering what is there", "err", err)
		return
	}
	b.changed, b.saved = false, now
}

func (b *Tracker) see(list map[string]*seen, key, name string, now time.Time) *seen {
	e := list[key]
	if e == nil {
		e = &seen{First: now.Unix()}
		list[key] = e
		b.changed = true
	}
	if e.Gone != 0 {
		e.Gone, b.changed = 0, true
	}
	e.Name, e.Last = name, now.Unix()
	return e
}

// missing calls report for everything in list that is gone for long enough.
func (b *Tracker) missing(list map[string]*seen, here map[string]bool, now time.Time, report func(key string, e *seen)) {
	for key, e := range list {
		if here[key] {
			continue
		}
		if e.Gone == 0 {
			e.Gone, b.changed = now.Unix(), true
		}
		switch gone := now.Sub(time.Unix(e.Gone, 0)); {
		case gone < goneFor:
		case e.Last-e.First < int64(atHome.Seconds()):
			delete(list, key)
			b.changed = true
		default:
			report(key, e)
		}
	}
}

func (b *Tracker) disks(m *machine, disks []collect.Disk, now time.Time) []collect.Note {
	var out []collect.Note
	here := map[string]bool{}
	for _, d := range disks {
		here[d.Mount] = true
		b.see(m.Disks, d.Mount, d.Mount, now)
	}
	b.missing(m.Disks, here, now, func(key string, e *seen) {
		out = append(out, collect.Note{Key: "disk:" + key, Kind: collect.NoteDisk, Name: e.Name, Text: "is gone", Serious: true})
	})
	return sorted(out)
}

func (b *Tracker) drives(m *machine, s *collect.Snapshot, now time.Time) []collect.Note {
	var out []collect.Note
	if s.DrivesError != "" {
		if b.failing(&m.DriveInfo, now, drivesFor) {
			out = append(out, collect.Note{Key: "unread:drives", Text: "can't tell how its drives are any more: " + s.DrivesError})
		}
		return out
	}
	if s.DrivesAt == nil {
		return nil // not read yet
	}
	here := map[string]bool{}
	for _, d := range s.Drives {
		here[d.Device] = true
		e := b.see(m.Drives, d.Device, health.DriveName(d), now)
		switch {
		case d.Passed != nil:
			b.worked(&m.DriveInfo)
			if !e.Read || e.Bad != 0 {
				e.Read, e.Bad, b.changed = true, 0, true
			}
		case d.Asleep || !e.Read:
		case e.Bad == 0:
			e.Bad, b.changed = now.Unix(), true
		case now.Sub(time.Unix(e.Bad, 0)) >= drivesFor:
			out = append(out, collect.Note{Key: "drive:" + d.Device, Kind: collect.NoteDrive, Name: e.Name, Text: "can't be read any more"})
		}
	}
	b.missing(m.Drives, here, now, func(key string, e *seen) {
		out = append(out, collect.Note{Key: "drive:" + key, Kind: collect.NoteDrive, Name: e.Name, Text: "is gone", Serious: true})
	})
	return sorted(out)
}

func (b *Tracker) worked(r *reading) {
	if !r.Worked || r.Bad != 0 {
		*r, b.changed = reading{Worked: true}, true
	}
}

// failing notes that something can't be read, and reports whether that has lasted.
func (b *Tracker) failing(r *reading, now time.Time, lasts time.Duration) bool {
	if !r.Worked {
		return false
	}
	if r.Bad == 0 {
		r.Bad, b.changed = now.Unix(), true
	}
	return now.Sub(time.Unix(r.Bad, 0)) >= lasts
}

func (b *Tracker) units(m *machine, s *collect.Snapshot, now time.Time) []collect.Note {
	var out []collect.Note
	if s.UnitsError != "" {
		if b.failing(&m.Units, now, unitsFor) {
			out = append(out, collect.Note{Key: "unread:units", Text: "can't list its containers any more: " + s.UnitsError})
		}
		return out // the list is from before
	}
	here := map[string]bool{}
	for _, u := range s.Units {
		if u.Kind != collect.UnitDocker {
			continue
		}
		here[u.Name] = true
		b.worked(&m.Units)
		code, ended := exitCode(u)
		switch {
		case u.Up && !m.Ran[u.Name]:
			m.Ran[u.Name], b.changed = true, true
		case u.Watched || !m.Ran[u.Name] || !ended || !crashed(code, u.OutOfMemory):
		case u.OutOfMemory:
			out = append(out, collect.Note{Key: "unit:" + u.Name, Kind: collect.NoteUnit, Name: u.Name, Text: "was ended because it ran out of memory"})
		default:
			out = append(out, collect.Note{Key: "unit:" + u.Name, Kind: collect.NoteUnit, Name: u.Name, Text: fmt.Sprintf("stopped with error %d", code)})
		}
	}
	if len(here) == 0 {
		return out // nothing was listed yet, or containers are switched off
	}
	for name := range m.Ran {
		if !here[name] {
			delete(m.Ran, name)
			b.changed = true
		}
	}
	return out
}

var exited = regexp.MustCompile(`^Exited \((\d+)\)`)

func exitCode(u collect.Unit) (code int, ended bool) {
	m := exited.FindStringSubmatch(u.Detail)
	if m == nil || u.Up {
		return 0, false
	}
	code, err := strconv.Atoi(m[1])
	return code, err == nil
}

// crashed tells a crash from being stopped: that ends a container with 0, or with
// 128 and the number of the signal that it was sent.
func crashed(code int, outOfMemory bool) bool {
	switch code {
	case 0, 130, 143:
		return false
	case 137:
		return outOfMemory
	}
	return true
}

// Stopped notes that somebody stopped a container on purpose.
func (b *Tracker) Stopped(host, name string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if m := b.machines[host]; m != nil && m.Ran[name] {
		delete(m.Ran, name)
		b.changed = true
	}
}

// Dismiss forgets what the problem with this key is about, until it is back. It
// reports whether there was such a thing.
func (b *Tracker) Dismiss(key string) (bool, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	found := false
	for host, m := range b.machines {
		if len(key) <= len(host) || key[:len(host)+1] != host+":" {
			continue
		}
		what := key[len(host)+1:]
		for _, kind := range []struct {
			prefix string
			list   map[string]*seen
		}{{"disk:", m.Disks}, {"drive:", m.Drives}} {
			if e := kind.list[trim(what, kind.prefix)]; e != nil && (e.Gone != 0 || e.Bad != 0) {
				delete(kind.list, trim(what, kind.prefix))
				found = true
			}
		}
		if name := trim(what, "unit:"); m.Ran[name] {
			delete(m.Ran, name)
			found = true
		}
		if what == "unread:units" && m.Units.Worked {
			m.Units, found = reading{}, true
		}
		if what == "unread:drives" && m.DriveInfo.Worked {
			m.DriveInfo, found = reading{}, true
		}
	}
	if !found {
		return false, nil
	}
	return true, data.SetSetting(b.db, data.SettingRoll, b.machines)
}
