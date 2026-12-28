package poller

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/lostb053/Argus100/agent/internal/collect"
	"github.com/lostb053/Argus100/agent/internal/health"
)

type fakeCollector struct {
	err  error
	host string
}

func (*fakeCollector) Source() string { return collect.SourceSSH }
func (*fakeCollector) Close() error   { return nil }
func (f *fakeCollector) Collect(context.Context) (*collect.Snapshot, error) {
	if f.err != nil {
		return nil, f.err
	}
	return &collect.Snapshot{Host: &collect.HostInfo{Hostname: f.host}}, nil
}

func TestFailureKeepsStaleData(t *testing.T) {
	fc := &fakeCollector{host: "server"}
	target := Target{Name: "server", Collector: fc}
	p := New([]Target{target}, time.Minute, time.Second, slog.New(slog.NewTextHandler(io.Discard, nil)))
	ctx := context.Background()

	p.PollOnce(ctx, target)
	good := p.Snapshots()[0]
	if !good.OK || good.LastOKAt == nil || good.Source != collect.SourceSSH {
		t.Fatalf("good = %+v", good)
	}

	fc.err = errors.New("dial: refused")
	p.PollOnce(ctx, target)
	if once := p.Snapshots()[0]; !once.OK || !once.Missed {
		t.Errorf("after one miss = %+v", once)
	}
	p.PollOnce(ctx, target)
	bad := p.Snapshots()[0]
	if bad.OK || bad.Error != "dial: refused" {
		t.Fatalf("bad = %+v", bad)
	}
	if bad.Host == nil || bad.Host.Hostname != "server" {
		t.Error("stale data was dropped")
	}
	if !bad.LastOKAt.Equal(*good.LastOKAt) {
		t.Error("lastOkAt moved on a failure")
	}

	fc.err = nil
	p.PollOnce(ctx, target)
	if again := p.Snapshots()[0]; !again.OK || again.Error != "" {
		t.Fatalf("recovered = %+v", again)
	}
}

func TestFailureBeforeAnySuccess(t *testing.T) {
	target := Target{Name: "server", Collector: &fakeCollector{err: errors.New("boom")}}
	p := New([]Target{target}, time.Minute, time.Second, slog.New(slog.NewTextHandler(io.Discard, nil)))
	p.PollOnce(context.Background(), target)
	s := p.Snapshots()
	if len(s) != 1 || s[0].OK || s[0].LastOKAt != nil || s[0].Host != nil {
		t.Fatalf("snapshots = %+v", s)
	}
}

func TestShutdownIsNotAFailure(t *testing.T) {
	target := Target{Name: "server", Collector: &fakeCollector{err: context.Canceled}}
	p := New([]Target{target}, time.Minute, time.Second, slog.New(slog.NewTextHandler(io.Discard, nil)))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	p.PollOnce(ctx, target)
	if len(p.Snapshots()) != 0 {
		t.Fatal("a cancelled poll was recorded")
	}
}

type fakeConn struct {
	fakeCollector
	total, next int64
}

func (f *fakeConn) Connects() int64 { return f.total }
func (f *fakeConn) Collect(ctx context.Context) (*collect.Snapshot, error) {
	f.total += f.next
	return f.fakeCollector.Collect(ctx)
}

func TestResultsAreReported(t *testing.T) {
	fc := &fakeConn{next: 1}
	target := Target{Name: "server", Collector: fc}
	p := New([]Target{target}, time.Minute, time.Second, slog.New(slog.NewTextHandler(io.Discard, nil)))
	var got []Result
	p.OnResult(func(r Result) { got = append(got, r) })
	ctx := context.Background()
	p.PollOnce(ctx, target) // first connection
	fc.next = 0
	p.PollOnce(ctx, target) // same connection
	fc.next, fc.err = 1, errors.New("boom")
	p.PollOnce(ctx, target) // redialled, then failed
	if len(got) != 3 || got[0].Reconnected || got[1].Reconnected || !got[2].Reconnected || got[2].Err == nil || got[0].Err != nil {
		t.Fatalf("results = %+v", got)
	}
}

type fakeDrives struct {
	fakeCollector
	drives []collect.Drive
	derr   error
}

func (f *fakeDrives) ReadDrives(context.Context) ([]collect.Drive, error) { return f.drives, f.derr }

func TestDrivesKeepLastKnown(t *testing.T) {
	yes := true
	fd := &fakeDrives{drives: []collect.Drive{{Device: "sda", Passed: &yes, TempC: 30}}}
	target := Target{Name: "server", Collector: fd}
	p := New([]Target{target}, time.Minute, time.Second, slog.New(slog.NewTextHandler(io.Discard, nil)))
	ctx := context.Background()
	p.PollOnce(ctx, target)
	p.PollDrives(ctx, target)

	fd.drives = []collect.Drive{{Device: "sda", Asleep: true}}
	p.PollDrives(ctx, target)
	if d := p.Snapshots()[0].Drives[0]; !d.Asleep || d.TempC != 30 || d.Passed == nil {
		t.Errorf("sleeping drive = %+v", d)
	}
	fd.derr = errors.New("boom")
	p.PollDrives(ctx, target)
	if s := p.Snapshots()[0]; s.DrivesError != "boom" || len(s.Drives) != 1 || !s.OK {
		t.Errorf("after an error = %+v", s)
	}
}

type agentCollector struct{ fakeCollector }

func (*agentCollector) Source() string { return collect.SourceAgent }

func TestSecondRouteTakesOver(t *testing.T) {
	ssh, agent := &fakeCollector{host: "over ssh"}, &agentCollector{fakeCollector{host: "from agent"}}
	target := Target{Name: "server", Collector: ssh, Second: agent}
	p := New([]Target{target}, time.Minute, time.Second, slog.New(slog.NewTextHandler(io.Discard, nil)))
	var got []Result
	p.OnResult(func(r Result) { got = append(got, r) })
	ctx := context.Background()

	p.PollOnce(ctx, target)
	if s := p.Snapshots()[0]; s.Source != "ssh" || len(s.Routes) != 2 || !s.Routes[1].OK {
		t.Errorf("both up = %+v", s)
	}
	ssh.err = errors.New("dial: refused")
	p.PollOnce(ctx, target)
	if s := p.Snapshots()[0]; !s.OK || s.Source != "agent" || s.Host.Hostname != "from agent" || s.Routes[0].Error == "" {
		t.Errorf("ssh down = %+v", s)
	}
	agent.err = errors.New("dial: refused")
	p.PollOnce(ctx, target)
	p.PollOnce(ctx, target)
	if s := p.Snapshots()[0]; s.OK || s.Source != "ssh" || s.Host.Hostname != "from agent" {
		t.Errorf("both down = %+v", s)
	}
	if len(got) != 8 || !got[2].At.Equal(got[3].At) || got[2].Err == nil || got[3].Err != nil {
		t.Errorf("results = %+v", got)
	}
}

type fullCollector struct {
	fakeCollector
	memory, disk float64
}

func (f *fullCollector) Collect(context.Context) (*collect.Snapshot, error) {
	return &collect.Snapshot{Memory: &collect.Memory{UsedPercent: f.memory}, Disks: []collect.Disk{{Mount: "/", UsedPercent: f.disk}}}, nil
}

func TestTooFullTakesTwoLooks(t *testing.T) {
	c := &fullCollector{memory: 50, disk: 50}
	target := Target{Name: "server", Collector: c}
	p := New([]Target{target}, time.Minute, time.Second, slog.New(slog.DiscardHandler))
	look := func(memory, disk float64) int {
		c.memory, c.disk = memory, disk
		p.PollOnce(t.Context(), target)
		return len(health.Problems(p.Snapshots()))
	}
	for i, want := range []struct {
		memory, disk float64
		problems     int
	}{{50, 50, 0}, {95, 50, 0}, {50, 95, 0}, {95, 96, 1}, {95, 96, 2}, {50, 50, 0}} {
		if got := look(want.memory, want.disk); got != want.problems {
			t.Errorf("look %d: %d problems, want %d", i, got, want.problems)
		}
	}
}
