package reliability

import (
	"math"
	"slices"
	"time"

	"github.com/lostb053/Argus100/agent/internal/health"
)

// maxOutages is how many recent outages a report lists.
const maxOutages = 10

// windows are the periods reported on, shortest first.
var windows = []struct {
	name   string
	length time.Duration
}{
	{"24h", 24 * time.Hour},
	{"7d", 7 * 24 * time.Hour},
	{"30d", 30 * 24 * time.Hour},
}

// Report is the body of GET /v1/reliability.
type Report struct {
	GeneratedAt time.Time    `json:"generatedAt"`
	Hosts       []HostReport `json:"hosts"`
}

// HostReport is how one route to one host has behaved.
type HostReport struct {
	Name   string `json:"name"`
	Source string `json:"source"`
	// Since is the oldest poll counted, at most 30 days back.
	Since time.Time `json:"since"`
	// Windows has one entry each for 24h, 7d and 30d.
	Windows []Window `json:"windows"`
	// Outages are the latest ones, newest first.
	Outages []Outage `json:"outages"`
}

// Window sums up the polls of one period.
type Window struct {
	Name     string `json:"name"`
	Polls    int    `json:"polls"`
	Failures int    `json:"failures"`
	// SuccessPercent is rounded down, so 100 means not one poll failed.
	SuccessPercent float64 `json:"successPercent"`
	// Level says how good that is.
	Level health.Level `json:"level"`
	// FailuresByKind counts failures by cause; see collect.FailureKind.
	FailuresByKind map[string]int `json:"failuresByKind"`
	// OnlyThisRoute counts failures during which another route to the same host
	// worked: the host was fine and this route was the problem.
	OnlyThisRoute int `json:"onlyThisRoute"`
	// Outages counts runs of failed polls in a row that began in this period.
	Outages     int   `json:"outages"`
	DowntimeSec int64 `json:"downtimeSec"`
	// RecoveredDrops counts connections that broke between two good polls and
	// were set up again at once, so no data was lost.
	RecoveredDrops int   `json:"recoveredDrops"`
	MedianMs       int64 `json:"medianMs"` // successful polls only
	P95Ms          int64 `json:"p95Ms"`
}

// Outage is a run of failed polls in a row.
type Outage struct {
	Start time.Time `json:"start"`
	// End is the first good poll after it. It is missing while the outage lasts,
	// or when the agent stopped before seeing a good poll.
	End         *time.Time `json:"end,omitempty"`
	Ongoing     bool       `json:"ongoing"`
	Polls       int        `json:"polls"`
	DurationSec int64      `json:"durationSec"` // time observed as down
	Kind        string     `json:"kind"`        // of the first failure
	Error       string     `json:"error"`
}

// tally works through one route's polls in time order.
type tally struct {
	host, source string
	now          time.Time
	maxGap       time.Duration
	first        time.Time
	prev         *Poll
	windows      []Window
	took         [][]int64
	outages      []Outage
	open         bool // the last outage has not ended
}

func newTally(host, source string, now time.Time, maxGap time.Duration) *tally {
	t := &tally{host: host, source: source, now: now, maxGap: maxGap,
		windows: make([]Window, len(windows)), took: make([][]int64, len(windows))}
	for i, w := range windows {
		t.windows[i] = Window{Name: w.name, FailuresByKind: map[string]int{}}
	}
	return t
}

// inWindows calls f for every window that includes at.
func (t *tally) inWindows(at time.Time, f func(i int, w *Window)) {
	for i := range t.windows {
		if t.now.Sub(at) <= windows[i].length {
			f(i, &t.windows[i])
		}
	}
}

func (t *tally) add(p Poll) {
	// After a long gap the agent or its machine was off or asleep. Nothing is
	// known about that time, and a connection lost during it says nothing about SSH.
	gap := t.prev == nil || p.At.Sub(t.prev.At) > t.maxGap
	if t.prev == nil {
		t.first = p.At
	}
	if gap {
		t.open = false
	} else if t.open {
		t.extendOutage(p)
	}

	ok := p.Kind == ""
	t.inWindows(p.At, func(i int, w *Window) {
		w.Polls++
		if ok {
			t.took[i] = append(t.took[i], p.Took.Milliseconds())
		} else {
			w.Failures++
			w.FailuresByKind[p.Kind]++
			if p.otherOK {
				w.OnlyThisRoute++
			}
		}
		if ok && p.Reconnected && !gap && t.prev.Kind == "" {
			w.RecoveredDrops++
		}
	})
	if !ok {
		if !t.open {
			t.open = true
			t.outages = append(t.outages, Outage{Start: p.At, Kind: p.Kind, Error: p.Error})
			t.inWindows(p.At, func(_ int, w *Window) { w.Outages++ })
		}
		t.outages[len(t.outages)-1].Polls++
	}
	t.prev = &p
}

// extendOutage counts the time since the previous, failed poll as down, and
// ends the outage if p succeeded.
func (t *tally) extendOutage(p Poll) {
	o := &t.outages[len(t.outages)-1]
	down := int64(p.At.Sub(t.prev.At).Round(time.Second) / time.Second)
	o.DurationSec += down
	t.inWindows(p.At, func(_ int, w *Window) { w.DowntimeSec += down })
	if p.Kind == "" {
		end := p.At
		o.End = &end
		t.open = false
	}
}

func (t *tally) report() HostReport {
	for i := range t.windows {
		w := &t.windows[i]
		if w.Polls > 0 {
			w.SuccessPercent = math.Floor(float64(w.Polls-w.Failures)*10000/float64(w.Polls)) / 100
			share := w.SuccessPercent / 100
			w.Level = health.ShareLevel(&share)
		}
		slices.Sort(t.took[i])
		w.MedianMs, w.P95Ms = quantile(t.took[i], 0.5), quantile(t.took[i], 0.95)
	}
	if t.open && t.now.Sub(t.prev.At) <= t.maxGap {
		t.outages[len(t.outages)-1].Ongoing = true
	}
	latest := slices.Clone(t.outages[max(0, len(t.outages)-maxOutages):])
	slices.Reverse(latest)
	if latest == nil {
		latest = []Outage{}
	}
	return HostReport{Name: t.host, Source: t.source, Since: t.first, Windows: t.windows, Outages: latest}
}

// quantile returns the nearest-rank quantile q of sorted, or 0 if it is empty.
func quantile(sorted []int64, q float64) int64 {
	if len(sorted) == 0 {
		return 0
	}
	return sorted[max(0, int(math.Ceil(q*float64(len(sorted))))-1)]
}
