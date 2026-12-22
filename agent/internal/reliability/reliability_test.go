package reliability

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

var t0 = time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)

// newStore opens a log in a folder whose name needs escaping, with a fixed clock.
func newStore(t *testing.T, now time.Time) *Store {
	t.Helper()
	s, err := Open(filepath.Join(t.TempDir(), "a#b !c%20.db"), []string{"server"}, 30*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	s.now = func() time.Time { return now }
	return s
}

func add(t *testing.T, s *Store, at time.Time, kind string, reconnected bool) {
	t.Helper()
	if err := s.Add(Poll{Host: "server", Source: "ssh", At: at, Took: 100 * time.Millisecond, Kind: kind, Error: kind, Reconnected: reconnected}); err != nil {
		t.Fatal(err)
	}
}

func report(t *testing.T, s *Store) HostReport {
	t.Helper()
	r, err := s.Report(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Hosts) != 1 {
		t.Fatalf("hosts = %+v", r.Hosts)
	}
	return r.Hosts[0]
}

func TestReport(t *testing.T) {
	s := newStore(t, t0)
	// Three days ago: one failure, only in the longer windows.
	old := t0.Add(-72 * time.Hour)
	add(t, s, old, "", false)
	add(t, s, old.Add(30*time.Second), "auth", false)
	add(t, s, old.Add(60*time.Second), "", false)
	// Today: a drop that recovered at once, then a two-poll outage.
	day := t0.Add(-time.Hour)
	for i, p := range []struct {
		kind  string
		recon bool
	}{{"", true}, {"", false}, {"", true}, {"dropped", false}, {"unreachable", false}, {"", true}} {
		add(t, s, day.Add(time.Duration(i)*30*time.Second), p.kind, p.recon)
	}

	h := report(t, s)
	d, w := h.Windows[0], h.Windows[1]
	if d.Name != "24h" || d.Polls != 6 || d.Failures != 2 || d.SuccessPercent != 66.66 {
		t.Errorf("24h = %+v", d)
	}
	// The first reconnect followed a three-day gap and the last one an outage: neither is a recovered drop.
	if d.RecoveredDrops != 1 {
		t.Errorf("recovered drops = %d, want 1", d.RecoveredDrops)
	}
	if d.Outages != 1 || d.DowntimeSec != 60 || d.FailuresByKind["dropped"] != 1 || d.FailuresByKind["unreachable"] != 1 {
		t.Errorf("24h outages = %+v", d)
	}
	if w.Polls != 9 || w.Failures != 3 || w.Outages != 2 || w.DowntimeSec != 90 {
		t.Errorf("7d = %+v", w)
	}
	if d.MedianMs != 100 || d.P95Ms != 100 {
		t.Errorf("timing = %+v", d)
	}
	if len(h.Outages) != 2 || h.Outages[0].Kind != "dropped" || h.Outages[0].Polls != 2 || h.Outages[0].End == nil || h.Outages[0].Ongoing {
		t.Errorf("outages = %+v", h.Outages)
	}
	if !h.Since.Equal(old) {
		t.Errorf("since = %v", h.Since)
	}
}

func TestOngoingOutage(t *testing.T) {
	s := newStore(t, t0)
	add(t, s, t0.Add(-60*time.Second), "", false)
	add(t, s, t0.Add(-30*time.Second), "timeout", false)
	add(t, s, t0, "timeout", false)
	if o := report(t, s).Outages[0]; !o.Ongoing || o.End != nil || o.DurationSec != 30 {
		t.Errorf("outage = %+v", o)
	}
}

func TestGapIsNotDowntime(t *testing.T) {
	s := newStore(t, t0)
	add(t, s, t0.Add(-10*time.Hour), "unreachable", false) // then the PC slept
	add(t, s, t0.Add(-30*time.Second), "", true)
	h := report(t, s)
	if h.Windows[0].DowntimeSec != 0 || h.Windows[0].RecoveredDrops != 0 {
		t.Errorf("24h = %+v", h.Windows[0])
	}
	if o := h.Outages[0]; o.Ongoing || o.End != nil {
		t.Errorf("outage = %+v", o)
	}
}

func TestSuccessIsRoundedDown(t *testing.T) {
	ta := newTally("server", "ssh", t0, time.Hour)
	for i := range 100_000 {
		p := Poll{At: t0.Add(-time.Duration(i) * time.Millisecond)}
		if i == 5 {
			p.Kind = "timeout"
		}
		ta.add(p)
	}
	if got := ta.report().Windows[0].SuccessPercent; got != 99.99 {
		t.Errorf("success = %v, want 99.99", got)
	}
}

func TestPrune(t *testing.T) {
	s := newStore(t, t0)
	add(t, s, t0.Add(-91*24*time.Hour), "", false)
	s.pruned = time.Time{}
	add(t, s, t0, "", false)
	var n int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM polls`).Scan(&n); err != nil || n != 1 {
		t.Errorf("polls = %d, err %v; want 1", n, err)
	}
}

func TestReopenKeepsHistory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "r.db")
	for range 2 {
		s, err := Open(path, []string{"server"}, 30*time.Second)
		if err != nil {
			t.Fatal(err)
		}
		add(t, s, time.Now(), "", false)
		if err := s.Close(); err != nil {
			t.Fatal(err)
		}
	}
	s, err := Open(path, []string{"server"}, 30*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.Close() }()
	if got := report(t, s).Windows[0].Polls; got != 2 {
		t.Errorf("polls = %d, want 2", got)
	}
}

func TestOnlyThisRoute(t *testing.T) {
	s := newStore(t, t0)
	for i, p := range []struct{ ssh, agent string }{{"", ""}, {"dropped", ""}, {"unreachable", "unreachable"}} {
		at := t0.Add(time.Duration(i-3) * 30 * time.Second)
		add(t, s, at, p.ssh, false)
		if err := s.Add(Poll{Host: "server", Source: "agent", At: at, Kind: p.agent}); err != nil {
			t.Fatal(err)
		}
	}
	r, err := s.Report(context.Background())
	if err != nil || len(r.Hosts) != 2 || r.Hosts[0].Source != "ssh" {
		t.Fatalf("report = %+v, err %v", r, err)
	}
	ssh, agent := r.Hosts[0].Windows[0], r.Hosts[1].Windows[0]
	if ssh.Failures != 2 || ssh.OnlyThisRoute != 1 || agent.Failures != 1 || agent.OnlyThisRoute != 0 {
		t.Errorf("ssh = %+v, agent = %+v", ssh, agent)
	}
}
