package cli

import (
	"errors"
	"strings"
	"time"

	"github.com/lostb053/Argus100/agent/internal/pairing"
	"github.com/lostb053/Argus100/agent/internal/services"
)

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
	c.say("%s\nIn Argus: Settings, Connect an Argus Agent. It lets one phone in, until %s.\nIt covers %s.", art, code.Until.Local().Format("15:04"), strings.Join(args, ", "))
	return nil
}
