package collect

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// linuxScript runs on the remote host in one SSH session. It reads machine
// readable sources (/proc, df --output) rather than tool output meant for people,
// and marks each part with an @@name line. The @@end marker lets the parser tell
// a complete answer from one cut off by a dropped connection.
const linuxScript = `export LC_ALL=C
echo '@@hostname'; hostname
echo '@@kernel'; uname -sr
echo '@@platform'; ( . /etc/os-release 2>/dev/null && echo "$PRETTY_NAME" )
echo '@@uptime'; cat /proc/uptime
echo '@@loadavg'; cat /proc/loadavg
echo '@@stat1'; grep '^cpu' /proc/stat
sleep 0.5
echo '@@stat2'; grep '^cpu' /proc/stat
echo '@@meminfo'; cat /proc/meminfo
echo '@@df'; timeout 10 df -l -B1 --output=source,fstype,size,used,avail,target -x tmpfs -x devtmpfs -x overlay -x squashfs -x efivarfs 2>/dev/null
echo '@@end'
`

// ErrTruncated means the remote output stopped before the @@end marker.
var ErrTruncated = errors.New("remote output truncated (no @@end marker)")

// ParseError is a failure to understand one section of the remote output.
type ParseError struct {
	Section string
	Err     error
}

func (e *ParseError) Error() string { return fmt.Sprintf("parse %s: %v", e.Section, e.Err) }
func (e *ParseError) Unwrap() error { return e.Err }

// splitSections splits script output on @@name marker lines.
func splitSections(out string) (map[string]string, error) {
	sections, _, err := splitSectionsOrdered(out)
	return sections, err
}

// splitSectionsOrdered also returns the names in the order they came.
func splitSectionsOrdered(out string) (map[string]string, []string, error) {
	sections := map[string]string{}
	var order []string
	var name string
	var body strings.Builder
	ended := false
	flush := func() {
		if name != "" {
			order = append(order, name)
			sections[name] = strings.TrimRight(body.String(), "\n")
		}
		body.Reset()
	}
	for _, line := range strings.Split(strings.ReplaceAll(out, "\r\n", "\n"), "\n") {
		if strings.HasPrefix(line, "@@") {
			flush()
			name = strings.TrimSpace(line[2:])
			if name == "end" {
				ended = true
				name = ""
				break
			}
			continue
		}
		if name != "" {
			body.WriteString(line)
			body.WriteByte('\n')
		}
	}
	flush()
	if !ended {
		return sections, order, ErrTruncated
	}
	return sections, order, nil
}

// parseLinuxOutput turns the whole script output into a snapshot.
func parseLinuxOutput(out string) (*Snapshot, error) {
	sec, err := splitSections(out)
	if err != nil {
		return nil, err
	}
	snap := &Snapshot{Source: SourceSSH}

	up, err := parseUptime(sec["uptime"])
	if err != nil {
		return nil, &ParseError{"uptime", err}
	}
	load, err := parseLoadavg(sec["loadavg"])
	if err != nil {
		return nil, &ParseError{"loadavg", err}
	}
	snap.Host = &HostInfo{
		Hostname:  strings.TrimSpace(sec["hostname"]),
		OS:        "linux",
		Platform:  strings.TrimSpace(sec["platform"]),
		Kernel:    strings.TrimSpace(sec["kernel"]),
		UptimeSec: up,
		Load:      load,
	}

	if snap.CPU, err = parseCPUStat(sec["stat1"], sec["stat2"]); err != nil {
		return nil, &ParseError{"stat", err}
	}
	if snap.Memory, err = parseMeminfo(sec["meminfo"]); err != nil {
		return nil, &ParseError{"meminfo", err}
	}
	if snap.Disks, err = parseDf(sec["df"]); err != nil {
		return nil, &ParseError{"df", err}
	}
	return snap, nil
}

func parseUptime(s string) (uint64, error) {
	f := strings.Fields(s)
	if len(f) == 0 {
		return 0, errors.New("empty")
	}
	v, err := strconv.ParseFloat(f[0], 64)
	if err != nil {
		return 0, err
	}
	return uint64(v), nil
}

func parseLoadavg(s string) (*[3]float64, error) {
	f := strings.Fields(s)
	if len(f) < 3 {
		return nil, errors.New("expected 3 fields")
	}
	var out [3]float64
	for i := range out {
		v, err := strconv.ParseFloat(f[i], 64)
		if err != nil {
			return nil, err
		}
		out[i] = v
	}
	return &out, nil
}

// parseMeminfo reads /proc/meminfo, whose values are in kB.
func parseMeminfo(s string) (*Memory, error) {
	vals := map[string]uint64{}
	for _, line := range strings.Split(s, "\n") {
		k, rest, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		f := strings.Fields(rest)
		if len(f) == 0 {
			continue
		}
		n, err := strconv.ParseUint(f[0], 10, 64)
		if err != nil {
			continue
		}
		if len(f) > 1 && f[1] == "kB" {
			n *= 1024
		}
		vals[strings.TrimSpace(k)] = n
	}
	total := vals["MemTotal"]
	if total == 0 {
		return nil, errors.New("MemTotal missing")
	}
	avail, ok := vals["MemAvailable"]
	if !ok { // kernels before 3.14
		avail = vals["MemFree"] + vals["Buffers"] + vals["Cached"]
	}
	avail = min(avail, total)
	m := &Memory{
		Total:     total,
		Available: avail,
		Used:      total - avail,
		SwapTotal: vals["SwapTotal"],
	}
	if free := vals["SwapFree"]; free <= m.SwapTotal {
		m.SwapUsed = m.SwapTotal - free
	}
	m.UsedPercent = percent(m.Used, m.Total)
	return m, nil
}

type cpuTimes struct{ idle, total uint64 }

func parseStatLines(s string) (map[string]cpuTimes, []string, error) {
	times := map[string]cpuTimes{}
	var order []string
	for _, line := range strings.Split(s, "\n") {
		f := strings.Fields(line)
		if len(f) < 5 || !strings.HasPrefix(f[0], "cpu") {
			continue
		}
		var vals [8]uint64 // user nice system idle iowait irq softirq steal
		for i := 0; i < len(vals) && i+1 < len(f); i++ {
			v, err := strconv.ParseUint(f[i+1], 10, 64)
			if err != nil {
				return nil, nil, fmt.Errorf("%s: %w", f[0], err)
			}
			vals[i] = v
		}
		var t cpuTimes
		for _, v := range vals {
			t.total += v
		}
		t.idle = vals[3] + vals[4]
		times[f[0]] = t
		order = append(order, f[0])
	}
	if _, ok := times["cpu"]; !ok {
		return nil, nil, errors.New("no aggregate cpu line")
	}
	return times, order, nil
}

// parseCPUStat computes usage from two /proc/stat samples taken a moment apart.
func parseCPUStat(first, second string) (*CPU, error) {
	a, _, err := parseStatLines(first)
	if err != nil {
		return nil, err
	}
	b, order, err := parseStatLines(second)
	if err != nil {
		return nil, err
	}
	busy := func(name string) float64 {
		x, y := a[name], b[name]
		if y.total <= x.total {
			return 0
		}
		dt := y.total - x.total
		di := min(y.idle-min(x.idle, y.idle), dt)
		return round1(float64(dt-di) * 100 / float64(dt))
	}
	c := &CPU{Percent: busy("cpu")}
	for _, name := range order {
		if name == "cpu" {
			continue
		}
		if _, ok := a[name]; !ok {
			continue
		}
		c.PerCore = append(c.PerCore, busy(name))
	}
	c.Cores = len(c.PerCore)
	return c, nil
}

// parseDf reads `df -B1 --output=source,fstype,size,used,avail,target`.
func parseDf(s string) ([]Disk, error) {
	var disks []Disk
	seen := map[string]bool{}
	for i, line := range strings.Split(s, "\n") {
		f := strings.Fields(line)
		if i == 0 || len(f) < 6 { // header or blank
			continue
		}
		size, err1 := strconv.ParseUint(f[2], 10, 64)
		used, err2 := strconv.ParseUint(f[3], 10, 64)
		avail, err3 := strconv.ParseUint(f[4], 10, 64)
		if err := errors.Join(err1, err2, err3); err != nil {
			return nil, fmt.Errorf("line %d: %w", i+1, err)
		}
		mount := strings.Join(f[5:], " ")
		if size == 0 || seen[mount] {
			continue
		}
		seen[mount] = true
		disks = append(disks, Disk{
			Mount:  mount,
			Device: f[0],
			FS:     f[1],
			Total:  size,
			Used:   used,
			Free:   avail,
			// Same formula as df's Use%: reserved blocks count as neither.
			UsedPercent: percent(used, used+avail),
		})
	}
	return disks, nil
}
