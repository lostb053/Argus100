package collect

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
)

// Kinds of units.
const (
	UnitDocker  = "docker"
	UnitSystemd = "systemd"
	UnitWindows = "windows"
)

// Unit is a Docker container or a system service.
type Unit struct {
	Kind   string `json:"kind"`
	Name   string `json:"name"`
	State  string `json:"state"`            // e.g. "running", "exited", "failed"
	Detail string `json:"detail,omitempty"` // e.g. "Up 8 hours (healthy)"
	Up     bool   `json:"up"`
	// Trouble is set when it is unhealthy, restarting or failed.
	Trouble bool `json:"trouble,omitempty"`
	// Watched units are the ones named in the config: they should always be up.
	Watched bool `json:"watched,omitempty"`

	// The rest is for containers only.

	Image string `json:"image,omitempty"`
	// Project is the Compose project it belongs to.
	Project string `json:"project,omitempty"`
	// Ports are the ones reachable from outside, e.g. "8080→80/tcp".
	Ports []string `json:"ports,omitempty"`
	// CPUPercent is of one core, so it can go beyond 100. Missing, like Memory,
	// when the container is not running.
	CPUPercent *float64 `json:"cpuPercent,omitempty"`
	Memory     uint64   `json:"memory,omitempty"` // in bytes
}

// UnitReader is implemented by collectors that can list containers and services.
type UnitReader interface {
	ReadUnits(ctx context.Context) ([]Unit, error)
}

// These are not fatal: the services are still reported.
var (
	errDockerDown = errors.New("Docker is not running, or this user may not use it") //nolint:staticcheck // shown to people as it is
	errNoDocker   = errors.New("Docker is not installed")                            //nolint:staticcheck // likewise
)

const dockerFormat = "{{json .}}"

// linuxUnitsScript lists every container if docker is set, every failed unit and the state of
// the watched names, which config.Host.Watch limits to safe characters.
func linuxUnitsScript(watch []string, docker bool) string {
	s := "export LC_ALL=C\n"
	if docker {
		s += `if ! command -v docker >/dev/null 2>&1; then
  echo '@@nodocker'
elif echo '@@docker'; timeout 8 docker ps -a --format '` + dockerFormat + `' 2>/dev/null; then
  echo '@@stats'; timeout 8 docker stats --no-stream --format '` + dockerFormat + `' 2>/dev/null
else
  echo '@@dockerdown'
fi
`
	}
	s += `if command -v systemctl >/dev/null 2>&1; then
  echo '@@failed'; systemctl list-units --failed --plain --no-legend --no-pager
`
	if len(watch) > 0 {
		s += "  echo '@@watched'; systemctl show --no-pager -p Id,LoadState,ActiveState,SubState -- " + "'" + strings.Join(watch, "' '") + "'\n"
	}
	return s + "fi\necho '@@end'\n"
}

func parseLinuxUnits(out string, watch []string) ([]Unit, error) {
	sec, err := splitSections(out)
	if err != nil {
		return nil, err
	}
	units, err := parseDocker(sec["docker"], sec["stats"], watch)
	if err != nil {
		return nil, err
	}
	units = append(units, parseSystemd(sec, watch, units)...)
	if _, down := sec["dockerdown"]; down {
		return units, errDockerDown
	}
	if _, missing := sec["nodocker"]; missing {
		return units, errNoDocker
	}
	return units, nil
}

// parseDocker reads `docker ps -a` and `docker stats --no-stream`, both with
// --format '{{json .}}': one object a line.
func parseDocker(ps, stats string, watch []string) ([]Unit, error) {
	usage := parseDockerStats(stats)
	var units []Unit
	for _, line := range strings.Split(ps, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var c struct{ Names, Image, State, Status, Ports, Labels string }
		if err := json.Unmarshal([]byte(line), &c); err != nil {
			return nil, &ParseError{"docker", err}
		}
		var use dockerUse
		if c.State == "running" { // the numbers may be from before it stopped
			use = usage[c.Names]
		}
		units = append(units, Unit{
			Kind: UnitDocker, Name: c.Names, State: c.State, Detail: c.Status, Image: c.Image,
			Up:      c.State == "running",
			Trouble: c.State == "restarting" || c.State == "dead" || strings.Contains(c.Status, "(unhealthy)"),
			Watched: slices.Contains(watch, c.Names),
			Project: composeProject(c.Labels), Ports: publishedPorts(c.Ports),
			CPUPercent: use.cpu, Memory: use.memory,
		})
	}
	slices.SortFunc(units, func(a, b Unit) int { return strings.Compare(a.Name, b.Name) })
	return units, nil
}

type dockerUse struct {
	cpu    *float64
	memory uint64
}

// parseDockerStats returns what it can read, by container name.
func parseDockerStats(s string) map[string]dockerUse {
	usage := map[string]dockerUse{}
	for _, line := range strings.Split(s, "\n") {
		var c struct{ Name, CPUPerc, MemUsage string }
		if json.Unmarshal([]byte(line), &c) != nil {
			continue
		}
		var u dockerUse
		if v, err := strconv.ParseFloat(strings.TrimSuffix(c.CPUPerc, "%"), 64); err == nil {
			u.cpu = &v
		}
		used, _, _ := strings.Cut(c.MemUsage, " / ")
		u.memory = dockerBytes(used)
		usage[c.Name] = u
	}
	return usage
}

// dockerBytes reads Docker's sizes, such as "12.3MiB". Zero means unreadable.
func dockerBytes(s string) uint64 {
	for _, unit := range []struct {
		suffix string
		size   float64
	}{{"TiB", 1 << 40}, {"GiB", 1 << 30}, {"MiB", 1 << 20}, {"KiB", 1 << 10}, {"B", 1}} {
		if n, ok := strings.CutSuffix(s, unit.suffix); ok {
			if v, err := strconv.ParseFloat(n, 64); err == nil && v >= 0 {
				return uint64(v * unit.size)
			}
			return 0
		}
	}
	return 0
}

// composeProject finds the project in Docker's list of labels.
func composeProject(labels string) string {
	for _, l := range strings.Split(labels, ",") {
		if p, ok := strings.CutPrefix(l, "com.docker.compose.project="); ok {
			return p
		}
	}
	return ""
}

// publishedPorts shortens "0.0.0.0:8080->80/tcp, [::]:8080->80/tcp, 443/tcp" to
// "8080→80/tcp": each published port once, and none that stay inside.
func publishedPorts(s string) []string {
	var ports []string
	for _, p := range strings.Split(s, ", ") {
		outside, inside, ok := strings.Cut(p, "->")
		if !ok {
			continue
		}
		host := outside[:strings.LastIndex(outside, ":")+1]
		short := outside[len(host):] + "→" + inside
		if host == "127.0.0.1:" || host == "[::1]:" {
			short = "localhost:" + short // not reachable from other machines
		}
		if !slices.Contains(ports, short) {
			ports = append(ports, short)
		}
	}
	return ports
}

// notContainers returns the watched names no container has: those are services.
func notContainers(watch []string, containers []Unit) []string {
	return slices.DeleteFunc(slices.Clone(watch), func(name string) bool {
		return slices.ContainsFunc(containers, func(u Unit) bool { return u.Name == name })
	})
}

func parseSystemd(sec map[string]string, watch []string, containers []Unit) []Unit {
	var units []Unit
	services := notContainers(watch, containers)
	// systemctl show answers in the order asked, with a blank line between units.
	if s, ok := sec["watched"]; ok {
		blocks := strings.Split(strings.TrimSpace(s), "\n\n")
		for i, name := range watch {
			if i >= len(blocks) || !slices.Contains(services, name) {
				continue
			}
			units = append(units, systemdUnit(name, blocks[i]))
		}
	}
	for _, line := range strings.Split(sec["failed"], "\n") {
		f := strings.Fields(line)
		if len(f) == 0 {
			continue
		}
		name := strings.TrimSuffix(f[0], ".service")
		if !slices.ContainsFunc(units, func(u Unit) bool { return u.Name == name || u.Name == f[0] }) {
			units = append(units, Unit{Kind: UnitSystemd, Name: name, State: "failed", Trouble: true})
		}
	}
	return units
}

func systemdUnit(name, block string) Unit {
	p := map[string]string{}
	for _, line := range strings.Split(block, "\n") {
		if k, v, ok := strings.Cut(line, "="); ok {
			p[k] = strings.TrimSpace(v)
		}
	}
	u := Unit{Kind: UnitSystemd, Name: name, State: p["ActiveState"], Detail: p["SubState"], Watched: true}
	if p["LoadState"] == "not-found" {
		u.State, u.Detail = "not found", ""
	}
	u.Up = u.State == "active" || u.State == "reloading"
	u.Trouble = u.State == "failed"
	return u
}
