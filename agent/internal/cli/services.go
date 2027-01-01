package cli

import (
	"cmp"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/lostb053/Argus100/agent/internal/client"
	"github.com/lostb053/Argus100/agent/internal/services"
)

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

// hostID finds a host by its name or ID. One that isn't there may be a machine that
// the agent reads, and then the agent knows its addresses.
func hostID(l client.Catalog, name string) (string, error) {
	if !slices.ContainsFunc(l.Hosts, func(h services.Host) bool { return h.ID == name || strings.EqualFold(h.Name, name) }) {
		return services.MachinePrefix + name, nil
	}
	h, err := l.Host(name)
	return h.ID, err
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
		if s.Host, err = hostID(l, *host); err != nil {
			return err
		}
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
