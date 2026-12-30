package health

import (
	"strings"
	"testing"

	"github.com/lostb053/Argus100/agent/internal/collect"
)

func snap(name string, ok bool, mem float64, disks ...float64) collect.Snapshot {
	s := collect.Snapshot{Name: name, OK: ok, Memory: &collect.Memory{UsedPercent: mem}}
	for i, d := range disks {
		s.Disks = append(s.Disks, collect.Disk{Mount: string(rune('C' + i)), UsedPercent: d})
	}
	return s
}

func TestLevels(t *testing.T) {
	cases := []struct {
		name  string
		snaps []collect.Snapshot
		want  Level
	}{
		{"nothing yet", nil, Unknown},
		{"all fine", []collect.Snapshot{snap("pc", true, 50, 40)}, OK},
		{"disk warn", []collect.Snapshot{snap("pc", true, 50, 85)}, Warn},
		{"memory crit", []collect.Snapshot{snap("pc", true, 95)}, Crit},
		{"down beats crit", []collect.Snapshot{snap("pc", true, 95), snap("server", false, 10)}, Down},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := Overall(tc.snaps); got != tc.want {
				t.Fatalf("Overall = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestProblemsIgnoreStaleNumbers(t *testing.T) {
	p := Problems([]collect.Snapshot{snap("pc", true, 50, 93, 20), snap("server", false, 99, 99)})
	if len(p) != 2 || p[0].Text != "pc C 93% full" || p[1].Text != "server not reporting" {
		t.Fatalf("problems = %+v", p)
	}
}

func TestDiskLevel(t *testing.T) {
	for _, tc := range []struct {
		used, days float64 // no days when 0
		level      Level
		text       string
	}{
		{40, 0, OK, "40% full"},
		{40, 12, OK, "40% full"}, // no reason to worry yet
		{40, 6.4, Warn, "will be full in about 6 days"},
		{85, 1, Warn, "will be full in about 24 hours"},
		{85, 0.04, Warn, "will be full in about 1 hour"},
		{85, 0.001, Warn, "will be full within the hour"},
		{94, 0, Crit, "94% full"},
		{94, 2, Crit, "94% full, and completely in about 2 days"},
	} {
		d := collect.Disk{Mount: "/", UsedPercent: tc.used}
		if tc.days > 0 {
			d.FullInDays = &tc.days
		}
		if l, text := DiskLevel(d); l != tc.level || text != tc.text {
			t.Errorf("%v%%, full in %v days: %v %q, want %v %q", tc.used, tc.days, l, text, tc.level, tc.text)
		}
		problems := Problems([]collect.Snapshot{{Name: "pc", OK: true, Disks: []collect.Disk{d}}})
		if soon := tc.level == Warn; soon != (len(problems) == 1 && problems[0].Key == "pc:disk:/:soon") {
			t.Errorf("%v%%, full in %v days: problems %+v", tc.used, tc.days, problems)
		}
	}
}

func TestFullestDisk(t *testing.T) {
	if d := FullestDisk(snap("pc", true, 0, 10, 70, 30)); d == nil || d.UsedPercent != 70 {
		t.Fatalf("fullest = %+v", d)
	}
	if FullestDisk(collect.Snapshot{}) != nil {
		t.Fatal("want nil with no disks")
	}
}

func TestDrives(t *testing.T) {
	yes, no, worn := true, false, 95
	s := snap("server", true, 10)
	s.Drives = []collect.Drive{
		{Device: "sda", Passed: &yes, Reallocated: 4}, // replaced sectors alone are fine
		{Device: "sdb", Passed: &yes, Pending: 2},
		{Device: "sdc", Model: "Old SSD", Passed: &yes, WearPercent: &worn},
		{Device: "sdd", Error: "not permitted"}, // unread is not a problem
		{Device: "sde", Passed: &yes, Reallocated: 12, NewlyBad: 8},
	}
	p := Problems([]collect.Snapshot{s})
	if len(p) != 3 || p[2].Text != "server drive sde is going bad: 8 more bad sectors within a month, 12 in all" || p[0].Key != "server:drive:sdb" || p[0].Level != Warn || p[1].Text != "server drive Old SSD has used 95% of its write endurance" {
		t.Fatalf("problems = %+v", p)
	}
	if HostLevel(s) != Warn {
		t.Errorf("level = %v", HostLevel(s))
	}
	s.Drives[0].Passed = &no
	if HostLevel(s) != Crit {
		t.Errorf("level with a failing drive = %v", HostLevel(s))
	}
}

func TestUnits(t *testing.T) {
	s := snap("server", true, 10)
	s.Units = []collect.Unit{
		{Kind: "docker", Name: "old", State: "exited"},
		{Kind: "systemd", Name: "wpa", State: "failed", Trouble: true},
		{Kind: "docker", Name: "auth", State: "running", Up: true, Trouble: true},
	}
	if p := Problems([]collect.Snapshot{s}); len(p) != 1 || p[0].Text != "server auth is unhealthy" || HostLevel(s) != Warn {
		t.Fatalf("problems = %+v, level %v", p, HostLevel(s))
	}
	s.Units[0].Watched = true
	if p := Problems([]collect.Snapshot{s}); len(p) != 2 || p[0].Text != "server old is not running (exited)" || HostLevel(s) != Crit {
		t.Fatalf("problems = %+v, level %v", p, HostLevel(s))
	}
}

func TestWorthALookNamesTheReason(t *testing.T) {
	filling := snap("server", true, 85, 83, 50, 95)
	filling.Risen = []string{filling.Disks[2].Mount}
	got := WorthALook([]collect.Snapshot{snap("pc", true, 50, 40), filling, snap("off", false, 85, 85)})
	if len(got) != 3 || !strings.HasPrefix(got[0], "server memory: 85%") || !strings.HasPrefix(got[1], "server disk ") {
		t.Errorf("got %q", got)
	}
	if got := WorthALook(nil); got == nil || len(got) != 0 {
		t.Errorf("got %#v, want an empty list for JSON", got)
	}
}

func TestShareLevel(t *testing.T) {
	share := func(v float64) *float64 { return &v }
	for _, c := range []struct {
		up   *float64
		want Level
	}{{nil, Unknown}, {share(1), OK}, {share(0.995), OK}, {share(0.99), Warn}, {share(0.9), Warn}, {share(0.89), Crit}} {
		if got := ShareLevel(c.up); got != c.want {
			t.Errorf("ShareLevel(%v) = %v, want %v", c.up, got, c.want)
		}
	}
}
