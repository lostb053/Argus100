package cli

import (
	"errors"
	"flag"
	"fmt"
	"net/url"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/lostb053/Argus100/agent/internal/client"
	"github.com/lostb053/Argus100/agent/internal/collect"
	"github.com/lostb053/Argus100/agent/internal/fix"
	"github.com/lostb053/Argus100/agent/internal/services"
)

// several is an option that can be given more than once.
type several []string

func (s *several) String() string     { return strings.Join(*s, ", ") }
func (s *several) Set(v string) error { *s = append(*s, v); return nil }

func (c *cli) serviceID(name string) (string, error) {
	l, err := c.c.List()
	if err != nil {
		return "", err
	}
	s, err := client.ByName(l.Services, name, func(p services.Public) (string, string) { return p.ID, p.Name })
	return s.ID, err
}

func controlPath(id string) string { return "/v1/controls/" + url.PathEscape(id) }

// runs shows or sets how a service runs.
func (c *cli) runs(args []string) error {
	fs := options("runs")
	var logs several
	fs.Var(&logs, "log", "")
	programOptions, own := fs.String("options", "", ""), fs.Bool("own", false, "")
	restart, noLogs := fs.String("restart", "", ""), fs.Bool("no-logs", false, "")
	byItself := fs.String("by-itself", "", "")
	script, scriptName, noFix := fs.String("fix", "", ""), fs.String("fix-name", "", ""), fs.Bool("no-fix", false, "")
	rest, err := parse(fs, args)
	if err != nil {
		return err
	}
	if len(rest) == 0 {
		return errUsage
	}
	id, err := c.serviceID(rest[0])
	if err != nil {
		return err
	}
	var now fix.Control
	if err := c.c.Do("GET", controlPath(id), nil, &now); err != nil {
		return err
	}
	changes := len(rest) > 1
	fs.Visit(func(*flag.Flag) { changes = true })
	if !changes {
		if err := c.showControl(rest[0], now); err != nil || now.Choice.Kind != "" {
			return err
		}
		return c.showOptions(id)
	}
	do, err := whatByItself(*restart, *byItself)
	if err != nil {
		return err
	}
	if err := c.writeFix(id, &now, *script, *scriptName, *noFix, do == fix.AutoFix); err != nil {
		return err
	}
	if do == fix.AutoFix {
		o, err := ownFix(now, *scriptName)
		if err != nil {
			return err
		}
		do += o.ID
	}
	choice := *now.Choice
	if len(rest) > 1 {
		if err := choose(&choice, rest[1:]); err != nil {
			return err
		}
		choice.Own, choice.Options = *own, *programOptions
	}
	if *noLogs {
		choice.Logs = nil
	}
	choice.Logs = append(choice.Logs, logs...)
	if err := c.c.Do("PUT", controlPath(id), choice, &now); err != nil {
		return err
	}
	if do != "" {
		if err := c.c.Do("POST", "/v1/fix", map[string]string{"key": "service:" + id, "do": do}, nil); err != nil {
			return err
		}
		now = fix.Control{}
		if err := c.c.Do("GET", controlPath(id), nil, &now); err != nil {
			return err
		}
	}
	return c.showControl(rest[0], now)
}

// whatByItself reads -by-itself, and -restart, which is what it was called before
// there were fixes.
func whatByItself(restart, byItself string) (string, error) {
	switch byItself {
	case "restart":
		return fix.AutoOn, nil
	case "fix":
		return fix.AutoFix, nil
	case "off":
		return fix.AutoOff, nil
	case "":
	default:
		return "", errors.New("say -by-itself restart, fix or off")
	}
	if restart == "" {
		return "", nil
	}
	on, err := onOff(restart)
	if on {
		return fix.AutoOn, err
	}
	return fix.AutoOff, err
}

// ownFix finds a fix of a service by its name, or the only one without that.
func ownFix(now fix.Control, name string) (fix.PublicOwn, error) {
	switch {
	case len(now.Fixes) == 0:
		return fix.PublicOwn{}, errors.New("this service has no fix; add one with -fix FILE -fix-name TEXT")
	case name == "" && len(now.Fixes) == 1:
		return now.Fixes[0], nil
	case name == "":
		var names []string
		for _, o := range now.Fixes {
			names = append(names, o.Name)
		}
		return fix.PublicOwn{}, fmt.Errorf("this service has several fixes, so say which: %s", strings.Join(names, ", "))
	}
	return client.ByName(now.Fixes, name, func(o fix.PublicOwn) (string, string) { return o.ID, o.Name })
}

// writeFix adds, changes or removes a fix of a service. now is how it is, and then how
// it is after that. With picked, a name alone says which one is run by itself.
func (c *cli) writeFix(id string, now *fix.Control, file, name string, remove, picked bool) error {
	switch {
	case remove && (file != "" || picked), file != "" && name == "", file == "" && name != "" && !remove && !picked:
		return fmt.Errorf("give -fix FILE and -fix-name TEXT, or -no-fix; %w", errUsage)
	case remove:
		o, err := ownFix(*now, name)
		if err != nil {
			return err
		}
		*now = fix.Control{} // what is gone isn't in the answer
		return c.c.Do("DELETE", controlPath(id)+"/fixes/"+o.ID, nil, now)
	case file == "":
		return nil
	}
	script, err := c.readScript(file)
	if err != nil {
		return err
	}
	o := fix.Own{ID: newID(), Name: name, Script: script}
	for _, x := range now.Fixes {
		if strings.EqualFold(x.Name, name) {
			o.ID = x.ID
		}
	}
	*now = fix.Control{}
	return c.c.Do("PUT", controlPath(id)+"/fixes/"+o.ID, o, now)
}

// choose reads "auto", or a kind and what it is.
func choose(to *fix.Choice, args []string) error {
	to.Kind, to.Name, to.Path = "", "", ""
	if len(args) == 1 && args[0] == "auto" {
		return nil
	}
	if len(args) != 2 {
		return errUsage
	}
	switch args[0] {
	case "program":
		to.Kind, to.Path = collect.WayProgram, args[1]
	case "container":
		to.Kind, to.Name = collect.UnitDocker, args[1]
	case "service":
		// Only the agent's own computer can have Windows.
		if to.Kind, to.Name = collect.UnitSystemd, args[1]; runtime.GOOS == "windows" {
			to.Kind = collect.UnitWindows
		}
	default:
		return errUsage
	}
	return nil
}

func (c *cli) showControl(name string, now fix.Control) error {
	switch {
	case now.Does != "":
		c.say("%s on %s: %s", name, now.Host, now.Does)
	default:
		c.say("%s on %s", name, now.Host)
	}
	if now.State != "" {
		c.say("  It is %s", now.State)
	}
	if now.Note != "" {
		c.say("  %s", now.Note)
	}
	switch {
	case now.TakeOver:
		c.say("  To have it end there and start again as you: argus-agent fixes allow %q", name)
	case now.Allow != nil && now.Allow.Ask:
		c.say("  To allow it: argus-agent fixes allow %q", name)
	case now.Allow != nil:
		c.say("  To allow it, run this there once:\n\n%s\n", now.Allow.Command)
	}
	if now.Auto {
		c.say("  It is started by itself when it stops")
	}
	for _, o := range now.Fixes {
		if o.ID == now.AutoFix {
			c.say("  Custom fix: %s, run by itself, once, when it is down", o.Name)
		} else {
			c.say("  Custom fix: %s", o.Name)
		}
	}
	for i, l := range now.Choice.Logs {
		c.say("  Log %d: %s", i+1, l)
	}
	return nil
}

// showOptions lists what fits by its name.
func (c *cli) showOptions(id string) error {
	var o collect.Options
	if err := c.c.Do("GET", controlPath(id)+"/options", nil, &o); err != nil {
		return nil //nolint:nilerr // it was said already why nothing can be done there
	}
	rows := [][]string{{"IT COULD BE", "", ""}}
	for _, l := range []struct {
		kind string
		list []collect.Option
	}{{"program", o.Programs}, {"service", o.Services}, {"container", o.Containers}} {
		for _, x := range l.list {
			if !x.Fits {
				continue
			}
			what := x.Name
			if x.Path != "" {
				what = x.Path
			}
			if x.Own {
				what += " -own"
			}
			rows = append(rows, []string{l.kind, what, x.Title})
		}
	}
	for _, l := range o.Logs {
		rows = append(rows, []string{"-log", l, ""})
	}
	if len(rows) == 1 {
		return nil
	}
	c.say("")
	return c.table(rows)
}

// log shows the end of a log.
func (c *cli) log(args []string) error {
	if len(args) < 1 || len(args) > 2 {
		return errUsage
	}
	id, err := c.serviceID(args[0])
	if err != nil {
		return err
	}
	var now fix.Control
	if err := c.c.Do("GET", controlPath(id), nil, &now); err != nil {
		return err
	}
	if len(now.Logs) == 0 {
		return fmt.Errorf("there is no log yet; say where it is with: argus-agent runs %q -log FILE", args[0])
	}
	log := now.Logs[0]
	if len(args) == 2 {
		if log, err = client.ByName(now.Logs, args[1], func(l fix.LogName) (string, string) { return l.ID, l.Name }); err != nil {
			return err
		}
	}
	var out struct{ Text string }
	if err := c.c.Do("GET", controlPath(id)+"/logs/"+log.ID, nil, &out); err != nil {
		return err
	}
	c.say("%s", out.Text)
	return nil
}

// compose reads a Compose file, and takes over what it says.
func (c *cli) compose(args []string) error {
	fs := options("compose")
	host, use := fs.String("host", "", ""), fs.Bool("use", false, "")
	rest, err := parse(fs, args)
	if err != nil {
		return err
	}
	if len(rest) > 1 {
		return errUsage
	}
	var known fix.Composes
	if err := c.c.Do("GET", "/v1/compose", nil, &known); err != nil {
		return err
	}
	if len(rest) == 0 {
		if len(known.Files) == 0 {
			c.say("No container was made from a Compose file. Give one: argus-agent compose FILE")
			return nil
		}
		rows := [][]string{{"MACHINE", "FILE"}}
		for _, f := range known.Files {
			rows = append(rows, []string{f.Machine, f.Path})
		}
		return c.table(rows)
	}
	file := fix.ComposeFile{Machine: *host, Path: rest[0]}
	for _, m := range known.Machines {
		if m.Local && (file.Machine == "" || file.Machine == m.Name) {
			file.Machine = m.Name
			if file.Path, err = filepath.Abs(file.Path); err != nil {
				return err
			}
		}
	}
	var read fix.Composed
	if err := c.c.Do("POST", "/v1/compose", file, &read); err != nil {
		return err
	}
	names := map[string]string{}
	for _, s := range read.Services {
		names[s.ID] = s.Name
	}
	rows := [][]string{{"IN THE FILE", "CONTAINER", "SERVICE", "LOGS"}}
	matches := []fix.ComposeMatch{}
	for _, r := range read.Rows {
		service := "-"
		if r.Service != "" {
			service = names[r.Service]
			matches = append(matches, fix.ComposeMatch{Entry: r.Entry, Service: r.Service})
		}
		rows = append(rows, []string{r.Entry, r.Container, service, strings.Join(r.Logs, ", ")})
	}
	if err := c.table(rows); err != nil {
		return err
	}
	if !*use {
		c.say("\nTo use that, add -use. What is missing or wrong can be set with: argus-agent runs NAME container CONTAINER")
		return nil
	}
	if len(matches) == 0 {
		return errors.New("nothing in the file is one of the services")
	}
	body := struct {
		fix.ComposeFile
		Matches []fix.ComposeMatch `json:"matches"`
	}{file, matches}
	if err := c.c.Do("PUT", "/v1/compose", body, nil); err != nil {
		return err
	}
	c.say("\nSaved.")
	return nil
}
