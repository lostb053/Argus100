package cli

import (
	"errors"
	"path/filepath"
	"strings"
	"time"

	"github.com/lostb053/Argus100/agent/internal/access"
	"github.com/lostb053/Argus100/agent/internal/api"
	"github.com/lostb053/Argus100/agent/internal/client"
)

func (c *cli) access(args []string) error {
	if len(args) == 0 {
		return c.whoHasAccess()
	}
	what, args, err := action(args, map[string]int{"rename": 2, "remove": 1, "browser": 0, "agent": 1, "old": 1, "http": 0, "certificate": 0})
	if err != nil {
		return err
	}
	switch what {
	case "rename", "remove":
		return c.changeLogin(what, args)
	case "browser":
		var code struct {
			Code  string
			Until time.Time
			Pages []string
		}
		if err := c.c.Do("POST", "/v1/access/code", nil, &code); err != nil {
			return err
		}
		c.say("Code: %s, good for one browser until %s", code.Code, code.Until.Local().Format("15:04"))
		for _, p := range code.Pages {
			c.say("  %s", p)
		}
		if len(code.Pages) == 0 {
			c.say("The agent only listens on this computer. Other devices need its address in listen, in %s.", c.cfgPath)
		}
		c.say("The browser warns once that it doesn't know the certificate, because the agent made that itself.")
	case "agent":
		var made struct{ Token string }
		if err := c.c.Do("POST", "/v1/access/agent", map[string]string{"name": args[0]}, &made); err != nil {
			return err
		}
		c.say("%s\nThat is the token for %s. It is shown only now, and it can only read.", made.Token, args[0])
	case "old":
		on, err := onOff(args[0])
		if err != nil {
			return err
		}
		if err := c.c.Do("PUT", "/v1/access/shared", map[string]bool{"on": on}, nil); err != nil {
			return err
		}
		if on {
			c.say("What was paired up to version 1.6 gets in.")
		} else {
			c.say("What was paired up to version 1.6 no longer gets in. Pair those phones again.")
		}
	case "http":
		return c.plainAddresses(args)
	case "certificate":
		return c.certificate(args)
	}
	return nil
}

func (c *cli) whoHasAccess() error {
	var a api.Access
	if err := c.c.Do("GET", "/v1/access", nil, &a); err != nil {
		return err
	}
	seen := func(at time.Time, now bool) string {
		switch {
		case now:
			return "connected"
		case at.IsZero():
			return "never"
		}
		return at.Local().Format("2006-01-02 15:04")
	}
	rows := [][]string{{"NAME", "WHAT", "SINCE", "LAST SEEN", "FROM", "MAY"}}
	for _, l := range a.Logins {
		may := "read"
		if l.Manage {
			may = "change things"
		}
		rows = append(rows, []string{l.Name, string(l.Kind), l.Paired.Local().Format("2006-01-02"), seen(l.Seen, l.Now), l.From, may})
	}
	if a.Shared.On {
		rows = append(rows, []string{"Paired before 1.7", "shared token", "-", seen(a.Shared.Seen, a.Shared.Now), a.Shared.From, "read"})
	}
	if len(rows) == 1 {
		c.say("Nobody but this computer.")
		return nil
	}
	if err := c.table(rows); err != nil {
		return err
	}
	for _, l := range a.Logins {
		if len(l.Keyed) > 0 {
			c.say("%s may log in over SSH to: %s", l.Name, strings.Join(l.Keyed, ", "))
		}
		for _, d := range a.Doors {
			if d.Phone == l.ID {
				c.say("%s doesn't let %s in over SSH yet (%s). To do it by hand, add this line to ~/.ssh/authorized_keys there:\n  %s", d.Machine, l.Name, d.Error, d.Line)
			}
		}
	}
	return nil
}

func (c *cli) changeLogin(what string, args []string) error {
	var a api.Access
	if err := c.c.Do("GET", "/v1/access", nil, &a); err != nil {
		return err
	}
	l, err := client.ByName(a.Logins, args[0], func(l access.Public) (string, string) { return l.ID, l.Name })
	if err != nil {
		return err
	}
	if what == "rename" {
		if err := c.c.Do("PUT", "/v1/access/"+l.ID, map[string]string{"name": args[1]}, nil); err != nil {
			return err
		}
		c.say("%s is now %s.", l.Name, args[1])
		return nil
	}
	if err := c.c.Do("DELETE", "/v1/access/"+l.ID, nil, nil); err != nil {
		return err
	}
	c.say("%s is out.", l.Name)
	return nil
}

func (c *cli) plainAddresses(args []string) error {
	var a api.Access
	var err error
	switch {
	case len(args) == 0:
		err = c.c.Do("GET", "/v1/access", nil, &a)
	case len(args) == 1 && args[0] == "none":
		err = c.c.Do("PUT", "/v1/access/plain", map[string][]string{"addresses": {}}, &a)
	default:
		err = c.c.Do("PUT", "/v1/access/plain", map[string][]string{"addresses": args}, &a)
	}
	if err != nil {
		return err
	}
	if len(a.Plain) == 0 {
		c.say("Only this computer may connect without encryption.")
		return nil
	}
	c.say("These may connect without encryption: %s.\nOthers in the same Wi-Fi can read what they send and get.", strings.Join(a.Plain, ", "))
	return nil
}

func (c *cli) certificate(args []string) error {
	var a api.Access
	var err error
	switch {
	case len(args) == 0:
		err = c.c.Do("GET", "/v1/access", nil, &a)
	case len(args) == 1 && args[0] == "own":
		err = c.c.Do("PUT", "/v1/access/certificate", access.Files{}, &a)
	case len(args) == 2:
		for i := range args { // the agent runs in another folder
			if args[i], err = filepath.Abs(args[i]); err != nil {
				return err
			}
		}
		err = c.c.Do("PUT", "/v1/access/certificate", access.Files{Cert: args[0], Key: args[1]}, &a)
	default:
		return errUsage
	}
	switch {
	case err != nil:
		return err
	case a.Certificate.Error != "":
		return errors.New(a.Certificate.Error)
	case a.Certificate.Cert == "":
		c.say("Browsers get the certificate that the agent made itself. Its fingerprint is %s", a.Fingerprint)
	default:
		c.say("Browsers get %s, good until %s.", a.Certificate.Cert, a.Certificate.Until.Local().Format("2006-01-02"))
	}
	return nil
}
