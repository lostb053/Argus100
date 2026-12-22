package config

import (
	"strings"
	"testing"
	"time"
)

const valid = `
listen: ["192.168.1.10:7780"]
token: "0123456789abcdef"
hosts:
  - name: pc
    mode: local
  - name: server
    mode: ssh
    ssh:
      address: 192.168.1.20
      user: you
      key: C:/keys/argus_agent
      known_hosts: C:/keys/known_hosts
`

func TestParseValid(t *testing.T) {
	t.Setenv(TokenEnv, "")
	c, err := Parse([]byte(valid))
	if err != nil {
		t.Fatal(err)
	}
	if c.Interval != 30*time.Second || c.Timeout != 20*time.Second {
		t.Errorf("defaults: interval %v timeout %v", c.Interval, c.Timeout)
	}
	if got := c.Hosts[1].SSH.Address; got != "192.168.1.20:22" {
		t.Errorf("address = %q, want port 22 added", got)
	}
}

func TestTokenFromEnv(t *testing.T) {
	t.Setenv(TokenEnv, "from-the-environment-1234")
	c, err := Parse([]byte(strings.Replace(valid, `token: "0123456789abcdef"`, "", 1)))
	if err != nil {
		t.Fatal(err)
	}
	if c.Token != "from-the-environment-1234" {
		t.Errorf("token = %q", c.Token)
	}
}

func TestParseErrors(t *testing.T) {
	t.Setenv(TokenEnv, "")
	cases := map[string]struct{ old, new, want string }{
		"short token":     {`"0123456789abcdef"`, `"short"`, "at least 16"},
		"unknown key":     {"listen:", "lisen:", "not found"},
		"bad mode":        {"mode: local", "mode: remote", "mode must be"},
		"agent missing":   {"mode: local", "mode: agent", "needs agent.url"},
		"agent unused":    {"mode: local", "mode: local\n    agent: {url: \"http://x\", token: y}", "agent settings given"},
		"agent url":       {"mode: local", "mode: agent\n    agent: {url: \"server:7780\", token: y}", "not an http"},
		"both needs ssh":  {"mode: local", "mode: both\n    agent: {url: \"http://server:7780\", token: y}", "needs ssh.address"},
		"watch injection": {"mode: local", "mode: local\n    watch: [\"nginx; rm -rf /\"]", "not a container or service"},
		"watch option":    {"mode: local", "mode: local\n    watch: [\"--help\"]", "not a container or service"},
		"ssh incomplete":  {"user: you", "", "needs ssh.address"},
		"duplicate name":  {"name: pc", "name: server", "duplicate"},
		"bad listen":      {`"192.168.1.10:7780"`, `"192.168.1.10"`, "listen"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := Parse([]byte(strings.Replace(valid, tc.old, tc.new, 1)))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want it to mention %q", err, tc.want)
			}
		})
	}
}
