package collect

import (
	"context"
	"fmt"
	"runtime"
	"strings"
	"sync/atomic"
	"time"

	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/disk"
	"github.com/shirou/gopsutil/v4/host"
	"github.com/shirou/gopsutil/v4/load"
	"github.com/shirou/gopsutil/v4/mem"
)

// Local collects metrics from the machine the agent runs on (Windows or Linux).
type Local struct {
	watch  []string
	docker *atomic.Bool
	localState
}

// NewLocal returns a collector for this machine. watch names the containers and
// services that should always be running. Containers are only listed while
// docker is true.
func NewLocal(watch []string, docker *atomic.Bool) *Local {
	return &Local{watch: watch, docker: docker, localState: localState{}}
}

// Source implements Collector.
func (*Local) Source() string { return SourceLocal }

// Close implements Collector.
func (*Local) Close() error { return nil }

// skipFS lists pseudo filesystems that are not worth reporting.
var skipFS = map[string]bool{
	"tmpfs": true, "devtmpfs": true, "overlay": true, "squashfs": true,
	"efivarfs": true, "proc": true, "sysfs": true, "cgroup2": true,
}

// Collect implements Collector.
func (*Local) Collect(ctx context.Context) (*Snapshot, error) {
	snap := &Snapshot{Source: SourceLocal}

	hi, err := host.InfoWithContext(ctx)
	if err != nil {
		return nil, fmt.Errorf("host info: %w", err)
	}
	snap.Host = &HostInfo{
		Hostname:  hi.Hostname,
		OS:        hi.OS,
		Platform:  strings.TrimSpace(hi.Platform + " " + hi.PlatformVersion),
		Kernel:    hi.KernelVersion,
		UptimeSec: hi.Uptime,
	}
	if runtime.GOOS != "windows" { // Windows has no load average
		if l, err := load.AvgWithContext(ctx); err == nil {
			snap.Host.Load = &[3]float64{l.Load1, l.Load5, l.Load15}
		}
	}

	perCore, err := cpu.PercentWithContext(ctx, 500*time.Millisecond, true)
	if err != nil {
		return nil, fmt.Errorf("cpu: %w", err)
	}
	c := &CPU{Cores: len(perCore), PerCore: make([]float64, len(perCore))}
	var sum float64
	for i, p := range perCore {
		c.PerCore[i] = round1(p)
		sum += p
	}
	if len(perCore) > 0 {
		c.Percent = round1(sum / float64(len(perCore)))
	}
	snap.CPU = c

	vm, err := mem.VirtualMemoryWithContext(ctx)
	if err != nil {
		return nil, fmt.Errorf("memory: %w", err)
	}
	avail := min(vm.Available, vm.Total)
	m := &Memory{Total: vm.Total, Available: avail, Used: vm.Total - avail}
	m.UsedPercent = percent(m.Used, m.Total)
	if total, used, err := swap(ctx); err == nil {
		m.SwapTotal, m.SwapUsed = total, used
	}
	snap.Memory = m

	parts, err := disk.PartitionsWithContext(ctx, false)
	if err != nil {
		return nil, fmt.Errorf("partitions: %w", err)
	}
	seen := map[string]bool{}
	for _, p := range parts {
		if skipFS[p.Fstype] || seen[p.Mountpoint] || isRemoteDrive(p.Mountpoint) {
			continue
		}
		u, err := disk.UsageWithContext(ctx, p.Mountpoint)
		if err != nil || u.Total == 0 { // e.g. an empty card reader
			continue
		}
		seen[p.Mountpoint] = true
		snap.Disks = append(snap.Disks, Disk{
			Mount:       p.Mountpoint,
			Device:      p.Device,
			FS:          p.Fstype,
			Total:       u.Total,
			Used:        u.Used,
			Free:        u.Free,
			UsedPercent: percent(u.Used, u.Used+u.Free),
		})
	}
	return snap, nil
}
