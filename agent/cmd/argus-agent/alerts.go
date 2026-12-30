package main

import (
	"fmt"
	"slices"
	"strings"

	"github.com/lostb053/Argus100/agent/internal/alert"
	"github.com/lostb053/Argus100/agent/internal/api"
)

func (c *cli) alerts(args []string) error {
	var l struct{ Channels []alert.Public }
	if err := c.c.do("GET", "/v1/alerts", nil, &l); err != nil {
		return err
	}
	if len(args) == 0 {
		return c.showAlerts(l.Channels)
	}
	i := slices.IndexFunc(l.Channels, func(p alert.Public) bool { return p.Kind == strings.ToLower(args[0]) })
	if i < 0 {
		return fmt.Errorf("alerts go through %s; %w", strings.Join(alert.Kinds, ", "), errUsage)
	}
	now := l.Channels[i]
	fs := options("alerts")
	server, topic, chat := fs.String("server", now.Server, ""), fs.String("topic", now.Topic, ""), fs.String("chat", now.Chat, "")
	token, noToken := fs.Bool("token", false, ""), fs.Bool("no-token", false, "")
	rest, err := parse(fs, args[1:])
	if err != nil {
		return err
	}
	if len(rest) != 1 {
		return errUsage
	}
	change := api.AlertChange{Channel: now.Channel, NoToken: *noToken}
	change.Server, change.Topic, change.Chat = *server, *topic, *chat
	path := "/v1/alerts/" + now.Kind
	switch rest[0] {
	case "test":
		if !now.On {
			return fmt.Errorf("set it up first: argus-agent alerts %s on", now.Kind)
		}
		var sent struct{ Chat string }
		if err := c.c.do("POST", path+"/test", change, &sent); err != nil {
			return err
		}
		c.say("Sent. It should arrive in a moment.")
		return nil
	case "on":
		change.On = true
		if err := c.askSecrets(now, &change, *token); err != nil {
			return err
		}
	case "off":
		change.On = false
	default:
		return errUsage
	}
	if err := c.c.do("PUT", path, change, &l); err != nil {
		return err
	}
	return c.showAlerts(l.Channels)
}

// askSecrets asks for what should not end up in the shell's history.
func (c *cli) askSecrets(now alert.Public, change *api.AlertChange, newToken bool) (err error) {
	switch {
	case now.Kind == alert.Webhook && (now.URL == "" || newToken):
		change.URL, err = c.secret("Address of the webhook: ")
	case now.Kind == alert.Telegram && !now.HasToken || newToken:
		change.Token, err = c.secret("Token: ")
	}
	return err
}

func (c *cli) showAlerts(all []alert.Public) error {
	rows := [][]string{{"ALERTS", "STATE", "WHERE"}}
	for _, p := range all {
		state, where := "off", ""
		if p.On {
			state = "on"
		}
		if p.Error != "" {
			state += ", but: " + p.Error
		}
		switch {
		case p.Kind == alert.Ntfy:
			where = p.Server + "/" + p.Topic
		case p.Kind == alert.Telegram && p.Chat != "":
			where = "chat " + p.Chat
		case p.Kind == alert.Webhook && p.URL != "":
			where = "a saved address"
		}
		rows = append(rows, []string{p.Kind, state, where})
	}
	return c.table(rows)
}
