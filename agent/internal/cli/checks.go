package cli

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/lostb053/Argus100/agent/internal/checks"
	"github.com/lostb053/Argus100/agent/internal/client"
	"github.com/lostb053/Argus100/agent/internal/health"
	"github.com/lostb053/Argus100/agent/internal/watched"
)

// checked is the answer of everything under /v1/checks.
type checked struct {
	Checks   []checks.Public
	Machines []checks.Machine
}

// everies are the names for how often a backup comes, in hours.
var everies = []struct {
	name  string
	hours int
}{{"hour", 1}, {"day", 24}, {"week", 7 * 24}, {"month", 31 * 24}}

func hoursOf(every string) (int, error) {
	for _, e := range everies {
		if strings.EqualFold(every, e.name) {
			return e.hours, nil
		}
	}
	n, err := strconv.Atoi(every)
	if err != nil {
		return 0, fmt.Errorf("say hour, day, week, month or a number of hours, not %q", every)
	}
	return n, nil
}

func everyOf(hours int) string {
	for _, e := range everies {
		if hours == e.hours {
			return e.name
		}
	}
	return fmt.Sprintf("%d hours", hours)
}

// askChecks makes a request and returns the checks as they are then.
func (c *cli) askChecks(method, path string, in any) (checked, error) {
	var l checked
	err := c.c.Do(method, "/v1/checks"+path, in, &l)
	return l, err
}

func (c *cli) checks(_ []string) error {
	l, err := c.askChecks("GET", "", nil)
	if err != nil {
		return err
	}
	return c.showChecks(l)
}

func (c *cli) showChecks(l checked) error {
	if len(l.Checks) == 0 {
		c.say("There are no checks. See: argus-agent help")
		return nil
	}
	rows := [][]string{{"CHECK", "STATE", "WHAT"}}
	for _, k := range l.Checks {
		what := k.URL + ", login at " + k.By
		if k.Kind == watched.KindBackup {
			what = fmt.Sprintf("%s on %s, every %s", k.Path, k.Host, everyOf(k.Hours))
			if k.Newest != nil {
				what += fmt.Sprintf(", last seen %s from %s", k.Newest.Name, k.Newest.Modified.Local().Format(time.DateTime))
			}
		}
		state := k.Note
		if k.Level > health.OK {
			state = "! " + state
		}
		rows = append(rows, []string{k.Name, state, what})
	}
	return c.table(rows)
}

func (c *cli) check(args []string) error {
	what, args, err := action(args, map[string]int{"login": 2, "backup": 2, "now": 0, "remove": 1})
	if err != nil {
		return err
	}
	fs := options("check")
	host, every := fs.String("host", "", ""), fs.String("every", "day", "")
	rest, err := parse(fs, args)
	if err != nil {
		return err
	}
	l, err := c.askChecks("GET", "", nil)
	if err != nil {
		return err
	}
	switch what {
	case "now":
		return c.checkNow(l, rest)
	case "remove":
		found, err := findCheck(l, rest[0])
		if err != nil {
			return err
		}
		if _, err := c.askChecks("DELETE", "/"+found.ID, nil); err != nil {
			return err
		}
		c.say("Removed %s.", found.Name)
		return nil
	}
	if len(rest) != 2 {
		return fmt.Errorf("give a name, in quotes if it has spaces, and what to check; %w", errUsage)
	}
	k := checks.Check{ID: newID(), Kind: what, Name: rest[0]}
	if old, err := findCheck(l, k.Name); err == nil {
		k.ID = old.ID // changed, then
	}
	if what == watched.KindLogin {
		k.URL = rest[1]
	} else {
		k.Path = rest[1]
		if k.Hours, err = hoursOf(*every); err != nil {
			return err
		}
		if k.Host, err = machineOf(l.Machines, *host); err != nil {
			return err
		}
	}
	if l, err = c.askChecks("PUT", "/"+k.ID, k); err != nil {
		return err
	}
	return c.showChecks(l)
}

// checkNow does the checks named, or all.
func (c *cli) checkNow(l checked, names []string) error {
	now := l.Checks
	if len(names) > 0 {
		now = nil
		for _, n := range names {
			k, err := findCheck(l, n)
			if err != nil {
				return err
			}
			now = append(now, k)
		}
	}
	for _, k := range now {
		var err error
		if l, err = c.askChecks("POST", "/"+k.ID+"/look", nil); err != nil {
			return fmt.Errorf("%s: %w", k.Name, err)
		}
	}
	return c.showChecks(l)
}

func findCheck(l checked, name string) (checks.Public, error) {
	return client.ByName(l.Checks, name, func(k checks.Public) (string, string) { return k.ID, k.Name })
}

// machineOf returns the name of a machine as it is written in the config, or that
// of this computer when none was given.
func machineOf(machines []checks.Machine, name string) (string, error) {
	i := slices.IndexFunc(machines, func(m checks.Machine) bool { return strings.EqualFold(m.Name, name) || name == "" && m.Local })
	if i >= 0 {
		return machines[i].Name, nil
	}
	if len(machines) == 0 {
		return "", errors.New("the agent can only look into folders on this computer, or on others over SSH")
	}
	names := make([]string, len(machines))
	for i, m := range machines {
		names[i] = m.Name
	}
	return "", fmt.Errorf("say where the folder is with -host, one of: %s", strings.Join(names, ", "))
}
