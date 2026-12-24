package main

import (
	"slices"

	"github.com/lostb053/Argus100/agent/internal/eyes"
	"github.com/lostb053/Argus100/agent/internal/fix"
)

// fixes shows what the agent can start again, or lets it.
func (c *cli) fixes(args []string) error {
	var l fix.List
	var err error
	switch {
	case len(args) == 0:
		err = c.c.do("GET", "/v1/fixes", nil, &l)
	case args[0] == "allow" && len(args) <= 2:
		return c.allow(args[1:])
	case len(args) > 1:
		return errUsage
	case args[0] == "find":
		c.say("Finding out how everything runs. That can take a moment.\n")
		err = c.c.do("POST", "/v1/fixes/find", nil, &l)
	default:
		on, wrong := onOff(args[0])
		if wrong != nil {
			return wrong
		}
		if on {
			c.say("Finding out how everything runs. That can take a moment.\n")
		}
		err = c.c.do("PUT", "/v1/fixes", map[string]bool{"on": on}, &l)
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
	if err := c.c.do("POST", "/v1/fixes/allow", map[string]string{"key": key}, &out); err != nil {
		return err
	}
	c.say("%s.", out.Text)
	return nil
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

// fix starts one thing again.
func (c *cli) fix(args []string) error {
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
	var out struct{ Text string }
	c.say("That can take a minute.")
	if err := c.c.do("POST", "/v1/fix", map[string]string{"key": key, "do": what}, &out); err != nil {
		return err
	}
	c.say("%s.", out.Text)
	return nil
}

// whatToFix finds something by its name: first among what is watched, then
// among all containers.
func (c *cli) whatToFix(name string) (string, error) {
	var l fix.List
	if err := c.c.do("GET", "/v1/fixes", nil, &l); err != nil {
		return "", err
	}
	if f, err := byName(l.Fixes, name, func(f fix.Public) (string, string) { return f.Key, f.Name }); err == nil {
		return f.Key, nil
	}
	st, err := c.c.status()
	if err != nil {
		return "", err
	}
	e, err := byName(st.Eyes, name, func(e eyes.Eye) (string, string) { return e.Key, e.Name })
	return e.Key, err
}
