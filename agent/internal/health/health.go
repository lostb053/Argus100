// Package health turns snapshots into problems and an overall level. The
// thresholds match the Argus app, so the tray icon, the status page and the
// phone agree on what counts as a problem.
package health

import (
	"fmt"
	"math"
	"slices"

	"github.com/lostb053/Argus100/agent/internal/collect"
)

// Thresholds in percent.
const (
	WarnPercent = 80.0
	CritPercent = 90.0
)

// Level is the overall state, worst first when compared.
type Level int

// Levels, from best to worst.
const (
	Unknown Level = iota // nothing collected yet
	OK
	Warn
	Crit
	Down // a host is not reporting
)

var levelNames = [...]string{"unknown", "ok", "warn", "crit", "down"}

func (l Level) String() string { return levelNames[l] }

// MarshalText makes a level its name in JSON.
func (l Level) MarshalText() ([]byte, error) { return []byte(l.String()), nil }

// UnmarshalText reads a level's name.
func (l *Level) UnmarshalText(b []byte) error {
	i := slices.Index(levelNames[:], string(b))
	if i < 0 {
		return fmt.Errorf("unknown level %q", b)
	}
	*l = Level(i)
	return nil
}

// Problem is one thing worth attention.
type Problem struct {
	// Key stays the same while the problem lasts, e.g. "server:disk:/".
	Key   string `json:"key"`
	Host  string `json:"host"`
	Level Level  `json:"level"`
	Text  string `json:"text"`
	// Fix is what the agent can do about it, if anything; see package fix.
	Fix string `json:"fix,omitempty"`
	// Dismiss means that it can be dismissed: it is about what was there before,
	// and may be meant to be that way now.
	Dismiss bool `json:"dismiss,omitempty"`
	// Covers are the keys of the problems that this one is the reason for.
	Covers []string `json:"covers,omitempty"`
}

// Problems lists hosts that are not reporting, memory or disks at CritPercent
// or more, and drives in trouble. Stale numbers from a failed host are not judged.
func Problems(snaps []collect.Snapshot) []Problem {
	out := []Problem{}
	for _, s := range snaps {
		add := func(key string, l Level, format string, args ...any) {
			out = append(out, Problem{Key: s.Name + ":" + key, Host: s.Name, Level: l, Text: s.Name + " " + fmt.Sprintf(format, args...)})
		}
		if !s.OK {
			add("down", Down, "not reporting")
			continue
		}
		if MemoryLevel(s) == Crit {
			add("mem", Crit, "memory %.0f%%", s.Memory.UsedPercent)
		}
		for _, d := range s.Disks {
			switch l, why := DiskLevel(d); {
			case l == Crit && slices.Contains(s.Risen, d.Mount):
			case l == Crit:
				add("disk:"+d.Mount, l, "%s %s", d.Mount, why)
			case fillsSoon(d):
				// Its own key, so that being full is news again.
				add("disk:"+d.Mount+":soon", l, "%s %s", d.Mount, why)
			}
		}
		for _, n := range s.Notes {
			about := n.Text
			if n.Name != "" {
				about = n.Name + " " + n.Text
			}
			add(n.Key, NoteLevel(n), "%s", about)
			out[len(out)-1].Dismiss = true
		}
		for _, u := range s.Units {
			if l, why := UnitLevel(u); l > OK {
				add("unit:"+u.Name, l, "%s %s", u.Name, why)
			}
		}
		for _, d := range s.Drives {
			if l, why := DriveLevel(d); l > OK {
				add("drive:"+d.Device, l, "drive %s %s", DriveName(d), why)
			}
		}
	}
	return out
}

// WorthALook names what is getting full but is no problem yet: it is the reason
// why the level of a machine without problems isn't OK.
func WorthALook(snaps []collect.Snapshot) []string {
	out := []string{}
	for _, s := range snaps {
		if !s.OK {
			continue
		}
		if MemoryLevel(s) == Warn {
			out = append(out, fmt.Sprintf("%s memory: %.0f%% full", s.Name, s.Memory.UsedPercent))
		}
		for _, d := range s.Disks {
			l, why := DiskLevel(d)
			if l == Warn && !fillsSoon(d) || l == Crit && slices.Contains(s.Risen, d.Mount) {
				out = append(out, fmt.Sprintf("%s disk %s: %s", s.Name, d.Mount, why))
			}
		}
	}
	return out
}

// Shares of the time from which something counts as well, and as only partly so.
const (
	ShareWell   = 0.995
	SharePartly = 0.9
)

// ShareLevel judges the share of the time that something was up, from 0 to 1.
func ShareLevel(up *float64) Level {
	switch {
	case up == nil:
		return Unknown
	case *up >= ShareWell:
		return OK
	case *up >= SharePartly:
		return Warn
	}
	return Crit
}

// SoonDays is how close a disk must be to full, at the rate it grows, to be a
// problem already.
const SoonDays = 7

func fillsSoon(d collect.Disk) bool { return d.FullInDays != nil && *d.FullInDays <= SoonDays }

// DiskLevel judges how full a disk is and will soon be, and says so.
func DiskLevel(d collect.Disk) (Level, string) {
	full := fmt.Sprintf("%.0f%% full", d.UsedPercent)
	l := PercentLevel(d.UsedPercent)
	if !fillsSoon(d) {
		return l, full
	}
	when := in(*d.FullInDays)
	if l == Crit {
		return l, full + ", and completely " + when
	}
	return Warn, "will be full " + when
}

// in says about when something happens.
func in(days float64) string {
	n, unit := math.Round(days), "day"
	if days < 1.5 {
		n, unit = math.Round(days*24), "hour"
	}
	switch {
	case n < 1:
		return "within the hour"
	case n == 1:
		return "in about 1 " + unit
	}
	return fmt.Sprintf("in about %.0f %ss", n, unit)
}

// MemoryLevel judges how much memory is used. It takes two looks for that to be
// a problem: it may only be so for a moment.
func MemoryLevel(s collect.Snapshot) Level {
	if s.Memory == nil {
		return Unknown
	}
	l := PercentLevel(s.Memory.UsedPercent)
	if l == Crit && slices.Contains(s.Risen, collect.RisenMemory) {
		return Warn
	}
	return l
}

// PercentLevel judges how much of something is used.
func PercentLevel(p float64) Level {
	switch {
	case p >= CritPercent:
		return Crit
	case p >= WarnPercent:
		return Warn
	}
	return OK
}

// UnitLevel judges a container or service and says what is wrong. Only watched
// ones have to be up. A failed systemd unit nobody watches is listed, but is
// not a problem: many machines have one that never mattered.
func UnitLevel(u collect.Unit) (Level, string) {
	switch {
	case u.Watched && !u.Up:
		return Crit, "is not running (" + u.State + ")"
	case u.Trouble && u.Kind == collect.UnitDocker && u.State == "running":
		return Warn, "is unhealthy"
	case u.Trouble && u.Kind == collect.UnitDocker:
		return Warn, "is " + u.State
	}
	return OK, ""
}

// NoteLevel judges what is missing or stopped.
func NoteLevel(n collect.Note) Level {
	if n.Serious {
		return Crit
	}
	return Warn
}

// DriveName is what people call it.
func DriveName(d collect.Drive) string {
	if d.Model == "" {
		return d.Device
	}
	return d.Model
}

// WearWarnPercent is the used-up write endurance from which a drive is a problem.
const WearWarnPercent = 90

// DriveLevel judges one drive and says what is wrong. Sectors replaced long ago
// are not a problem; unreadable ones are, and so are more and more replaced ones.
func DriveLevel(d collect.Drive) (Level, string) {
	switch {
	case d.Passed == nil:
		return Unknown, ""
	case !*d.Passed:
		return Crit, "is failing (SMART)"
	case d.Pending > 0:
		return Warn, fmt.Sprintf("has %d unreadable sectors", d.Pending)
	case d.Uncorrectable > 0:
		return Warn, fmt.Sprintf("had %d uncorrectable errors", d.Uncorrectable)
	case d.NewlyBad > 0:
		return Warn, fmt.Sprintf("is going bad: %d more bad sectors within a month, %d in all", d.NewlyBad, d.Reallocated)
	case d.WearPercent != nil && *d.WearPercent >= WearWarnPercent:
		return Warn, fmt.Sprintf("has used %d%% of its write endurance", *d.WearPercent)
	}
	return OK, ""
}

// Overall returns the worst level across all hosts.
func Overall(snaps []collect.Snapshot) Level {
	if len(snaps) == 0 {
		return Unknown
	}
	worst := OK
	for _, s := range snaps {
		if l := HostLevel(s); l > worst {
			worst = l
		}
	}
	return worst
}

// HostLevel judges one host.
func HostLevel(s collect.Snapshot) Level {
	if !s.OK {
		return Down
	}
	worst := OK
	if s.Memory != nil {
		worst = MemoryLevel(s)
	}
	for _, d := range s.Disks {
		l, _ := DiskLevel(d)
		if l == Crit && slices.Contains(s.Risen, d.Mount) {
			l = Warn
		}
		worst = max(worst, l)
	}
	for _, n := range s.Notes {
		worst = max(worst, NoteLevel(n))
	}
	for _, u := range s.Units {
		l, _ := UnitLevel(u)
		worst = max(worst, l)
	}
	for _, d := range s.Drives {
		l, _ := DriveLevel(d)
		worst = max(worst, l)
	}
	return worst
}

// FullestDisk returns the disk with the highest use, or nil.
func FullestDisk(s collect.Snapshot) *collect.Disk {
	var top *collect.Disk
	for i := range s.Disks {
		if top == nil || s.Disks[i].UsedPercent > top.UsedPercent {
			top = &s.Disks[i]
		}
	}
	return top
}
