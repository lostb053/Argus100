// Package cli has the commands of argus-agent. They ask the agent that runs on this
// computer, like its page does.
package cli

import (
	"bufio"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"text/tabwriter"
	"time"

	"golang.org/x/term"

	"github.com/lostb053/Argus100/agent/internal/agent"
	"github.com/lostb053/Argus100/agent/internal/client"
	"github.com/lostb053/Argus100/agent/internal/config"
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

func onOff(s string) (bool, error) {
	switch strings.ToLower(s) {
	case "on":
		return true, nil
	case "off":
		return false, nil
	}
	return false, fmt.Errorf("say on or off, not %q", s)
}

// exists also counts a file this user may not see.
func newID() string {
	b := make([]byte, 5)
	_, _ = rand.Read(b) // never fails
	return hex.EncodeToString(b)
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
