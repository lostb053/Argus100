package collect

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// What can be done with something that runs, or should.
const (
	DoStart   = "start"
	DoStop    = "stop"
	DoRestart = "restart"
)

// Controller is a Starter for what people chose themselves: it can also be
// stopped, and its log read.
type Controller interface {
	Starter
	// Do starts, stops or restarts something. Unlike Start it ends a program
	// that is in the way of that.
	Do(ctx context.Context, w Way, what string) error
	// Runs reports whether it runs, no matter how well.
	Runs(ctx context.Context, w Way) (bool, error)
	// Options lists what may be behind something that goes by these names, and
	// that is found out to run like w. The closest come first.
	Options(ctx context.Context, names []string, w Way) (*Options, error)
	// Log returns the last lines of a log.
	Log(ctx context.Context, l Log) (string, error)

	// Read returns a short text file.
	Read(ctx context.Context, path string) ([]byte, error)
	// LogsIn finds what may be logs, for each of the folders that a container uses.
	LogsIn(ctx context.Context, folders []string) (map[string][]string, error)
	// Composes lists the Compose files that containers were made from.
	Composes(ctx context.Context) ([]string, error)
}

// AdminFlag starts a copy of this program that has an administrator's rights, for
// one thing. After it come the pipe to answer on, who asks, and what to do.
const AdminFlag = "-as-admin"

// Elevator is a Controller that can have somebody at its computer allow more.
type Elevator interface {
	Controller
	// CanAsk reports whether asking makes sense: somebody has to see it.
	CanAsk() bool
	// Let has this user start and stop these system services from now on.
	Let(ctx context.Context, services []string) error
	// TakeOver ends a program that runs with other rights, and starts it again as
	// this user, with the same options in the same folder.
	TakeOver(ctx context.Context, w Way) error
}

// Options is what there is to choose from on a machine.
type Options struct {
	// Kinds are those that can be started there.
	Kinds      []string `json:"kinds"`
	Programs   []Option `json:"programs"`
	Services   []Option `json:"services"`
	Containers []Option `json:"containers"`
	// Logs are files that may be its log.
	Logs []string `json:"logs"`
}

// Option is one program, service or container.
type Option struct {
	Name string `json:"name"`
	// Title is what it calls itself, where that says more.
	Title string `json:"title,omitempty"`
	Path  string `json:"path,omitempty"` // of a program
	Own   bool   `json:"own,omitempty"`  // see Way
	Runs  bool   `json:"runs,omitempty"`
	// Fits means that its name does.
	Fits bool `json:"fits,omitempty"`
}

// Log is where a log comes from.
type Log struct {
	// Kind is the one of a container or service that has its own log, and empty
	// for a file.
	Kind string
	Name string
	Own  bool
	// Path is that of a file. For a folder, or with a * in the last part, it is
	// the newest log there.
	Path string
}

var (
	// ErrUpdating means that a program is being replaced by a newer one.
	ErrUpdating = errors.New("it is updating itself right now")
	// ErrNoLog means that there is no such file.
	ErrNoLog = errors.New("there is no such log")
)

// maxText is more than any Compose file has.
const maxText = 1 << 20

const (
	logLines = "500"
	logBytes = 128 << 10
	// maxOptions is for each kind. Nobody scrolls through more.
	maxOptions = 400
)

// SafeName reports whether a unit of this kind can be called name. Windows allows
// more, but nothing that could be taken for a path.
func SafeName(name, kind string) bool {
	if kind == UnitWindows {
		return name != "" && len(name) <= 256 && !strings.ContainsAny(name, "/\\\x00\n\"")
	}
	return safeName.MatchString(name)
}

// Fits reports whether something called name is what people call one of names.
func Fits(name string, names []string) bool { return closeness(Option{Name: name}, names) <= 1 }

// closeness says how well something fits any of the names: 0 is the name itself.
func closeness(o Option, names []string) int {
	best := far
	for _, n := range names {
		if n = plain(n); n == "" {
			continue
		}
		for _, its := range []string{strings.TrimSuffix(strings.TrimSuffix(o.Name, ".service"), ".exe"), o.Title} {
			if its = plain(its); its == "" {
				continue
			}
			switch {
			case its == n:
				best = 0
			case sameName(its, n):
				best = min(best, 1)
			case strings.HasPrefix(its, n):
				best = min(best, 2)
			case len(n) > 2 && strings.Contains(its, n), len(its) > 3 && strings.Contains(n, its):
				best = min(best, 3)
			}
		}
	}
	return best
}

const far = 9

// sorted puts the closest first, and of those the ones that run.
func sorted(list []Option, names []string) []Option {
	for i := range list {
		list[i].Fits = closeness(list[i], names) < far
	}
	slices.SortStableFunc(list, func(a, b Option) int {
		return cmp.Or(
			closeness(a, names)-closeness(b, names),
			first(a.Runs, b.Runs),
			strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)),
		)
	})
	if list == nil {
		return []Option{}
	}
	return list[:min(len(list), maxOptions)]
}

func first(a, b bool) int {
	switch {
	case a == b:
		return 0
	case a:
		return -1
	}
	return 1
}

// updates reports whether one of the files that run is the updater of a
// program, such as Films.Update.exe for Films.exe.
func updates(files []string, program string) bool {
	name := plain(strings.TrimSuffix(strings.ToLower(program), ".exe"))
	return name != "" && slices.ContainsFunc(files, func(f string) bool {
		rest, ok := strings.CutPrefix(plain(f), name)
		return ok && strings.HasPrefix(rest, "update")
	})
}

var (
	colours = regexp.MustCompile("\x1b\\[[0-9;?]*[A-Za-z]")
	// isLog is what files are called that may be a log.
	isLog = regexp.MustCompile(`(?i)\.(log|txt)$`)
	// rotated is in the name of a log that is one of many.
	rotated = regexp.MustCompile(`\d`)
)

// readable leaves the text of a log, and no more than its end.
func readable(s string) string {
	if len(s) > logBytes {
		s = s[len(s)-logBytes:]
		if _, rest, ok := strings.Cut(s, "\n"); ok {
			s = rest // the line before is only half there
		}
	}
	if !utf8.ValidString(s) {
		s = strings.ToValidUTF8(s, "\uFFFD")
	}
	s = strings.ReplaceAll(colours.ReplaceAllString(s, ""), "\r\n", "\n")
	s = strings.Map(func(r rune) rune {
		if r < ' ' && r != '\n' && r != '\t' || r == 0x7f || r == '\uFEFF' {
			return -1
		}
		return r
	}, s)
	return strings.TrimRight(s, "\n\t ")
}

// linuxControlScript starts, stops or restarts a container or service.
func linuxControlScript(w Way, what string) (string, error) {
	if !slices.Contains([]string{DoStart, DoStop, DoRestart}, what) {
		return "", errWay
	}
	if what == DoStart && w.Kind == UnitSystemd && !w.Own {
		what = DoRestart // which starts it as well, and is what sudo was asked for
	}
	script, err := linuxStartScript(w)
	return strings.Replace(script, " restart ", " "+what+" ", 1), err
}

// linuxRunsScript prints whether something runs.
func linuxRunsScript(w Way) (string, error) {
	if !safeName.MatchString(w.Name) {
		return "", errWay
	}
	switch w.Kind {
	case UnitDocker:
		return "timeout 8 docker inspect -f '{{.State.Running}}' " + quote(w.Name) + " 2>&1", nil
	case UnitSystemd:
		return "export LC_ALL=C\n" + systemctl(w.Own) + "show --no-pager -p ActiveState " + quote(w.Name) + " 2>&1", nil
	}
	return "", errWay
}

// systemctl is that of the system, or of the user.
func systemctl(own bool) string {
	if own {
		return `export XDG_RUNTIME_DIR="${XDG_RUNTIME_DIR:-/run/user/$(id -u)}"; systemctl --user `
	}
	return "systemctl "
}

func parseRuns(out string) (bool, error) {
	switch out = strings.TrimSpace(out); out {
	case "true", "ActiveState=active", "ActiveState=activating", "ActiveState=reloading":
		return true, nil
	case "false", "ActiveState=inactive", "ActiveState=failed", "ActiveState=deactivating":
		return false, nil
	}
	return false, startError(out, errWay)
}

// linuxLogScript prints the end of a log.
func linuxLogScript(l Log) (string, error) {
	switch {
	case l.Kind == "" && path.IsAbs(l.Path):
		return linuxFileScript(l.Path), nil
	case !safeName.MatchString(l.Name):
	case l.Kind == UnitDocker:
		return "timeout 20 docker logs --tail " + logLines + " " + quote(l.Name) + " 2>&1 | " + tail, nil
	case l.Kind == UnitSystemd:
		own := ""
		if l.Own {
			own = "--user -q " // it would explain why it leaves out all others
		}
		return "LC_ALL=C timeout 20 journalctl " + own + "--no-pager -o short-iso -n " + logLines + " -u " + quote(l.Name) + " 2>&1 | " + tail, nil
	}
	return "", ErrNoLog
}

const tail = "tail -c 131072"

// noJournal is what journalctl says when it leaves out the log of a service.
var noJournal = regexp.MustCompile(`^(Hint: You are currently not seeing messages from other users|No journal files were opened due to insufficient permissions)`)

var errNoJournal = errors.New("the agent's login may not read the logs of system services there")

// journalHelp adds to errNoJournal what to run on that machine, and what to do
// then.
func journalHelp(text string, err error, login, then string) (string, error) {
	if errors.Is(err, errNoJournal) && login != "" {
		err = fmt.Errorf("%w. Run this on that machine, then %s:\n\nsudo usermod -aG systemd-journal %s", err, then, quote(login))
	}
	return text, err
}

// linuxFileScript prints the end of a file, or of the newest log of several.
func linuxFileScript(p string) string {
	return "p=" + quote(p) + `
if [ -d "$p" ]; then
  p=$(ls -1t -- "$p" 2>/dev/null | grep -i '\.\(log\|txt\)$' | head -n 1 | sed "s|^|$p/|")
elif [ ! -e "$p" ]; then
  d=$(dirname -- "$p"); n=$(basename -- "$p")
  p=$(find -H "$d" -maxdepth 1 -type f -name "$n" -printf '%T@ %p\n' 2>/dev/null | sort -rn | head -n 1 | cut -d' ' -f2-)
fi
[ -n "$p" ] && [ -e "$p" ] || { echo '@@missing'; exit 0; }
` + tail + ` -- "$p" 2>&1
`
}

func parseLog(out string, err error) (string, error) {
	if err != nil {
		return "", startError(out, err)
	}
	if strings.TrimSpace(out) == "@@missing" {
		return "", ErrNoLog
	}
	if noJournal.MatchString(out) {
		return "", errNoJournal
	}
	return readable(out), nil
}

// linuxOptionsScript lists services, containers and what may be logs.
func linuxOptionsScript(names []string) string {
	const units = "list-units --type=service --all --plain --no-legend --no-pager 2>/dev/null"
	s := `export LC_ALL=C
echo '@@services'; systemctl ` + units + `
echo '@@files'; systemctl list-unit-files --type=service --no-legend --no-pager 2>/dev/null
echo '@@own'; ` + systemctl(true) + units + `
echo '@@containers'; timeout 8 docker ps -a --format '` + dockerFormat + `' 2>/dev/null
echo '@@logs'
for n in`
	for _, n := range spellings(names) {
		s += " " + quote(n)
	}
	return s + `; do
  for d in "/var/log/$n" "/var/lib/$n/log" "/var/lib/$n/logs" "/var/lib/$n/config/logs"; do
    [ -r "$d" ] && [ -d "$d" ] && find -H "$d" -maxdepth 1 -type f \( -name '*.log' -o -name '*.txt' \) -printf '%T@ %p\n' 2>/dev/null
  done
  [ -r "/var/log/$n.log" ] && find -H "/var/log/$n.log" -printf '%T@ %p\n'
done
echo '@@end'
`
}

// spellings are the names as files and folders have them: "The Lounge" may be
// thelounge, the-lounge and so on.
func spellings(names []string) []string {
	var out []string
	add := func(s string) {
		if s != "" && !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	for _, n := range names {
		words := strings.FieldsFunc(n, func(r rune) bool { return plain(string(r)) == "" })
		for _, s := range []string{strings.Join(words, ""), strings.Join(words, "-")} {
			add(s)
			add(strings.ToLower(s))
		}
	}
	return out
}

func parseLinuxOptions(out string, names []string) (*Options, error) {
	sec, err := splitSections(out)
	if err != nil {
		return nil, err
	}
	var services []Option
	seen := map[string]bool{}
	add := func(line string, own bool) {
		w := strings.Fields(line)
		if len(w) == 0 || strings.Contains(w[0], "@.") || !safeName.MatchString(w[0]) || seen[w[0]] && !own {
			return
		}
		o := Option{Name: w[0], Own: own}
		if len(w) > 4 { // name, loaded, active, running, and what it is
			if w[1] == "not-found" {
				return
			}
			o.Runs, o.Title = w[2] == "active", strings.Join(w[4:], " ")
		}
		seen[w[0]] = true
		services = append(services, o)
	}
	for _, l := range strings.Split(sec["services"], "\n") {
		add(l, false)
	}
	for _, l := range strings.Split(sec["files"], "\n") {
		if w := strings.Fields(l); len(w) > 0 {
			add(w[0], false)
		}
	}
	for _, l := range strings.Split(sec["own"], "\n") {
		add(l, true)
	}
	containers, err := containerOptions(sec["containers"])
	if err != nil {
		return nil, err
	}
	return &Options{
		Kinds: []string{UnitSystemd, UnitDocker}, Programs: []Option{}, Services: sorted(services, names), Containers: sorted(containers, names),
		Logs: likelyLogs(strings.Split(strings.TrimSpace(sec["logs"]), "\n"), path.Dir),
	}, nil
}

func containerOptions(ps string) ([]Option, error) {
	units, err := parseDocker(ps, "", nil)
	if err != nil {
		return nil, err
	}
	var out []Option
	for _, u := range units {
		out = append(out, Option{Name: u.Name, Title: u.Image, Runs: u.Up})
	}
	return out, nil
}

const maxLogs = 6

// likelyLogs picks from "time path" lines: the newest first, and the folder
// instead of the many files of one that starts another every day.
func likelyLogs(lines []string, dir func(string) string) []string {
	slices.SortFunc(lines, func(a, b string) int {
		return cmp.Or(cmp.Compare(whole(b), whole(a)), strings.Compare(b, a))
	})
	out, folders := []string{}, []string{}
	plainIn := map[string]bool{}
	for _, l := range lines {
		_, p, ok := strings.Cut(l, " ")
		if !ok {
			continue
		}
		d := dir(p)
		if !rotated.MatchString(strings.TrimPrefix(p, d)) {
			plainIn[d] = true
			out = append(out, p)
		} else if !slices.Contains(folders, d) {
			folders = append(folders, d)
		}
	}
	for _, d := range folders {
		if !plainIn[d] {
			out = append(out, d)
		}
	}
	return slices.Compact(out[:min(len(out), maxLogs)])
}

// whole is the time at the start of a line, in seconds: all of the same length.
func whole(line string) string {
	at, _, _ := strings.Cut(line, " ")
	at, _, _ = strings.Cut(at, ".")
	return at
}

// Do implements Controller.
func (s *SSH) Do(ctx context.Context, w Way, what string) error {
	script, err := linuxControlScript(w, what)
	if err != nil {
		return err
	}
	return startError(s.aside(ctx, script))
}

// Runs implements Controller.
func (s *SSH) Runs(ctx context.Context, w Way) (bool, error) {
	script, err := linuxRunsScript(w)
	if err != nil {
		return false, err
	}
	out, err := s.aside(ctx, script)
	if err != nil {
		return false, startError(out, err)
	}
	return parseRuns(out)
}

// Options implements Controller.
func (s *SSH) Options(ctx context.Context, names []string, _ Way) (*Options, error) {
	out, err := s.aside(ctx, linuxOptionsScript(names))
	if err != nil {
		return nil, err
	}
	return parseLinuxOptions(out, names)
}

// Log implements Controller.
func (s *SSH) Log(ctx context.Context, l Log) (string, error) {
	script, err := linuxLogScript(l)
	if err != nil {
		return "", err
	}
	text, err := parseLog(s.aside(ctx, script))
	return journalHelp(text, err, s.cfg.User, "open the log again") // which logs in anew
}

// linuxReadScript prints a file, if it isn't too long.
func linuxReadScript(p string) string {
	return "p=" + quote(p) + `
[ -f "$p" ] || { echo missing; exit 0; }
[ -r "$p" ] || { echo denied; exit 0; }
echo here; head -c ` + strconv.Itoa(maxText+1) + ` -- "$p"
`
}

func parseRead(out string) ([]byte, error) {
	said, text, _ := strings.Cut(out, "\n")
	switch {
	case said == "denied":
		return nil, ErrDenied
	case said != "here":
		return nil, errNoFile
	case len(text) > maxText:
		return nil, errLongFile
	}
	return []byte(text), nil
}

var (
	errNoFile   = errors.New("there is no such file")
	errLongFile = errors.New("this file is too long")
)

// logFolders are where, in the folder of a container, its logs may be.
var logFolders = []string{"", "log", "logs", "config/logs", "config/log", "data/logs", "data/log"}

// linuxLogsInScript prints each folder, and the logs there after their time.
func linuxLogsInScript(folders []string) string {
	var s strings.Builder
	s.WriteString("export LC_ALL=C\n")
	for i, f := range folders {
		p := quote(f)
		if rest, ok := strings.CutPrefix(f, "~/"); ok {
			p = `"$HOME"/` + quote(rest)
		}
		fmt.Fprintf(&s, "echo '@@%d'; p=%s\n", i, p)
		s.WriteString(`[ -f "$p" ] && find -H "$p" -name '*.log' -printf '%T@ %p\n' 2>/dev/null` + "\n")
		for _, below := range logFolders {
			names := `\( -name '*.log' -o -name '*.txt' \)`
			if below == "" {
				names = "-name '*.log'" // a text may be anything there
			}
			fmt.Fprintf(&s, `d="$p"%s; [ -d "$d" ] && find -H "$d" -maxdepth 1 -type f %s -printf '%%T@ %%p\n' 2>/dev/null`+"\n", strings.TrimSuffix("/"+below, "/"), names)
		}
	}
	s.WriteString("echo '@@end'\n")
	return s.String()
}

func parseLogsIn(out string, folders []string) (map[string][]string, error) {
	sec, err := splitSections(out)
	if err != nil {
		return nil, err
	}
	found := map[string][]string{}
	for i, f := range folders {
		if logs := likelyLogs(strings.Split(sec[strconv.Itoa(i)], "\n"), path.Dir); len(logs) > 0 {
			found[f] = logs
		}
	}
	return found, nil
}

const linuxComposesScript = `timeout 8 docker ps -a --format '{{.Labels}}' 2>/dev/null; exit 0`

var composeLabel = regexp.MustCompile(`com\.docker\.compose\.project\.config_files=([^,\n]+)`)

func parseComposes(labels string) []string {
	out := []string{}
	for _, m := range composeLabel.FindAllStringSubmatch(labels, -1) {
		if p := strings.TrimSpace(m[1]); !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	slices.Sort(out)
	return out
}

// Read implements Controller.
func (s *SSH) Read(ctx context.Context, p string) ([]byte, error) {
	if !path.IsAbs(p) {
		return nil, errNoFile
	}
	out, err := s.aside(ctx, linuxReadScript(p))
	if err != nil {
		return nil, startError(out, err)
	}
	return parseRead(out)
}

// LogsIn implements Controller.
func (s *SSH) LogsIn(ctx context.Context, folders []string) (map[string][]string, error) {
	out, err := s.aside(ctx, linuxLogsInScript(folders))
	if err != nil {
		return nil, err
	}
	return parseLogsIn(out, folders)
}

// Composes implements Controller.
func (s *SSH) Composes(ctx context.Context) ([]string, error) {
	out, err := s.aside(ctx, linuxComposesScript)
	if err != nil {
		return nil, err
	}
	return parseComposes(out), nil
}
