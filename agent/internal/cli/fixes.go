package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/lostb053/Argus100/agent/internal/client"
	"github.com/lostb053/Argus100/agent/internal/fix"
	"github.com/lostb053/Argus100/agent/internal/watched"
)

// fixes shows what the agent can start again, or lets it.
func (c *cli) fixes(args []string) error {
	var l fix.List
	var err error
	switch {
	case len(args) == 0:
		err = c.c.Do("GET", "/v1/fixes", nil, &l)
	case args[0] == "allow" && len(args) <= 2:
		return c.allow(args[1:])
	case args[0] == "add":
		return c.addFix(args[1:])
	case args[0] == "remove" && len(args) == 2:
		return c.removeFix(args[1])
	case len(args) > 1:
		return errUsage
	case args[0] == "find":
		c.say("Finding out how everything runs. That can take a moment.\n")
		err = c.c.Do("POST", "/v1/fixes/find", nil, &l)
	default:
		on, wrong := onOff(args[0])
		if wrong != nil {
			return wrong
		}
		if on {
			c.say("Finding out how everything runs. That can take a moment.\n")
		}
		err = c.c.Do("PUT", "/v1/fixes", map[string]bool{"on": on}, &l)
	}
	if err != nil {
		return err
	}
	return c.showFixes(l)
}

// allow has Windows ask for an administrator, for one thing or for all services.
func (c *cli) allow(args []string) error {
	key := ""
	if len(args) == 1 {
		var err error
		if key, err = c.whatToFix(args[0]); err != nil {
			return err
		}
	}
	c.say("Windows asks for an administrator now.")
	var out struct{ Text string }
	if err := c.c.Do("POST", "/v1/fixes/allow", map[string]string{"key": key}, &out); err != nil {
		return err
	}
	c.say("%s.", out.Text)
	return nil
}

// addFix adds a fix that is a script, or changes the one with that name.
func (c *cli) addFix(args []string) error {
	fs := options("fixes add")
	host := fs.String("host", "", "")
	rest, err := parse(fs, args)
	if err != nil {
		return err
	}
	if len(rest) != 2 {
		return fmt.Errorf("give a name, in quotes if it has spaces, and the file with the script; %w", errUsage)
	}
	script, err := c.readScript(rest[1])
	if err != nil {
		return err
	}
	var l fix.List
	if err := c.c.Do("GET", "/v1/fixes", nil, &l); err != nil {
		return err
	}
	k := fix.Custom{ID: newID(), Name: rest[0], Host: *host, Script: script}
	if old, err := findCustom(l, k.Name); err == nil {
		k.ID = old.ID // changed, then
		if k.Host == "" {
			k.Host = old.Host
		}
	}
	for _, m := range l.Machines {
		if strings.EqualFold(m, k.Host) {
			k.Host = m
		}
	}
	if err := c.c.Do("PUT", "/v1/fixes/custom/"+k.ID, k, &l); err != nil {
		return err
	}
	c.say("Saved. To run it: argus-agent fix %q", k.Name)
	if !l.On {
		c.say("Fixes are switched off. To allow them, also for phones that are paired: argus-agent fixes on")
	}
	return nil
}

// readScript reads a file, or what is typed for "-".
func (c *cli) readScript(file string) (string, error) {
	read := func() ([]byte, error) { return os.ReadFile(file) } //nolint:gosec // the file the user named
	if file == "-" {
		read = func() ([]byte, error) { return io.ReadAll(c.in) }
	}
	raw, err := read()
	return strings.TrimPrefix(string(raw), "\uFEFF"), err
}

func (c *cli) removeFix(name string) error {
	var l fix.List
	if err := c.c.Do("GET", "/v1/fixes", nil, &l); err != nil {
		return err
	}
	k, err := findCustom(l, name)
	if err != nil {
		return err
	}
	if err := c.c.Do("DELETE", "/v1/fixes/custom/"+k.ID, nil, &l); err != nil {
		return err
	}
	c.say("Removed %s.", k.Name)
	return nil
}

func findCustom(l fix.List, name string) (fix.PublicCustom, error) {
	return client.ByName(l.Custom, name, func(k fix.PublicCustom) (string, string) { return k.ID, k.Name })
}

func (c *cli) showFixes(l fix.List) error {
	if !l.On {
		c.say("The agent starts nothing again. To allow it, also for phones that are paired: argus-agent fixes on")
		return nil
	}
	rows := [][]string{{"WHAT", "WHERE", "HOW IT IS STARTED AGAIN"}}
	for _, f := range l.Fixes {
		how := f.Does
		switch {
		case f.Note != "":
			how = "- " + f.Note
		case f.Denied:
			how = "! " + how + ", but the agent may not"
		}
		rows = append(rows, []string{f.Name, f.Host, how})
	}
	if err := c.table(rows); err != nil {
		return err
	}
	if len(l.Custom) > 0 {
		rows := [][]string{{"YOUR OWN", "WHERE", "WHAT IT RUNS"}}
		for _, k := range l.Custom {
			first, more, _ := strings.Cut(k.Script, "\n")
			if more != "" {
				first += " ..."
			}
			rows = append(rows, []string{k.Name, k.Host, first})
		}
		c.say("")
		if err := c.table(rows); err != nil {
			return err
		}
	}
	for _, a := range l.Allow {
		if a.Ask {
			c.say("\nTo let the agent do the rest on %s: argus-agent fixes allow", a.Host)
			continue
		}
		where := "in a terminal"
		if a.Windows {
			where = "in a terminal as administrator"
		}
		c.say("\nTo let the agent do the rest on %s, run this there once, %s:\n\n%s", a.Host, where, a.Command)
	}
	if slices.ContainsFunc(l.Allow, func(a fix.Allow) bool { return !a.Ask }) {
		c.say("\nThen have it look again: argus-agent fixes find")
	}
	return nil
}

// runOwnFix runs a fix of a service, by its name if there are several.
func (c *cli) runOwnFix(service string, own []string) error {
	if len(own) > 1 {
		return errUsage
	}
	id, err := c.serviceID(service)
	if err != nil {
		return err
	}
	var now fix.Control
	if err := c.c.Do("GET", controlPath(id), nil, &now); err != nil {
		return err
	}
	o, err := ownFix(now, strings.Join(own, ""))
	if err != nil {
		return err
	}
	return c.askFor("service:"+id, fix.DoFix+o.ID)
}

// fix starts one thing again.
func (c *cli) fix(args []string) error {
	if len(args) > 1 && args[1] == "fix" {
		return c.runOwnFix(args[0], args[2:])
	}
	if len(args) < 1 || len(args) > 2 || len(args) == 2 && !slices.Contains([]string{"start", "stop", "restart"}, args[1]) {
		return errUsage
	}
	what := ""
	if len(args) == 2 {
		what = args[1]
	}
	key, err := c.whatToFix(args[0])
	if err != nil {
		return err
	}
	if what != "" && strings.HasPrefix(key, "custom:") {
		return errors.New("a fix of your own can only be run, so leave out what to do")
	}
	return c.askFor(key, what)
}

func (c *cli) askFor(key, what string) error {
	c.say("That can take a minute.")
	var out struct{ Text string }
	if err := c.c.Do("POST", "/v1/fix", map[string]string{"key": key, "do": what}, &out); err != nil {
		return err
	}
	c.say("%s.", out.Text)
	return nil
}

// whatToFix finds something by its name: first among what is watched, then
// among all containers.
func (c *cli) whatToFix(name string) (string, error) {
	var l fix.List
	if err := c.c.Do("GET", "/v1/fixes", nil, &l); err != nil {
		return "", err
	}
	if f, err := client.ByName(l.Fixes, name, func(f fix.Public) (string, string) { return f.Key, f.Name }); err == nil {
		return f.Key, nil
	}
	if k, err := findCustom(l, name); err == nil {
		return k.Key, nil
	}
	st, err := c.c.Status()
	if err != nil {
		return "", err
	}
	e, err := client.ByName(st.Eyes, name, func(e watched.Item) (string, string) { return e.Key, e.Name })
	return e.Key, err
}
