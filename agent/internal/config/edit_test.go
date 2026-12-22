package config

import (
	"strings"
	"testing"
)

func TestForThisComputer(t *testing.T) {
	const saved = "listen: [\"10.9.9.9:7780\"]\ntoken: \"0123456789abcdef\" # old\ndata_dir: /old\nhosts:\n  - {name: pc, mode: local}\n"
	const current = "listen:\n  - \"127.0.0.1:7781\"\ntoken: \"fedcba9876543210\"\nhosts:\n  - {name: here, mode: local}\n"
	out, err := ForThisComputer([]byte(saved), []byte(current))
	if err != nil {
		t.Fatal(err)
	}
	c, err := Parse(out)
	if err != nil {
		t.Fatal(err)
	}
	if c.Listen[0] != "127.0.0.1:7781" || c.DataDir != "" || c.Token != "0123456789abcdef" || c.Hosts[0].Name != "pc" {
		t.Errorf("got %+v", c)
	}
	if !strings.Contains(string(out), "# old") {
		t.Error("comments are gone")
	}
	if _, err := ForThisComputer([]byte("token: short\n"), []byte(current)); err == nil {
		t.Error("accepted a config that does not work")
	}
}
