package collect

import (
	"context"
	"errors"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

// WayProgram is the kind of a program that nothing looks after, next to the
// kinds of units.
const WayProgram = "program"

// Way is how something runs, and so how it can be started again.
type Way struct {
	Kind string `json:"kind"`
	// Name is that of the container or service, or a program's file.
	Name string `json:"name"`
	// Own marks a systemd service of the user the agent is or logs in as.
	Own bool `json:"own,omitempty"`
	// Denied means that the agent may not start it.
	Denied bool `json:"denied,omitempty"`

	// The rest is for programs only.

	Path string `json:"path,omitempty"`
	// Line is the whole command line, and Dir the folder it runs in.
	Line string `json:"line,omitempty"`
	Dir  string `json:"dir,omitempty"`
	// Port is where it was found.
	Port int `json:"port,omitempty"`
}

// Served is a port that something listens on.
type Served struct {
	Port int
	// Names are what it may be called. They tell it from other services of the
	// same user where the agent may not see who listens.
	Names []string
}

// Starter is implemented by collectors that can find out how things run on
// their machine and start them again.
type Starter interface {
	// Ways finds what is behind each port, and whether the named system services
	// may be started. What it can't tell is missing. A container is named by its ID.
	Ways(ctx context.Context, ports []Served, units []string) (byPort map[int]Way, byUnit map[string]Way, err error)
	// Start starts it again, and stops it first if it still runs. A program that
	// still runs is left alone: that is ErrRuns.
	Start(ctx context.Context, w Way) error
	// Allow returns what someone who may do so has to run there once, so that the
	// agent may restart these system services.
	Allow(ctx context.Context, services []string) (string, error)
}

var (
	// ErrRuns means that a program still runs, whatever it is doing.
	ErrRuns = errors.New("it still runs, and Argus doesn't end programs")
	// errWay means that a way is not one of this machine.
	errWay = errors.New("there is no way to start this")
)

// safeName is what containers and services can be called. None looks like an option.
var safeName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.@:\\-]*$`)

// linuxWaysScript prints who listens where, which service each process belongs
// to, and what sudo allows without a password. Any user may see most of that.
const linuxWaysScript = `export LC_ALL=C
echo '@@id'; id -u
echo '@@listen'; awk '$4 == "0A" { print $2, $8 }' /proc/net/tcp /proc/net/tcp6 2>/dev/null
echo '@@own'; ss -Hltnp 2>/dev/null
echo '@@users'; stat -c '%u %n' /proc/[0-9]* 2>/dev/null
echo '@@groups'; grep -H 'service\|docker' /proc/[0-9]*/cgroup 2>/dev/null
echo '@@sudo'; [ "$(id -u)" = 0 ] || sudo -n -l 2>/dev/null
echo '@@end'
`

// linuxStartScript restarts a container or service. What goes wrong is printed.
func linuxStartScript(w Way) (string, error) {
	if !safeName.MatchString(w.Name) {
		return "", errWay
	}
	switch {
	case w.Kind == UnitDocker:
		return "exec timeout 90 docker restart " + quote(w.Name) + " 2>&1", nil
	case w.Kind == UnitSystemd && w.Own:
		return `export XDG_RUNTIME_DIR="${XDG_RUNTIME_DIR:-/run/user/$(id -u)}"; exec timeout 90 systemctl --user restart ` + quote(w.Name) + " 2>&1", nil
	case w.Kind == UnitSystemd:
		return `[ "$(id -u)" = 0 ] && sudo= || sudo='sudo -n'; exec timeout 90 $sudo systemctl restart ` + quote(w.Name) + " 2>&1", nil
	}
	return "", errWay
}

// startError says why starting failed, in the words of who refused.
func startError(out string, err error) error {
	if err == nil {
		return nil
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if last := strings.TrimSpace(lines[len(lines)-1]); last != "" {
		return errors.New(last)
	}
	return err
}

// linuxFacts is what linuxWaysScript printed.
type linuxFacts struct {
	uid string
	// listeners has the user behind each port, and pids the process if it may be seen.
	listeners map[int]string
	pids      map[int]string
	users     map[string]string // of each process
	services  map[string]Way    // likewise
	sudo      []sudoRule
}

var ssProcess = regexp.MustCompile(`pid=(\d+)`)

func parseLinuxFacts(out string) (*linuxFacts, error) {
	sec, err := splitSections(out)
	if err != nil {
		return nil, err
	}
	f := &linuxFacts{uid: strings.TrimSpace(sec["id"]), listeners: map[int]string{}, pids: map[int]string{}, users: map[string]string{}, services: map[string]Way{}, sudo: parseSudo(sec["sudo"])}
	for _, l := range strings.Split(sec["listen"], "\n") {
		if at, uid, ok := strings.Cut(l, " "); ok {
			if p, err := strconv.ParseInt(at[strings.LastIndex(at, ":")+1:], 16, 32); err == nil {
				f.listeners[int(p)] = uid
			}
		}
	}
	for _, l := range strings.Split(sec["own"], "\n") {
		w := strings.Fields(l)
		m := ssProcess.FindStringSubmatch(l)
		if len(w) < 4 || m == nil {
			continue
		}
		if p, err := strconv.Atoi(w[3][strings.LastIndex(w[3], ":")+1:]); err == nil {
			f.pids[p] = m[1]
		}
	}
	for _, l := range strings.Split(sec["users"], "\n") {
		if uid, dir, ok := strings.Cut(l, " "); ok {
			f.users[path.Base(dir)] = uid
		}
	}
	for _, l := range strings.Split(sec["groups"], "\n") {
		file, group, _ := strings.Cut(l, ":")
		if w, ok := cgroupWay(group); ok {
			f.services[path.Base(path.Dir(file))] = w
		}
	}
	return f, nil
}

var (
	dockerGroup = regexp.MustCompile(`docker[-/]([0-9a-f]{12,})`)
	// notServices only pass things on: restarting one would take others down.
	notServices = []string{"docker.service", "containerd.service"}
)

// cgroupWay reads what a process belongs to from its control group, such as
// "0::/system.slice/jellyfin.service".
func cgroupWay(group string) (Way, bool) {
	if m := dockerGroup.FindStringSubmatch(group); m != nil {
		return Way{Kind: UnitDocker, Name: m[1]}, true
	}
	own := false
	name := ""
	for _, part := range strings.Split(group, "/") {
		switch {
		case strings.HasPrefix(part, "user@"):
			own = true
		case strings.HasSuffix(part, ".service"):
			name = part
		}
	}
	return Way{Kind: UnitSystemd, Name: name, Own: own}, name != "" && safeName.MatchString(name) && !slices.Contains(notServices, name)
}

// way finds what serves a port: the process, if the agent may see it, or else
// the only service of the user it runs as, or the one with a fitting name.
func (f *linuxFacts) way(s Served) (Way, bool) {
	if pid, ok := f.pids[s.Port]; ok {
		w, ok := f.services[pid]
		return f.may(w, f.users[pid]), ok
	}
	uid, ok := f.listeners[s.Port]
	if !ok {
		return Way{}, false
	}
	var found []Way
	for pid, w := range f.services {
		if f.users[pid] == uid && w.Kind == UnitSystemd && !slices.Contains(found, w) {
			found = append(found, w)
		}
	}
	if len(found) == 1 && uid != "0" {
		return f.may(found[0], uid), true
	}
	var fit []Way
	for _, w := range found {
		if slices.ContainsFunc(s.Names, func(n string) bool { return sameName(strings.TrimSuffix(w.Name, ".service"), n) }) {
			fit = append(fit, w)
		}
	}
	if len(fit) == 1 {
		return f.may(fit[0], uid), true
	}
	return Way{}, false
}

// sameName reports whether a service is the one people call name, such as
// "jellyfin-server" and "Jellyfin". A "jellyfin-backup" is not.
func sameName(service, name string) bool {
	service, name = plain(service), plain(name)
	rest, ok := strings.CutPrefix(service, name)
	return ok && name != "" && slices.Contains([]string{"", "server", "web", "daemon", "d"}, rest)
}

// plain leaves only letters and digits: "AdGuard Home" is adguardhome.
func plain(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return unicode.ToLower(r)
		}
		return -1
	}, s)
}

// may works out whether the agent may restart a service of user uid.
func (f *linuxFacts) may(w Way, uid string) Way {
	switch {
	case w.Kind != UnitSystemd || f.uid == "0":
	case w.Own:
		w.Denied = uid != f.uid
	default:
		w.Denied = true
		for _, name := range []string{w.Name, strings.TrimSuffix(w.Name, ".service")} {
			if w.Denied && allowed(f.sudo, "restart "+name) {
				w.Name, w.Denied = name, false
			}
		}
	}
	return w
}

func (f *linuxFacts) ways(ports []Served, units []string) (map[int]Way, map[string]Way) {
	byPort, byUnit := map[int]Way{}, map[string]Way{}
	for _, s := range ports {
		if w, ok := f.way(s); ok {
			byPort[s.Port] = w
		}
	}
	for _, u := range units {
		if safeName.MatchString(u) {
			byUnit[u] = f.may(Way{Kind: UnitSystemd, Name: u}, "")
		}
	}
	return byPort, byUnit
}

// sudoRule is one command that sudo lets the user run as root.
type sudoRule struct {
	command string
	free    bool // without a password
	never   bool
}

var (
	sudoLine = regexp.MustCompile(`^\s+\(([^)]*)\)\s*(.*)$`)
	sudoTag  = regexp.MustCompile(`^([A-Z_]+):\s*`)
)

// parseSudo reads the commands that `sudo -l` lists, in their order.
func parseSudo(out string) []sudoRule {
	var entries [][2]string // for whom, and what
	for _, l := range strings.Split(out, "\n") {
		if m := sudoLine.FindStringSubmatch(l); m != nil {
			entries = append(entries, [2]string{m[1], m[2]})
		} else if n := len(entries); n > 0 && strings.HasPrefix(l, "        ") {
			entries[n-1][1] += " " + strings.TrimSpace(l) // a long line goes on
		}
	}
	var rules []sudoRule
	for _, e := range entries {
		if user, _, _ := strings.Cut(e[0], ":"); !slices.Contains([]string{"root", "ALL"}, strings.TrimSpace(user)) {
			continue
		}
		free := false
		for _, c := range splitUnescaped(e[1], ',') {
			c = strings.TrimSpace(c)
			for m := sudoTag.FindStringSubmatch(c); m != nil; m = sudoTag.FindStringSubmatch(c) {
				if m[1] == "NOPASSWD" || m[1] == "PASSWD" {
					free = m[1] == "NOPASSWD"
				}
				c = c[len(m[0]):]
			}
			command, never := strings.CutPrefix(c, "!")
			rules = append(rules, sudoRule{strings.TrimSpace(command), free, never})
		}
	}
	return rules
}

// splitUnescaped splits s at sep, unless a backslash is before it.
func splitUnescaped(s string, sep byte) []string {
	var out []string
	start := 0
	for i := range len(s) {
		if s[i] == sep && (i == 0 || s[i-1] != '\\') {
			out = append(out, s[start:i])
			start = i + 1
		}
	}
	return append(out, s[start:])
}

// allowed reports whether systemctl may be run with args without a password. As
// for sudo, the last rule that fits counts.
func allowed(rules []sudoRule, args string) bool {
	ok := false
	for _, r := range rules {
		program, want, given := strings.Cut(r.command, " ")
		fits := r.command == "ALL" || path.Base(program) == "systemctl" && (!given || sudoArgs(want).MatchString(args))
		if fits {
			ok = r.free && !r.never
		}
	}
	return ok
}

var never = regexp.MustCompile(`$.^`)

// sudoArgs turns the arguments of a rule into a pattern. They are one already,
// or may have * and ? in them.
func sudoArgs(s string) *regexp.Regexp {
	if !strings.HasPrefix(s, "^") || !strings.HasSuffix(s, "$") {
		s = strings.NewReplacer(`\,`, `,`, `\:`, `:`, `\=`, `=`, `\\`, `\`).Replace(s)
		s = "^" + strings.NewReplacer(`\*`, `.*`, `\?`, `.`).Replace(regexp.QuoteMeta(s)) + "$"
	}
	re, err := regexp.Compile(s)
	if err != nil {
		return never
	}
	return re
}

// linuxAllowScript says who would run systemctl, and where it is.
const linuxAllowScript = `id -un; command -v systemctl`

// allowCommand gives sudo a rule that lets the user of linuxAllowScript restart
// and stop these services, and nothing else. It has a file of its own, as the rule for
// drive health has one, and counts only once visudo finds no mistake in it.
func allowCommand(out string, services []string) (string, error) {
	user, systemctl, ok := strings.Cut(strings.TrimSpace(out), "\n")
	if !ok || len(services) == 0 {
		return "", errWay
	}
	escape := strings.NewReplacer(`\`, `\\`, `,`, `\,`, `:`, `\:`, `=`, `\=`)
	var commands []string
	for _, name := range services {
		if !safeName.MatchString(name) {
			return "", errWay
		}
		commands = append(commands, systemctl+" restart "+escape.Replace(name), systemctl+" stop "+escape.Replace(name))
	}
	rule := fmt.Sprintf("%s ALL=(root) NOPASSWD: %s", escape.Replace(user), strings.Join(commands, ", "))
	return "printf '%s\\n' " + quote(rule) + " | sudo sh -c 'f=/etc/sudoers.d/argus-agent-fixes; cat >$f.new && chmod 440 $f.new && visudo -cf $f.new && mv $f.new $f'", nil
}

// Ways implements Starter.
func (s *SSH) Ways(ctx context.Context, ports []Served, units []string) (map[int]Way, map[string]Way, error) {
	out, err := s.aside(ctx, linuxWaysScript)
	if err != nil {
		return nil, nil, err
	}
	f, err := parseLinuxFacts(out)
	if err != nil {
		return nil, nil, err
	}
	byPort, byUnit := f.ways(ports, units)
	return byPort, byUnit, nil
}

// Start implements Starter.
func (s *SSH) Start(ctx context.Context, w Way) error {
	script, err := linuxStartScript(w)
	if err != nil {
		return err
	}
	return startError(s.aside(ctx, script))
}

// Allow implements Starter.
func (s *SSH) Allow(ctx context.Context, services []string) (string, error) {
	out, err := s.aside(ctx, linuxAllowScript)
	if err != nil {
		return "", err
	}
	return allowCommand(out, services)
}

// aside runs a script over a connection of its own, since one that takes long
// would hold up everything else.
func (s *SSH) aside(ctx context.Context, script string) (string, error) {
	a := &SSH{cfg: s.cfg, clientCfg: s.clientCfg}
	defer func() { _ = a.Close() }()
	return a.run(ctx, script)
}
