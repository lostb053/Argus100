// Package cli has the commands of argus-agent. They ask the agent that runs on this
// computer, like its page does.
package cli

import (
	"bufio"
	"cmp"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"golang.org/x/term"

	"github.com/lostb053/Argus100/agent/internal/agent"
	"github.com/lostb053/Argus100/agent/internal/client"
	"github.com/lostb053/Argus100/agent/internal/config"
	"github.com/lostb053/Argus100/agent/internal/pairing"
	"github.com/lostb053/Argus100/agent/internal/services"
)

// The commands do what the page does, for a machine without a screen. They ask
// the running agent, so there is one place that checks and saves changes.

// Usage lists the commands.
const Usage = `Usage: argus-agent [-config FILE] COMMAND

See how things are
  status                              machines, problems and services
  services [-json]                    services with their uptime
  hosts                               machines and their addresses, the first one tried first
  checks                              logins and backups that are looked after

Change them
  service add NAME -type TYPE -host MACHINE [-port N] [-scheme https] [-path /x] [-key]
  service edit NAME [-name NEW] [-type ..] [-host ..] [-port ..] [-scheme ..] [-path ..] [-key] [-no-key]
          [-server-errors up|down]    what an answer such as 502 counts as; down at first
  service remove NAME
  host add NAME ADDRESS[=LABEL]...
  host rename NAME NEW
  host remove NAME
  address add MACHINE ADDRESS[=LABEL] [-priority N]
  address move MACHINE ADDRESS PRIORITY  1 is tried first
  address remove MACHINE ADDRESS
  find [-add]                         look for services at their usual ports
  types                               the kinds of service

Look after what goes wrong without a sound
  check login NAME ADDRESS            tell when it no longer asks for a login
  check backup NAME FOLDER [-host MACHINE] [-every hour|day|week|month|HOURS]
                                      tell when no new file came for too long
  check now [NAME]...                 look right now
  check remove NAME

Keep it quiet for a while
  pause NAME [30m|2h]                 leave a service or a machine alone, for an hour if
                                      not said otherwise: no alerts, no automatic start
  resume NAME                         look after it again
  pause                               what is paused
  dismiss [KEY]...                    forget what is missing or stopped on purpose, or
                                      show what there is

Hear about it, without the app. All of this is off until you set it up
  alerts                              where alerts go
  alerts ntfy on [-topic TOPIC] [-server ADDRESS] [-token]
                                      through ntfy; subscribe to the topic in its app
  alerts telegram on [-chat NUMBER]   through a bot of yours; write to it first
  alerts webhook on [-token]          to an address, such as one of Discord or Slack;
                                      -token asks for a new address
  alerts ntfy|telegram|webhook off|test

Get things going again
  fixes                               what the agent can start again, and how
  fixes on|off                        let it, for you and for paired phones
  fixes find                          find out again how everything runs
  fixes allow [NAME]                  have Windows ask you whether the agent may do
                                      what it can't yet
  fixes add NAME FILE [-host MACHINE] add a custom fix: the script in FILE, or - to type
                                      it. PowerShell on Windows, the shell elsewhere
  fixes remove NAME
  fix NAME [start|stop|restart]       start it again, now, or do just that; or run a
                                      custom fix
  fix NAME fix [TEXT]                 run a custom fix of the service, by its name if
                                      it has several
  runs NAME                           how a service runs, and what else it could be
  runs NAME auto|program FILE|service NAME|container NAME [-options "..."] [-own]
                                      say so yourself
  runs NAME [-by-itself restart|fix|off] [-log FILE]... [-no-logs]
                                      what to do by itself when it stops: start it
                                      again, or run a custom fix, with -fix-name if it
                                      has several; where its logs are
  runs NAME -fix FILE -fix-name TEXT  add a custom fix, or change the one with that
                                      name: the script in FILE, or - to type it
  runs NAME -no-fix [-fix-name TEXT]  remove it
  log NAME [LOG]                      the end of its log
  compose                             the Compose files that are known
  compose FILE [-host MACHINE] [-use] what a Compose file says about the services,
                                      and take that over

Keys and phones
  keys fetch [-user NAME] [-all] [SERVICE...]
                                      read API keys from the services, or only these
  keys share on|off                   let paired phones read the keys
  pair [ADDRESS]...                   show the code to scan in Argus, good for one phone
                                      and ten minutes
  docker [MACHINE on|off]             list a machine's containers

Who has access
  access                              phones, browsers and other agents, when they were
                                      last here, and from where
  access rename NAME NEW
  access remove NAME                  it is out at once
  access browser                      a code to sign in another browser with, which may
                                      then change things too
  access agent NAME                   a token for another agent, or a script, that reads
                                      this one
  access old on|off                   whether what was paired up to version 1.6 still
                                      gets in, with the token they all share
  access http [ADDRESS|RANGE]...      who may connect without encryption, such as
                                      192.168.1.20 or 192.168.1.20-29. This decides who
                                      gets in, but hides nothing from others in the Wi-Fi
  access http none                    nobody but this computer
  access certificate [CERT KEY|own]   the files of a certificate of yours for browsers,
                                      such as from mkcert, or the agent's own again

Look after the agent
  backup FILE.zip                     save everything
  restore FILE.zip                    bring it back
  update                              install the latest version

-key asks for the key, so it doesn't end up in the shell's history. Names can be
given in any case. Without a command the agent itself runs; -help lists its options.
`

// errUsage means the command was not understood.
var errUsage = errors.New("see: argus-agent help")

type cli struct {
	c       *client.Client
	cfg     *config.Config
	cfgPath string
	out     io.Writer
	in      *bufio.Reader
}

type command func(*cli, []string) error

// Run runs one of the commands in Usage.
func Run(cfgPath string, args []string) error {
	if args[0] == "help" {
		fmt.Print(Usage)
		return nil
	}
	if args[0] == "update" {
		return agent.UpdateProgram()
	}
	run, ok := map[string]command{
		"status": (*cli).status, "services": (*cli).services, "hosts": (*cli).hosts, "service": (*cli).service, "host": (*cli).host,
		"address": (*cli).address, "find": (*cli).find, "types": (*cli).types, "keys": (*cli).keys, "pair": (*cli).pair, "docker": (*cli).docker,
		"backup": (*cli).backup, "restore": (*cli).restore, "checks": (*cli).checks, "check": (*cli).check,
		"fixes": (*cli).fixes, "fix": (*cli).fix, "runs": (*cli).runs, "log": (*cli).log, "compose": (*cli).compose,
		"alerts": (*cli).alerts, "access": (*cli).access, "pause": (*cli).pause, "resume": (*cli).resume, "dismiss": (*cli).dismiss,
	}[args[0]]
	if !ok {
		return fmt.Errorf("unknown command %q; %w", args[0], errUsage)
	}
	cfg, err := config.Load(cfgPath)
	if errors.Is(err, os.ErrPermission) {
		return fmt.Errorf("%w; try it with sudo", err)
	}
	if err != nil {
		return err
	}
	return run(&cli{c: client.New(cfg), cfg: cfg, cfgPath: cfgPath, out: os.Stdout, in: bufio.NewReader(os.Stdin)}, args[1:])
}

// parse allows options before, between and after the other arguments.
func parse(fs *flag.FlagSet, args []string) ([]string, error) {
	fs.SetOutput(io.Discard)
	var rest []string
	for {
		if err := fs.Parse(args); err != nil {
			return nil, fmt.Errorf("%w; %w", err, errUsage)
		}
		if fs.NArg() == 0 {
			return rest, nil
		}
		rest, args = append(rest, fs.Arg(0)), fs.Args()[1:]
	}
}

func options(name string) *flag.FlagSet { return flag.NewFlagSet(name, flag.ContinueOnError) }

// action splits "add NAME ..." and checks how many arguments follow.
func action(args []string, atLeast map[string]int) (string, []string, error) {
	if len(args) == 0 {
		return "", nil, errUsage
	}
	n, ok := atLeast[args[0]]
	if !ok {
		return "", nil, fmt.Errorf("unknown action %q; %w", args[0], errUsage)
	}
	if len(args)-1 < n {
		return "", nil, errUsage
	}
	return args[0], args[1:], nil
}

func (c *cli) table(rows [][]string) error {
	w := tabwriter.NewWriter(c.out, 0, 0, 2, ' ', 0)
	for _, r := range rows {
		if _, err := fmt.Fprintln(w, strings.TrimRight(strings.Join(r, "\t"), "\t")); err != nil {
			return err
		}
	}
	return w.Flush()
}

func (c *cli) say(format string, args ...any) { _, _ = fmt.Fprintf(c.out, format+"\n", args...) }

func (c *cli) status(_ []string) error {
	st, err := c.c.Status()
	if err != nil {
		return err
	}
	rows := [][]string{{"MACHINE", "STATE", "CPU", "RAM", "FULLEST DISK", "UP"}}
	for _, h := range st.Hosts {
		row := []string{h.Name, h.Level.String(), "-", "-", "-", "-"}
		if h.CPU != nil {
			row[2] = fmt.Sprintf("%.0f%%", h.CPU.Percent)
		}
		if h.Memory != nil {
			row[3] = fmt.Sprintf("%.0f%%", h.Memory.UsedPercent)
		}
		var top float64
		for _, d := range h.Disks {
			if d.UsedPercent >= top {
				top = d.UsedPercent
				row[4] = fmt.Sprintf("%s %.0f%%", d.Mount, top)
			}
		}
		if h.Host != nil {
			row[5] = (time.Duration(h.Host.UptimeSec) * time.Second).Truncate(time.Minute).String() //nolint:gosec // an uptime fits
			row[5] = strings.TrimSuffix(row[5], "0s")
		}
		rows = append(rows, row)
	}
	if err := c.table(rows); err != nil {
		return err
	}
	l, err := c.c.List()
	if err != nil {
		return err
	}
	up := 0
	for _, s := range l.Services {
		if s.Status != nil && s.Status.Online {
			up++
		}
	}
	c.say("\n%d of %d services are up.", up, len(l.Services))
	for _, p := range st.Problems {
		c.say("! %s", p.Text)
	}
	if len(st.Problems) == 0 {
		c.say("No problems.")
	}
	for _, w := range st.Worth {
		c.say("Worth a look: %s", w)
	}
	for _, p := range st.Paused {
		c.say("%s is paused until %s.", p.Name, p.Until.Local().Format("15:04"))
	}
	if st.Update != "" {
		c.say("Version %s is out: argus-agent update", st.Update)
	}
	return nil
}

func (c *cli) services(args []string) error {
	fs := options("services")
	asJSON := fs.Bool("json", false, "")
	if _, err := parse(fs, args); err != nil {
		return err
	}
	l, err := c.c.List()
	if err != nil {
		return err
	}
	if *asJSON {
		enc := json.NewEncoder(c.out)
		enc.SetIndent("", "  ")
		return enc.Encode(l.Services)
	}
	rows := [][]string{{"SERVICE", "STATE", "MACHINE", "ADDRESS", "KEY", "24H", "30D"}}
	for _, s := range l.Services {
		state, key, day, month := "checking", "", "-", "-"
		if s.Status != nil {
			state = "up"
			if !s.Status.Online {
				state = "DOWN: " + s.Status.Error
			}
		}
		if s.HasKey {
			key = "yes"
		}
		if s.Uptime != nil {
			day, month = share(s.Uptime.Day), share(s.Uptime.Month)
		}
		rows = append(rows, []string{s.Name, state, l.HostName(s.Host), fmt.Sprintf("%s :%d%s", s.Scheme, s.Port, s.Path), key, day, month})
	}
	return c.table(rows)
}

// share rounds down, so 100% means there was no failure at all.
func share(v *float64) string {
	if v == nil {
		return "-"
	}
	return strconv.FormatFloat(float64(int(*v*1000))/10, 'f', -1, 64) + "%"
}

func (c *cli) hosts(_ []string) error {
	l, err := c.c.List()
	if err != nil {
		return err
	}
	rows := [][]string{{"MACHINE", "PRIORITY", "ADDRESS", "LABEL"}}
	for _, h := range l.Hosts {
		name := h.Name
		for i, a := range h.Addresses {
			rows = append(rows, []string{name, strconv.Itoa(i + 1), a.Address, a.Label})
			name = ""
		}
	}
	return c.table(rows)
}

func (c *cli) types(_ []string) error {
	rows := [][]string{{"TYPE", "NAME", "USUAL PORT", "KEY"}}
	for _, t := range services.Types {
		port := "-"
		if t.Port > 0 {
			port = strconv.Itoa(t.Port)
		}
		rows = append(rows, []string{t.ID, t.Label, port, t.KeyHint})
	}
	return c.table(rows)
}

func (c *cli) service(args []string) error {
	what, args, err := action(args, map[string]int{"add": 1, "edit": 1, "remove": 1})
	if err != nil {
		return err
	}
	fs := options("service")
	name, kind, host := fs.String("name", "", ""), fs.String("type", "", ""), fs.String("host", "", "")
	scheme, path, port := fs.String("scheme", "", ""), fs.String("path", "", ""), fs.Int("port", 0, "")
	askKey, noKey := fs.Bool("key", false, ""), fs.Bool("no-key", false, "")
	errorsAre := fs.String("server-errors", "", "")
	rest, err := parse(fs, args)
	if err != nil {
		return err
	}
	if len(rest) != 1 {
		return fmt.Errorf("give one name, in quotes if it has spaces; %w", errUsage)
	}
	l, err := c.c.List()
	if err != nil {
		return err
	}
	var s services.Service
	if what == "add" {
		s = services.Service{ID: newID(), Name: rest[0], Type: cmp.Or(*kind, "generic"), Scheme: "http"}
		if i := slices.IndexFunc(services.Types, func(t services.Type) bool { return t.ID == s.Type }); i >= 0 {
			s.Port, s.Path = services.Types[i].Port, services.Types[i].Path
		}
		if *host == "" && len(l.Hosts) == 1 {
			*host = l.Hosts[0].Name
		}
		if *host == "" {
			return errors.New("say where it runs with -host; see: argus-agent hosts")
		}
	} else {
		found, err := client.ByName(l.Services, rest[0], func(p services.Public) (string, string) { return p.ID, p.Name })
		if err != nil {
			return err
		}
		s = found.Service
	}
	if what == "remove" {
		if err := c.c.Do("DELETE", "/v1/services/"+s.ID, nil, nil); err != nil {
			return err
		}
		c.say("Removed %s.", s.Name)
		return nil
	}
	s.Name, s.Type, s.Scheme, s.Port = cmp.Or(*name, s.Name), cmp.Or(*kind, s.Type), cmp.Or(*scheme, s.Scheme), cmp.Or(*port, s.Port)
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "path" { // may be made empty
			s.Path = *path
		}
	})
	if *host != "" {
		h, err := l.Host(*host)
		if err != nil {
			return err
		}
		s.Host = h.ID
	}
	body := map[string]any{"name": s.Name, "type": s.Type, "host": s.Host, "scheme": s.Scheme, "port": s.Port, "path": s.Path, "keepKey": s.KeepKey, "anyAnswer": s.AnyAnswer}
	switch *errorsAre {
	case "":
	case "up", "down":
		body["anyAnswer"] = *errorsAre == "up"
	default:
		return fmt.Errorf("say up or down after -server-errors, not %q", *errorsAre)
	}
	switch {
	case *noKey:
		body["apiKey"] = ""
	case *askKey:
		if body["apiKey"], err = c.secret("Key: "); err != nil {
			return err
		}
	}
	if err := c.c.Do("PUT", "/v1/services/"+s.ID, body, nil); err != nil {
		return err
	}
	c.say("Saved %s.", s.Name)
	return nil
}

func (c *cli) host(args []string) error {
	what, args, err := action(args, map[string]int{"add": 2, "rename": 2, "remove": 1})
	if err != nil {
		return err
	}
	if what == "add" {
		h := services.Host{ID: newID(), Name: args[0]}
		for i, a := range args[1:] {
			h.Addresses = append(h.Addresses, address(a, i+1))
		}
		return c.saveHost(h)
	}
	l, err := c.c.List()
	if err != nil {
		return err
	}
	h, err := l.Host(args[0])
	if err != nil {
		return err
	}
	if what == "rename" {
		h.Name = args[1]
		return c.saveHost(h)
	}
	if err := c.c.Do("DELETE", "/v1/hosts/"+h.ID, nil, nil); err != nil {
		return err
	}
	c.say("Removed %s.", h.Name)
	return nil
}

func address(s string, priority int) services.Address {
	a, label, _ := strings.Cut(s, "=")
	return services.Address{Address: a, Label: label, Priority: priority}
}

func (c *cli) saveHost(h services.Host) error {
	if err := c.c.Do("PUT", "/v1/hosts/"+h.ID, h, nil); err != nil {
		return err
	}
	c.say("Saved %s.", h.Name)
	return nil
}

func (c *cli) address(args []string) error {
	what, args, err := action(args, map[string]int{"add": 2, "move": 3, "remove": 2})
	if err != nil {
		return err
	}
	fs := options("address")
	priority := fs.Int("priority", 0, "")
	rest, err := parse(fs, args)
	if err != nil {
		return err
	}
	if len(rest) < 2 {
		return errUsage
	}
	l, err := c.c.List()
	if err != nil {
		return err
	}
	h, err := l.Host(rest[0])
	if err != nil {
		return err
	}
	moved := address(rest[1], 0)
	if what != "add" {
		i := slices.IndexFunc(h.Addresses, func(a services.Address) bool { return strings.EqualFold(a.Address, moved.Address) })
		if i < 0 {
			return fmt.Errorf("%s has no address %s", h.Name, moved.Address)
		}
		moved = h.Addresses[i]
		h.Addresses = slices.Delete(h.Addresses, i, i+1)
	}
	if what == "move" {
		if len(rest) != 3 {
			return errUsage
		}
		if *priority, err = strconv.Atoi(rest[2]); err != nil || *priority < 1 {
			return errors.New("the priority is a number from 1, which is tried first")
		}
	}
	if what != "remove" {
		at := len(h.Addresses)
		if *priority > 0 {
			at = min(*priority-1, at)
		}
		h.Addresses = slices.Insert(h.Addresses, at, moved)
	}
	for i := range h.Addresses {
		h.Addresses[i].Priority = i + 1
	}
	return c.saveHost(h)
}

func (c *cli) find(args []string) error {
	fs := options("find")
	add := fs.Bool("add", false, "")
	if _, err := parse(fs, args); err != nil {
		return err
	}
	l, err := c.c.List()
	if err != nil {
		return err
	}
	var found struct{ Services []services.Service }
	if err := c.c.Do("POST", "/v1/services/discover", nil, &found); err != nil {
		return err
	}
	if len(found.Services) == 0 {
		c.say("Nothing new was found.")
		return nil
	}
	rows := [][]string{{"NAME", "TYPE", "MACHINE", "PORT"}}
	for _, s := range found.Services {
		rows = append(rows, []string{s.Name, s.Type, l.HostName(s.Host), strconv.Itoa(s.Port)})
		if *add {
			if err := c.c.Do("PUT", "/v1/services/"+s.ID, s, nil); err != nil {
				return fmt.Errorf("%s: %w", s.Name, err)
			}
		}
	}
	if err := c.table(rows); err != nil {
		return err
	}
	if *add {
		c.say("\nAdded.")
	} else {
		c.say("\nThe names are guesses from the port. Add them all with: argus-agent find -add")
	}
	return nil
}

func onOff(s string) (bool, error) {
	switch strings.ToLower(s) {
	case "on":
		return true, nil
	case "off":
		return false, nil
	}
	return false, fmt.Errorf("say on or off, not %q", s)
}

func (c *cli) keys(args []string) error {
	what, args, err := action(args, map[string]int{"fetch": 0, "share": 1})
	if err != nil {
		return err
	}
	if what == "share" {
		on, err := onOff(args[0])
		if err != nil {
			return err
		}
		if err := c.c.Do("PUT", "/v1/keys/sharing", map[string]bool{"on": on}, nil); err != nil {
			return err
		}
		c.say("Sharing keys with paired phones is %s.", strings.ToLower(args[0]))
		return nil
	}
	fs := options("keys")
	user, all := fs.String("user", "", ""), fs.Bool("all", false, "")
	names, err := parse(fs, args)
	if err != nil {
		return err
	}
	var only []string
	for _, n := range names {
		id, err := c.serviceID(n)
		if err != nil {
			return err
		}
		only = append(only, id)
	}
	password := ""
	if *user != "" {
		if password, err = c.secret("Password for the services: "); err != nil {
			return err
		}
	}
	var res struct{ Results []services.KeyResult }
	if err := c.c.Do("POST", "/v1/keys/fetch", map[string]any{"user": *user, "password": password, "onlyMissing": !*all && only == nil, "services": only}, &res); err != nil {
		return err
	}
	if len(res.Results) == 0 {
		c.say("Every service that has a key already has it saved.")
		return nil
	}
	rows := make([][]string, len(res.Results))
	for i, r := range res.Results {
		rows[i] = []string{r.Name, r.Message}
	}
	return c.table(rows)
}

func (c *cli) docker(args []string) error {
	var state struct {
		Hosts []struct {
			Name, Error string
			On          bool
		}
	}
	switch len(args) {
	case 0:
		if err := c.c.Do("GET", "/v1/docker", nil, &state); err != nil {
			return err
		}
	case 2:
		on, err := onOff(args[1])
		if err != nil {
			return err
		}
		if err := c.c.Do("PUT", "/v1/docker/"+args[0], map[string]bool{"on": on}, &state); err != nil {
			return err
		}
	default:
		return errUsage
	}
	rows := [][]string{{"MACHINE", "CONTAINERS"}}
	for _, h := range state.Hosts {
		text := "off"
		if h.On {
			text = strings.TrimSpace("on " + h.Error)
		}
		rows = append(rows, []string{h.Name, text})
	}
	return c.table(rows)
}

func (c *cli) pair(args []string) error {
	if len(args) == 0 {
		var known struct{ Addresses []pairing.Address }
		if err := c.c.Do("GET", "/v1/pairing", nil, &known); err != nil {
			return err
		}
		for _, a := range known.Addresses {
			args = append(args, a.Address)
		}
		if len(args) == 0 {
			return errors.New("the agent only listens on this computer; add its LAN address to listen in " + c.cfgPath)
		}
	}
	var code struct {
		Link  string
		Until time.Time
	}
	if err := c.c.Do("POST", "/v1/pairing", map[string]any{"addresses": args}, &code); err != nil {
		return err
	}
	art, err := pairing.Text(code.Link)
	if err != nil {
		return err
	}
	c.say("%s\nIn Argus: Settings, Scan agent code. It lets one phone in, until %s.\nIt covers %s.", art, code.Until.Local().Format("15:04"), strings.Join(args, ", "))
	return nil
}

func (c *cli) backup(args []string) error {
	if len(args) != 1 {
		return errUsage
	}
	if _, err := os.Stat(args[0]); err == nil {
		return fmt.Errorf("%s already exists", args[0])
	}
	password, err := c.secret("Choose a password for the keys in it: ")
	if err != nil {
		return err
	}
	if term.IsTerminal(int(os.Stdin.Fd())) { //nolint:gosec // a file descriptor fits
		again, err := c.secret("Once more: ")
		if err != nil {
			return err
		}
		if again != password {
			return errors.New("the passwords differ")
		}
	}
	n, err := c.c.Download("/v1/backup", map[string]string{"password": password}, args[0])
	if err != nil {
		return err
	}
	c.say("Saved %s (%d KB). Without the password the keys in it are lost, so keep both.", args[0], (n+1023)/1024)
	return nil
}

func (c *cli) restore(args []string) error {
	if len(args) != 1 {
		return errUsage
	}
	f, err := os.Open(args[0])
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	password, err := c.secret("The backup's password: ")
	if err != nil {
		return err
	}
	before, err := c.c.Status()
	if err != nil {
		return err
	}
	if err := c.c.Upload("/v1/restore", f, password); err != nil {
		return err
	}
	c.say("The backup is fine. Restarting the agent with it…")
	if err := c.waitForRestart(before.Agent.StartedAt); err != nil {
		return err
	}
	dir := c.cfg.Folder(c.cfgPath)
	c.say("Restored. What was there before is in %s.", filepath.Join(dir, "before-restore"))
	if left := filepath.Join(dir, "config-from-backup.yaml"); config.Exists(left) {
		c.say("The agent may not change %s here. To use the one from the backup:\n  sudo cp %s %s && sudo systemctl restart argus-agent", c.cfgPath, left, c.cfgPath)
	}
	return nil
}

// exists also counts a file this user may not see.
func newID() string {
	b := make([]byte, 5)
	_, _ = rand.Read(b) // never fails
	return hex.EncodeToString(b)
}

func (c *cli) waitForRestart(before time.Time) error {
	for range 60 {
		time.Sleep(time.Second)
		// The restored config can have another token.
		if cfg, err := config.Load(c.cfgPath); err == nil {
			c.c = client.New(cfg)
		}
		if st, err := c.c.Status(); err == nil && st.Agent.StartedAt.After(before) {
			return nil
		}
	}
	return errors.New("the agent has not come back yet; see its log")
}

// secret asks without showing what is typed. From a pipe it reads one line.
func (c *cli) secret(prompt string) (string, error) {
	fd := int(os.Stdin.Fd()) //nolint:gosec // a file descriptor fits
	if term.IsTerminal(fd) {
		_, _ = fmt.Fprint(os.Stderr, prompt)
		b, err := term.ReadPassword(fd)
		_, _ = fmt.Fprintln(os.Stderr)
		return string(b), err
	}
	line, err := c.in.ReadString('\n')
	if errors.Is(err, io.EOF) && line != "" {
		err = nil
	}
	return strings.TrimRight(line, "\r\n"), err
}
