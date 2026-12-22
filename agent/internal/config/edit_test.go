package config

import (
	"errors"
	"path/filepath"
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

func TestEditHosts(t *testing.T) {
	const raw = "# mine\ntoken: \"0123456789abcdef\"\nhosts:\n  # the PC\n  - name: pc\n    mode: local\n    docker: true\n"
	out, err := PutHost([]byte(raw), Host{Name: "server", Mode: ModeSSH, SSH: &SSH{Address: "192.0.2.1:22", User: "me"}})
	if err != nil {
		t.Fatal(err)
	}
	if out, err = PutHost(out, Host{Name: "pc", Mode: ModeLocal, Docker: true, Watch: []string{"web"}}); err != nil {
		t.Fatal(err)
	}
	if out, err = SetListen(out, []string{"0.0.0.0:7780"}); err != nil {
		t.Fatal(err)
	}
	c, err := Parse(out)
	if err != nil || len(c.Hosts) != 2 || c.Hosts[1].SSH.User != "me" || !c.Hosts[0].Docker || c.Hosts[0].Watch[0] != "web" || c.Listen[0] != "0.0.0.0:7780" {
		t.Fatalf("got %s, %v", out, err)
	}
	for _, keep := range []string{"# mine", "# the PC"} {
		if !strings.Contains(string(out), keep) {
			t.Errorf("lost the comment %q", keep)
		}
	}
	if strings.Contains(string(out), "known_hosts") {
		t.Error("wrote a default")
	}
	if _, err := PutHost(out, Host{Name: "bad", Mode: ModeSSH}); err == nil {
		t.Error("accepted a host without an address")
	}
	if out, err = DeleteHost(out, "server"); err != nil || strings.Contains(string(out), "server") {
		t.Errorf("after deleting: %s, %v", out, err)
	}
	if _, err := DeleteHost(out, "server"); !errors.Is(err, ErrNoHost) {
		t.Errorf("err = %v", err)
	}
	if _, err := DeleteHost(out, "pc"); err == nil {
		t.Error("deleted the last host")
	}
}

func TestCreateMissing(t *testing.T) {
	path := filepath.Join(t.TempDir(), "new", "config.yaml")
	if made, err := CreateMissing(path); !made || err != nil {
		t.Fatalf("made %v, %v", made, err)
	}
	c, err := Load(path)
	if err != nil || len(c.Token) != 64 || c.Listen[0] != "127.0.0.1:7780" {
		t.Errorf("config %+v, %v", c, err)
	}
	if made, err := CreateMissing(path); made || err != nil {
		t.Errorf("made it again: %v, %v", made, err)
	}
}
