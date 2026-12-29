// Package compose reads what a Docker Compose file says about containers: what
// they are called, at which ports they answer, and which folders they use.
package compose

import (
	"errors"
	"fmt"
	"maps"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// Entry is one service in the file.
type Entry struct {
	Name string
	// Container is what it is called unless it was given another name by hand,
	// and Image what it is made from.
	Container string
	Image     string
	// Ports are those of the host. Behind lists the entries that share its
	// network, so that they may be the ones that answer there.
	Ports  []int
	Behind []string
	// Unlisted means that it may answer at ports that the file doesn't name.
	Unlisted bool
	// Folders are those of the host that it uses, without named volumes.
	Folders []string
}

var (
	// ErrNone means that there is no service in it.
	ErrNone    = errors.New("there are no services in this file")
	errInvalid = errors.New("this is not a Compose file")
)

type file struct {
	Name     string             `yaml:"name"`
	Services map[string]service `yaml:"services"`
}

type service struct {
	Container string    `yaml:"container_name"`
	Image     string    `yaml:"image"`
	Network   string    `yaml:"network_mode"`
	Ports     yaml.Node `yaml:"ports"`
	Volumes   yaml.Node `yaml:"volumes"`
}

// Parse reads the file at where. env is the .env next to it, and may be empty.
func Parse(text, env []byte, where string) ([]Entry, error) {
	var f file
	var root yaml.Node
	if err := yaml.Unmarshal(text, &root); err != nil {
		return nil, fmt.Errorf("%w: %w", errInvalid, err)
	}
	fill(&root, variables(env), map[*yaml.Node]bool{})
	if err := root.Decode(&f); err != nil {
		return nil, fmt.Errorf("%w: %w", errInvalid, err)
	}
	if len(f.Services) == 0 {
		return nil, ErrNone
	}
	folder, _ := split(where)
	if f.Name == "" {
		_, f.Name = split(folder)
	}
	behind := map[string][]string{}
	for _, name := range slices.Sorted(maps.Keys(f.Services)) {
		if in, ok := strings.CutPrefix(f.Services[name].Network, "service:"); ok {
			behind[in] = append(behind[in], name)
		}
	}
	var out []Entry
	for _, name := range slices.Sorted(maps.Keys(f.Services)) {
		s := f.Services[name]
		e := Entry{Name: name, Container: s.Container, Image: s.Image, Ports: ports(s.Ports), Behind: behind[name], Folders: folders(s.Volumes, folder)}
		if e.Container == "" {
			e.Container = project(f.Name) + "-" + name + "-1"
		}
		e.Unlisted = s.Network == "host" || len(e.Ports) == 0 && !strings.HasPrefix(s.Network, "service:")
		out = append(out, e)
	}
	return out, nil
}

var notProject = regexp.MustCompile(`[^a-z0-9_-]`)

// project is what Compose makes of a folder's name.
func project(name string) string {
	return strings.TrimLeft(notProject.ReplaceAllString(strings.ToLower(name), ""), "_-")
}

// variables reads a .env file.
func variables(env []byte) map[string]string {
	out := map[string]string{}
	for _, l := range strings.Split(string(env), "\n") {
		name, v, ok := strings.Cut(strings.TrimPrefix(strings.TrimSpace(l), "export "), "=")
		if !ok || strings.HasPrefix(name, "#") {
			continue
		}
		v = strings.TrimSpace(v)
		if len(v) > 1 && (v[0] == '"' || v[0] == '\'') && v[len(v)-1] == v[0] {
			v = v[1 : len(v)-1]
		} else {
			v, _, _ = strings.Cut(v, " #")
		}
		out[strings.TrimSpace(name)] = strings.TrimSpace(v)
	}
	return out
}

var variable = regexp.MustCompile(`\$\$|\$\{(\w+)(?:(:?[-+?])([^}]*))?\}|\$(\w+)`)

// fill puts the variables in. A node can be in the tree several times.
func fill(n *yaml.Node, vars map[string]string, done map[*yaml.Node]bool) {
	if n == nil || done[n] {
		return
	}
	done[n] = true
	if n.Kind == yaml.ScalarNode && strings.Contains(n.Value, "$") {
		n.Value = variable.ReplaceAllStringFunc(n.Value, func(s string) string {
			if s == "$$" {
				return "$"
			}
			m := variable.FindStringSubmatch(s)
			v, set := vars[m[1]+m[4]]
			if strings.HasPrefix(m[2], ":") {
				set = v != ""
			}
			switch {
			case strings.HasSuffix(m[2], "-") && !set, strings.HasSuffix(m[2], "+") && set:
				return m[3]
			case strings.HasSuffix(m[2], "+"):
				return ""
			}
			return v
		})
	}
	for _, c := range n.Content {
		fill(c, vars, done)
	}
	fill(n.Alias, vars, done)
}

// ports lists the host's: "8080:80", "127.0.0.1:8000-8002:80-82/tcp", or with
// published on a line of its own. "80" alone gets one that nobody knows.
func ports(list yaml.Node) []int {
	var out []int
	for _, n := range list.Content {
		var long struct {
			Published string `yaml:"published"`
			Protocol  string `yaml:"protocol"`
		}
		published := ""
		if n.Kind == yaml.ScalarNode {
			s, protocol, _ := strings.Cut(n.Value, "/")
			parts := strings.Split(s[strings.LastIndex(s, "]")+1:], ":")
			if len(parts) < 2 || protocol == "udp" {
				continue
			}
			published = parts[len(parts)-2]
		} else if n.Decode(&long) == nil && long.Protocol != "udp" {
			published = long.Published
		}
		from, to, many := strings.Cut(published, "-")
		a, err := strconv.Atoi(from)
		if err != nil {
			continue
		}
		b := a
		if many {
			if b, err = strconv.Atoi(to); err != nil {
				continue
			}
		}
		for p := max(a, 1); p <= min(b, 65535); p++ {
			if !slices.Contains(out, p) { // it may be there for two addresses
				out = append(out, p)
			}
		}
	}
	return out
}

// folders lists the host's: "./config:/config:ro", "C:\Films:/films", or with
// source on a line of its own.
func folders(list yaml.Node, dir string) []string {
	var out []string
	for _, n := range list.Content {
		var long struct{ Type, Source string }
		from := ""
		if n.Kind == yaml.ScalarNode {
			from = source(n.Value)
		} else if n.Decode(&long) == nil && long.Type == "bind" {
			from = long.Source
		}
		if from = absolute(from, dir); from != "" && !strings.HasSuffix(from, ".sock") && !slices.Contains(out, from) {
			out = append(out, from)
		}
	}
	return out
}

var drive = regexp.MustCompile(`^[A-Za-z]:[\\/]`)

// source cuts off where a folder ends up. The colon of a drive is not one that
// separates.
func source(volume string) string {
	skip := 0
	if drive.MatchString(volume) {
		skip = 2
	}
	i := strings.Index(volume[skip:], ":")
	if i < 0 {
		return "" // a volume without a name
	}
	return volume[:skip+i]
}

// absolute returns the whole path, or nothing for the name of a volume.
func absolute(p, dir string) string {
	switch {
	case drive.MatchString(p):
		return strings.ReplaceAll(p, "/", `\`)
	case strings.HasPrefix(p, "/"), strings.HasPrefix(p, "~/"):
		return path.Clean(p)
	case !strings.HasPrefix(p, "."):
		return ""
	}
	if !drive.MatchString(dir) {
		return path.Join(dir, p)
	}
	// path.Join knows no drives, and would leave one with too many "..".
	return dir[:2] + strings.ReplaceAll(path.Join("/", strings.ReplaceAll(dir[2:], `\`, "/"), strings.ReplaceAll(p, `\`, "/")), "/", `\`)
}

// split cuts a path of either kind before its last part.
func split(p string) (dir, name string) {
	p = strings.TrimRight(p, `/\`)
	i := strings.LastIndexAny(p, `/\`)
	if i < 0 {
		return "", p
	}
	if i == 0 || i == 2 && drive.MatchString(p) {
		return p[:i+1], p[i+1:]
	}
	return p[:i], p[i+1:]
}

// Beside returns the path of another file in the same folder.
func Beside(where, name string) string {
	return where[:strings.LastIndexAny(where, `/\`)+1] + name
}
