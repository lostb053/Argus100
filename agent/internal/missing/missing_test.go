package missing

import (
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/lostb053/Argus100/agent/internal/collect"
	"github.com/lostb053/Argus100/agent/internal/data"
	"github.com/lostb053/Argus100/agent/internal/health"
)

type nas struct {
	t    *testing.T
	db   *data.DB
	b    *Tracker
	now  time.Time
	snap collect.Snapshot
}

func newNAS(t *testing.T) *nas {
	t.Helper()
	db, err := data.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	at := time.Unix(1_800_000_000, 0)
	good := true
	n := &nas{t: t, db: db, now: at, snap: collect.Snapshot{Name: "nas", OK: true, DrivesAt: &at,
		Disks:  []collect.Disk{{Mount: "/"}, {Mount: "/mnt/backup"}},
		Drives: []collect.Drive{{Device: "/dev/sda", Model: "WD", Passed: &good}},
		Units:  []collect.Unit{{Kind: collect.UnitDocker, Name: "web", State: "running", Up: true}},
	}}
	n.restart()
	return n
}

func (n *nas) restart() {
	b, err := Open(n.db, slog.New(slog.DiscardHandler))
	if err != nil {
		n.t.Fatal(err)
	}
	b.now = func() time.Time { return n.now }
	n.b = b
}

func (n *nas) look() string {
	s := []collect.Snapshot{n.snap}
	n.b.Look(s)
	var out []string
	for _, p := range health.Problems(s) {
		if !p.Dismiss {
			n.t.Errorf("%s can't be dismissed", p.Key)
		}
		out = append(out, p.Text)
	}
	return strings.Join(out, "; ")
}

func (n *nas) expect(after time.Duration, want string) {
	n.t.Helper()
	for end := n.now.Add(after); n.now.Before(end); {
		n.look()
		n.now = n.now.Add(min(time.Minute, end.Sub(n.now)))
	}
	if got := n.look(); got != want {
		n.t.Errorf("got %q, want %q", got, want)
	}
}

func TestMissingDisk(t *testing.T) {
	n := newNAS(t)
	disks := n.snap.Disks
	n.expect(25*time.Hour, "")
	n.snap.Disks = append(disks[:2:2], collect.Disk{Mount: "/media/stick"})
	n.expect(time.Hour, "")
	n.snap.Disks = disks[:1]
	n.expect(time.Minute, "")
	n.expect(5*time.Minute, "nas /mnt/backup is gone") // and the stick is no news
	n.restart()
	n.expect(0, "nas /mnt/backup is gone")
	n.snap.Disks = disks
	n.expect(0, "")
	n.snap.Disks = disks[:1]
	n.expect(5*time.Minute, "nas /mnt/backup is gone")
	for _, want := range []bool{true, false} {
		if found, err := n.b.Dismiss("nas:disk:/mnt/backup"); found != want || err != nil {
			t.Errorf("dismissed: %v, %v", found, err)
		}
	}
	n.expect(5*time.Minute, "")
}

func TestStoppedWithAnError(t *testing.T) {
	n := newNAS(t)
	n.expect(0, "")
	u := &n.snap.Units[0]
	u.Up, u.State = false, "exited"
	for code, want := range map[int]string{0: "", 143: "", 137: "", 1: "nas web stopped with error 1"} {
		u.Detail = fmt.Sprintf("Exited (%d) 2 minutes ago", code)
		n.expect(0, want)
	}
	u.Detail, u.OutOfMemory = "Exited (137) 2 minutes ago", true
	n.expect(0, "nas web was ended because it ran out of memory")
	n.b.Stopped("nas", "web")
	n.expect(0, "")
}

func TestUnreadable(t *testing.T) {
	n := newNAS(t)
	n.expect(time.Minute, "")
	n.snap.UnitsError, n.snap.DrivesError = "Docker is not running", "no smartctl"
	n.expect(3*time.Minute, "")
	n.expect(3*time.Minute, "nas can't list its containers any more: Docker is not running")
	if found, err := n.b.Dismiss("nas:unread:units"); !found || err != nil {
		t.Error(found, err)
	}
	n.expect(2*time.Hour, "nas can't tell how its drives are any more: no smartctl")
	n.snap.DrivesError = ""
	n.expect(0, "")

	fresh := newNAS(t) // where it never worked, that is no news
	fresh.snap.Units, fresh.snap.Drives = nil, nil
	fresh.snap.UnitsError, fresh.snap.DrivesError = "Docker is not installed", "no smartctl"
	fresh.expect(3*time.Hour, "")
}
