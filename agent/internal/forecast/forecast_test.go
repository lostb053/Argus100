package forecast

import (
	"context"
	"log/slog"
	"math"
	"testing"
	"time"

	"github.com/lostb053/Argus100/agent/internal/collect"
	"github.com/lostb053/Argus100/agent/internal/data"
	"github.com/lostb053/Argus100/agent/internal/health"
)

const (
	gb   = 1 << 30
	disk = 1000 * gb
)

var t0 = time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)

type world struct {
	t   *testing.T
	k   *Keeper
	now time.Time
}

func newWorld(t *testing.T) *world {
	t.Helper()
	db, err := data.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	w := &world{t: t, k: New(db, slog.Default()), now: t0}
	w.k.now = func() time.Time { return w.now }
	return w
}

// see notes one snapshot and returns it with what is coming.
func (w *world) see(used float64, size uint64, drives ...collect.Drive) collect.Snapshot {
	w.t.Helper()
	u := uint64(used * gb)
	snaps := []collect.Snapshot{{Name: "server", OK: true, Drives: drives,
		Disks: []collect.Disk{{Mount: "/", Used: u, Free: size - u, Total: size, UsedPercent: float64(u) * 100 / float64(size)}}}}
	if err := w.k.note(context.Background(), snaps); err != nil {
		w.t.Fatal(err)
	}
	w.k.Look(snaps)
	return snaps[0]
}

// days goes on for so many days, asking used for each hour, and returns in how
// many days the disk is full, or -1.
func (w *world) days(n int, used func(hour int) float64) float64 {
	w.t.Helper()
	left := -1.0
	for h := range n * 24 {
		w.now = w.now.Add(time.Hour)
		left = -1
		if d := w.see(used(h), disk).Disks[0].FullInDays; d != nil {
			left = *d
		}
	}
	return left
}

func TestSteadyGrowthIsForeseen(t *testing.T) {
	w := newWorld(t)
	grow := func(h int) float64 { return 700 + 10*float64(h)/24 } // 10 GB a day
	if d := w.days(3, grow); d != -1 {
		t.Errorf("after 3 days it says %.1f days, but knows too little", d)
	}
	got := w.days(7, func(h int) float64 { return grow(h + 72) }) // 100 GB in all
	if math.Abs(got-20) > 0.5 {
		t.Errorf("full in %.1f days, want 20", got)
	}
	if p := health.Problems([]collect.Snapshot{w.see(800, disk)}); len(p) != 0 {
		t.Errorf("20 days ahead is no problem yet: %+v", p)
	}
	w.days(14, func(h int) float64 { return grow(h + 240) }) // 6 days are left
	p := health.Problems([]collect.Snapshot{w.see(840, disk)})
	if len(p) != 1 || p[0].Key != "server:disk:/:soon" || p[0].Level != health.Warn || p[0].Text != "server / will be full in about 6 days" {
		t.Errorf("problems %+v", p)
	}
}

func TestNoFalseAlarms(t *testing.T) {
	// Pseudo-random, but the same every time.
	noise := func(h int) float64 { return math.Abs(math.Sin(float64(h*h)))*180 + 1 }
	for name, used := range map[string]func(int) float64{
		"full but still":       func(int) float64 { return 880 },
		"files come and go":    func(h int) float64 { return 600 + noise(h) },
		"moved in once":        func(h int) float64 { return 300 + 500*float64(min(h/200, 1)) },
		"shrinks":              func(h int) float64 { return 900 - float64(h)/4 },
		"grew, but not lately": func(h int) float64 { return 700 + float64(min(h, 200)) },
	} {
		t.Run(name, func(t *testing.T) {
			if d := newWorld(t).days(16, used); d != -1 {
				t.Errorf("says it is full in %.1f days", d)
			}
		})
	}
}

func TestGrowthUnderComingsAndGoings(t *testing.T) {
	w := newWorld(t)
	// Every night 100 GB are unpacked and deleted, and 20 GB of it stay.
	got := w.days(12, func(h int) float64 {
		u := 600 + 20*float64(h/24)
		if h%24 < 5 {
			u += 100
		}
		return u
	})
	if got < 6 || got > 10 { // 820 to 840 GB are in use
		t.Errorf("full in %.1f days, want about 8", got)
	}
}

func TestSurge(t *testing.T) {
	w := newWorld(t)
	got := w.days(1, func(h int) float64 { return 500 + 20*float64(max(0, h-10)) }) // since 13 hours
	if want := (1000 - 760) / 20.0 / 24; math.Abs(got-want) > 0.05 {
		t.Errorf("full in %.2f days, want %.2f", got, want)
	}
}

// Files that were moved to a disk for a night are no trend once that is done.
func TestSurgeThatIsOver(t *testing.T) {
	w := newWorld(t)
	const done = 11*60 + 40
	var warned []int
	for m := range 20 * 60 {
		w.now = t0.Add(time.Duration(m) * time.Minute)
		if w.see(500+25*float64(min(m, done))/60, disk).Disks[0].FullInDays != nil {
			warned = append(warned, m)
		}
	}
	if len(warned) == 0 || warned[0] > 7*60 || warned[len(warned)-1] < 11*60 {
		t.Fatalf("it didn't warn while the files were moved: %v", warned)
	}
	if last := warned[len(warned)-1]; last > done+2*15 {
		t.Errorf("it still warned %d minutes after the last file", last-done)
	}
}

func TestAnotherDisk(t *testing.T) {
	w := newWorld(t)
	w.days(10, func(h int) float64 { return 700 + float64(h) })
	w.now = w.now.Add(time.Hour)
	if d := w.see(700, 2*disk).Disks[0].FullInDays; d != nil {
		t.Errorf("a new disk is full in %.1f days because of the old one", *d)
	}
}

func TestWarningDoesNotFlicker(t *testing.T) {
	for _, c := range []struct{ before, now, want float64 }{{6, 8, health.SoonDays}, {8, 8, 8}, {6, 5, 5}, {6, 20, 20}} {
		if got := steadied(c.before, true, c.now); got != c.want {
			t.Errorf("%v days after %v: %v, want %v", c.now, c.before, got, c.want)
		}
	}
}

func TestNewBadSectors(t *testing.T) {
	w := newWorld(t)
	good := true
	drive := collect.Drive{Device: "sda", ID: "abc", Passed: &good, Reallocated: 40}
	at := func(days int, bad int64) int64 {
		t.Helper()
		w.now = t0.Add(time.Duration(days) * day)
		drive.Reallocated = bad
		return w.see(1, disk, drive).Drives[0].NewlyBad
	}
	if n := at(0, 40); n != 0 {
		t.Errorf("%d are new on the first day; nobody knows since when they are bad", n)
	}
	if n := at(10, 40); n != 0 {
		t.Errorf("%d new without a change", n)
	}
	if n := at(20, 48); n != 8 {
		t.Errorf("%d new, want 8", n)
	}
	drive.Device = "sdc" // plugged in elsewhere
	if n := at(25, 50); n != 10 {
		t.Errorf("%d new, want 10", n)
	}
	w.k = New(w.k.db, slog.Default()) // after a restart
	w.k.now = func() time.Time { return w.now }
	if n := at(45, 50); n != 10 {
		t.Errorf("%d new after a restart, want 10", n)
	}
	if n := at(56, 50); n != 0 {
		t.Errorf("%d new a month later, want 0", n)
	}
	drive.Asleep = true
	if n := at(57, 60); n != 0 {
		t.Errorf("a sleeping drive's old numbers were counted: %d", n)
	}
}
