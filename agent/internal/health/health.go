// Package health turns snapshots into problems and an overall level. The
// thresholds match the Argus app, so the tray icon, the status page and the
// phone agree on what counts as a problem.
package health

import (
	"fmt"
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
}

// Problems lists hosts that are not reporting, memory or disks at CritPercent
// or more, and drives in trouble. Stale numbers from a failed host are not judged.
func Problems(snaps []collect.Snapshot) []Problem {
	out := []Problem{}
	for _, s := range snaps {
		add := func(key string, l Level, format string, args ...any) {
			out = append(out, Problem{s.Name + ":" + key, s.Name, l, s.Name + " " + fmt.Sprintf(format, args...)})
		}
		if !s.OK {
			add("down", Down, "not reporting")
			continue
		}
		if s.Memory != nil && s.Memory.UsedPercent >= CritPercent {
			add("mem", Crit, "memory %.0f%%", s.Memory.UsedPercent)
		}
		for _, d := range s.Disks {
			if d.UsedPercent >= CritPercent {
				add("disk:"+d.Mount, Crit, "%s %.0f%% full", d.Mount, d.UsedPercent)
			}
		}
		for _, u := range s.Units {
			if l, why := UnitLevel(u); l > OK {
				add("unit:"+u.Name, l, "%s %s", u.Name, why)
			}
		}
		for _, d := range s.Drives {
			if l, why := DriveLevel(d); l > OK {
				add("drive:"+d.Device, l, "drive %s %s", driveName(d), why)
			}
		}
	}
	return out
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

func driveName(d collect.Drive) string {
	if d.Model == "" {
		return d.Device
	}
	return d.Model
}

// WearWarnPercent is the used-up write endurance from which a drive is a problem.
const WearWarnPercent = 90

// DriveLevel judges one drive and says what is wrong. Replaced sectors alone
// are not a problem; unreadable ones are.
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
	consider := func(p float64) {
		switch {
		case p >= CritPercent:
			worst = max(worst, Crit)
		case p >= WarnPercent:
			worst = max(worst, Warn)
		}
	}
	if s.Memory != nil {
		consider(s.Memory.UsedPercent)
	}
	for _, d := range s.Disks {
		consider(d.UsedPercent)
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
