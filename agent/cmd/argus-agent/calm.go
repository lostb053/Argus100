package main

import (
	"fmt"
	"strings"
	"time"

	"github.com/lostb053/Argus100/agent/internal/api"
	"github.com/lostb053/Argus100/agent/internal/health"
)

// pause leaves a service or a machine alone for a while.
func (c *cli) pause(args []string) error {
	st, err := c.c.status()
	if err != nil {
		return err
	}
	if len(args) == 0 {
		for _, p := range st.Paused {
			c.say("%s is paused until %s.", p.Name, p.Until.Local().Format("15:04"))
		}
		if len(st.Paused) == 0 {
			c.say("Nothing is paused.")
		}
		return nil
	}
	lasts := time.Hour
	if len(args) == 2 {
		if lasts, err = time.ParseDuration(args[1]); err != nil || lasts < time.Minute {
			return fmt.Errorf("say how long, such as 30m or 2h, not %q", args[1])
		}
	} else if len(args) > 2 {
		return errUsage
	}
	return c.setPause(st, args[0], int(lasts.Minutes()))
}

func (c *cli) resume(args []string) error {
	if len(args) != 1 {
		return errUsage
	}
	st, err := c.c.status()
	if err != nil {
		return err
	}
	return c.setPause(st, args[0], 0)
}

func (c *cli) setPause(st api.Status, name string, minutes int) error {
	key := ""
	for _, h := range st.Hosts {
		if strings.EqualFold(h.Name, name) {
			key, name = "machine:"+h.Name, h.Name
		}
	}
	if key == "" {
		id, err := c.serviceID(name)
		if err != nil {
			return err
		}
		key = "service:" + id
	}
	if err := c.c.do("POST", "/v1/pauses", api.Pausing{Key: key, Minutes: minutes}, nil); err != nil {
		return err
	}
	if minutes == 0 {
		c.say("%s is looked after again.", name)
		return nil
	}
	c.say("%s is left alone until %s: no alerts, and nothing is started by itself.", name, time.Now().Add(time.Duration(minutes)*time.Minute).Format("15:04"))
	return nil
}

// dismiss forgets things that are missing or stopped.
func (c *cli) dismiss(args []string) error {
	st, err := c.c.status()
	if err != nil {
		return err
	}
	var open []health.Problem
	for _, p := range st.Problems {
		if p.Dismiss {
			open = append(open, p)
		}
	}
	if len(args) == 0 {
		for _, p := range open {
			c.say("%s: %s", p.Key, p.Text)
		}
		if len(open) == 0 {
			c.say("There is nothing to dismiss.")
		}
		return nil
	}
	for _, key := range args {
		if err := c.c.do("POST", "/v1/dismiss", map[string]string{"key": key}, nil); err != nil {
			return fmt.Errorf("%s: %w", key, err)
		}
	}
	c.say("Dismissed.")
	return nil
}
