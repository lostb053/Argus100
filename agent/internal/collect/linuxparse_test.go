package collect

import (
	"errors"
	"strings"
	"testing"
)

// sampleOutput is what linuxScript prints on a small Debian box.
const sampleOutput = `@@hostname
debian
@@kernel
Linux 6.12.48+deb13-amd64
@@platform
Debian GNU/Linux 13 (trixie)
@@uptime
356400.52 1300000.10
@@loadavg
0.15 0.20 0.25 1/250 12345
@@stat1
cpu  1000 0 500 8000 500 0 0 0 0 0
cpu0 500 0 250 4000 250 0 0 0 0 0
cpu1 500 0 250 4000 250 0 0 0 0 0
@@stat2
cpu  1100 0 550 8300 550 0 0 0 0 0
cpu0 600 0 300 4100 300 0 0 0 0 0
cpu1 500 0 250 4200 250 0 0 0 0 0
@@meminfo
MemTotal:        8000000 kB
MemFree:         1000000 kB
MemAvailable:    6000000 kB
Buffers:          100000 kB
Cached:          2000000 kB
SwapTotal:       1000000 kB
SwapFree:         750000 kB
@@df
Filesystem     Type     1B-blocks        Used      Avail Mounted on
/dev/nvme0n1p2 ext4  100000000000 40000000000 55000000000 /
/dev/nvme0n1p1 vfat     535805952     6123520   529682432 /boot/efi
/dev/sda1      ext4  2000000000000 1000000000000 1000000000000 /mnt/media disk
@@end
`

func TestParseLinuxOutput(t *testing.T) {
	s, err := parseLinuxOutput(sampleOutput)
	if err != nil {
		t.Fatal(err)
	}
	if s.Host.Hostname != "debian" || s.Host.OS != "linux" || s.Host.Platform != "Debian GNU/Linux 13 (trixie)" {
		t.Errorf("host = %+v", s.Host)
	}
	if s.Host.UptimeSec != 356400 {
		t.Errorf("uptime = %d", s.Host.UptimeSec)
	}
	if *s.Host.Load != [3]float64{0.15, 0.20, 0.25} {
		t.Errorf("load = %v", *s.Host.Load)
	}

	// Aggregate: total delta 100+50+300+50 = 500, idle delta 300+50 = 350 -> 30% busy.
	if s.CPU.Percent != 30 || s.CPU.Cores != 2 {
		t.Errorf("cpu = %+v", s.CPU)
	}
	// cpu0: delta 100+50+100+50 = 300, idle 150 -> 50%. cpu1: only idle moved -> 0%.
	if s.CPU.PerCore[0] != 50 || s.CPU.PerCore[1] != 0 {
		t.Errorf("per core = %v", s.CPU.PerCore)
	}

	m := s.Memory
	if m.Total != 8000000*1024 || m.Available != 6000000*1024 || m.Used != 2000000*1024 || m.UsedPercent != 25 {
		t.Errorf("memory = %+v", m)
	}
	if m.SwapTotal != 1000000*1024 || m.SwapUsed != 250000*1024 {
		t.Errorf("swap = %+v", m)
	}

	if len(s.Disks) != 3 {
		t.Fatalf("disks = %+v", s.Disks)
	}
	if d := s.Disks[2]; d.Mount != "/mnt/media disk" || d.UsedPercent != 50 {
		t.Errorf("mount with a space = %+v", d)
	}
	// df Use% leaves reserved blocks out: 40 / (40+55) = 42.1%.
	if s.Disks[0].UsedPercent != 42.1 {
		t.Errorf("root used%% = %v", s.Disks[0].UsedPercent)
	}
}

func TestParseTruncated(t *testing.T) {
	cut := sampleOutput[:strings.Index(sampleOutput, "@@df")]
	if _, err := parseLinuxOutput(cut); !errors.Is(err, ErrTruncated) {
		t.Fatalf("err = %v, want ErrTruncated", err)
	}
}

func TestParseBadSection(t *testing.T) {
	bad := strings.Replace(sampleOutput, "MemTotal:        8000000 kB\n", "", 1)
	_, err := parseLinuxOutput(bad)
	var pe *ParseError
	if !errors.As(err, &pe) || pe.Section != "meminfo" {
		t.Fatalf("err = %v, want meminfo ParseError", err)
	}
}

func TestParseMeminfoOldKernel(t *testing.T) {
	m, err := parseMeminfo("MemTotal: 1000 kB\nMemFree: 100 kB\nBuffers: 50 kB\nCached: 250 kB\n")
	if err != nil {
		t.Fatal(err)
	}
	if m.Available != 400*1024 || m.Used != 600*1024 {
		t.Errorf("memory = %+v", m)
	}
}

func TestParseCPUCounterReset(t *testing.T) {
	// A second sample lower than the first (counter reset) must not underflow.
	c, err := parseCPUStat("cpu 900 0 0 900 0 0 0 0\n", "cpu 100 0 0 100 0 0 0 0\n")
	if err != nil {
		t.Fatal(err)
	}
	if c.Percent != 0 {
		t.Errorf("percent = %v", c.Percent)
	}
}

func TestSplitSectionsCRLF(t *testing.T) {
	sec, err := splitSections("@@a\r\nx\r\n@@end\r\n")
	if err != nil || sec["a"] != "x" {
		t.Fatalf("sec = %q, err = %v", sec, err)
	}
}
