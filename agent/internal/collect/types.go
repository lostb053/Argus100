// Package collect gathers host metrics, either from the machine the agent runs on
// or from a remote Linux host over SSH. Both routes fill the same Snapshot.
package collect

import (
	"context"
	"time"
)

// Source names where a snapshot's data came from.
const (
	SourceLocal = "local"
	SourceSSH   = "ssh"
)

// Collector produces one snapshot of a host.
type Collector interface {
	// Source returns SourceLocal, SourceSSH or SourceAgent.
	Source() string
	// Collect gathers fresh data. It must honour ctx cancellation.
	Collect(ctx context.Context) (*Snapshot, error)
	// Close releases connections the collector holds.
	Close() error
}

// Snapshot is the state of one host at one moment.
type Snapshot struct {
	Name        string    `json:"name"`
	Source      string    `json:"source"`
	OK          bool      `json:"ok"`
	Error       string    `json:"error,omitempty"`
	CollectedAt time.Time `json:"collectedAt"`
	// LastOKAt is when data was last collected successfully. When OK is false the
	// data below is from that time (stale) rather than missing.
	LastOKAt   *time.Time `json:"lastOkAt,omitempty"`
	DurationMs int64      `json:"durationMs"`
	// Routes says how each route did, for a host read over two.
	Routes []Route `json:"routes,omitempty"`

	Host   *HostInfo `json:"host,omitempty"`
	CPU    *CPU      `json:"cpu,omitempty"`
	Memory *Memory   `json:"memory,omitempty"`
	Disks  []Disk    `json:"disks,omitempty"`

	// Drives is the SMART health of the physical drives, read less often than
	// the rest. DrivesError says why it is missing or old.
	Drives      []Drive    `json:"drives,omitempty"`
	DrivesAt    *time.Time `json:"drivesAt,omitempty"`
	DrivesError string     `json:"drivesError,omitempty"`

	// Units is every container, the watched services and failed systemd units,
	// read once a minute. UnitsError says why some are missing or old.
	Units      []Unit `json:"units,omitempty"`
	UnitsError string `json:"unitsError,omitempty"`

	// Notes are about what was there before; see package roll.
	Notes []Note `json:"notes,omitempty"`

	// Missed means that the last look failed and the one before did not. All of
	// this is then from before.
	Missed bool `json:"missed,omitempty"`
	// Risen are the mounts of the disks that became too full with the last look,
	// and RisenMemory. It takes a second look for that to be a problem.
	Risen []string `json:"-"`
}

// Kinds of notes.
const (
	NoteDisk  = "disk"
	NoteDrive = "drive"
	NoteUnit  = "unit"
)

// Note says that something is missing or stopped.
type Note struct {
	// Key is that of the problem, without the machine.
	Key string `json:"key"`
	// Kind and Name say what it is about, and are empty for the machine itself.
	Kind string `json:"kind,omitempty"`
	Name string `json:"name,omitempty"`
	Text string `json:"text"`
	// Serious means that it is as bad as a full disk.
	Serious bool `json:"serious,omitempty"`
}

// RisenMemory stands for the memory in Snapshot.Risen. No mount is called that.
const RisenMemory = "memory"

// Route is the outcome of the latest poll over one route.
type Route struct {
	Source     string `json:"source"`
	OK         bool   `json:"ok"`
	Error      string `json:"error,omitempty"`
	DurationMs int64  `json:"durationMs"`
}

// HostInfo is static-ish information about the machine.
type HostInfo struct {
	Hostname  string `json:"hostname"`
	OS        string `json:"os"`       // "linux" or "windows"
	Platform  string `json:"platform"` // e.g. "Debian GNU/Linux 13 (trixie)"
	Kernel    string `json:"kernel"`
	UptimeSec uint64 `json:"uptimeSec"`
	// Load is the 1, 5 and 15 minute load average. Linux only.
	Load *[3]float64 `json:"load,omitempty"`
}

// CPU usage in percent, measured over a short sample window.
type CPU struct {
	Cores   int       `json:"cores"`
	Percent float64   `json:"percent"`
	PerCore []float64 `json:"perCore"`
}

// Memory sizes are in bytes. Used is Total minus Available on every OS, so the
// local and SSH routes report the same number for the same machine.
type Memory struct {
	Total       uint64  `json:"total"`
	Used        uint64  `json:"used"`
	Available   uint64  `json:"available"`
	UsedPercent float64 `json:"usedPercent"`
	SwapTotal   uint64  `json:"swapTotal"`
	SwapUsed    uint64  `json:"swapUsed"`
}

// Disk is one mounted filesystem. Sizes are in bytes.
type Disk struct {
	Mount       string  `json:"mount"`
	Device      string  `json:"device"`
	FS          string  `json:"fs"`
	Total       uint64  `json:"total"`
	Used        uint64  `json:"used"`
	Free        uint64  `json:"free"`
	UsedPercent float64 `json:"usedPercent"`
	// FullInDays is when it will be full if it goes on as it has; see package
	// trend. Missing when that is not in sight.
	FullInDays *float64 `json:"fullInDays,omitempty"`
}

func percent(part, whole uint64) float64 {
	if whole == 0 {
		return 0
	}
	return round1(float64(part) * 100 / float64(whole))
}

func round1(f float64) float64 {
	return float64(int64(f*10+0.5)) / 10
}
