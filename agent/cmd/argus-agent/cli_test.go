package main

import (
	"bufio"
	"bytes"
	"log/slog"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lostb053/Argus100/agent/internal/api"
)

// testAgent serves a real agent's API and returns a function that runs commands on it.
func testAgent(t *testing.T) func(typed string, args ...string) (string, error) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.yaml")
	const text = "listen: [\"0.0.0.0:7780\"]\ntoken: \"0123456789abcdef\"\nhosts:\n  - {name: pc, mode: local}\n"
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	a, err := newAgent(path, slog.New(slog.DiscardHandler), serving)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.close)
	srv := httptest.NewServer(api.Handler(a.poller, api.Logs{}, a.openServices(), a.cfg.Token, version, time.Now()))
	t.Cleanup(srv.Close)
	client := newClient(a.cfg)
	client.base = srv.URL
	return func(typed string, args ...string) (string, error) {
		var out bytes.Buffer
		c := &cli{c: client, cfg: a.cfg, cfgPath: path, out: &out, in: bufio.NewReader(strings.NewReader(typed))}
		run := map[string]command{"service": (*cli).service, "services": (*cli).services, "host": (*cli).host, "hosts": (*cli).hosts,
			"address": (*cli).address, "keys": (*cli).keys, "pair": (*cli).pair, "backup": (*cli).backup}[args[0]]
		err := run(c, args[1:])
		return out.String(), err
	}
}

func TestCommands(t *testing.T) {
	run := testAgent(t)
	for _, step := range []struct {
		typed, args string
		want        string // in the output, or in the error after "!"
	}{
		{"", "host add Server 192.0.2.1=LAN 192.0.2.2=VPN", "Saved"},
		{"", "address add server 192.0.2.3 -priority 2", "Saved"},
		{"", "address move server 192.0.2.2 1", "Saved"},
		{"", "address remove server 192.0.2.1", "Saved"},
		{"", "address remove server 192.0.2.9", "!no address"},
		{"", "service add TV -type sonarr", "Saved"}, // the only host, the usual port
		{"secret\n", "service edit tv -key -path /tv", "Saved"},
		{"", "service edit tv -port 0x", "!argus-agent help"},
		{"", "service add X -type nope", "!unknown service type"},
		{"", "service explode TV", "!unknown action"},
		{"", "host remove server", "!still runs on it"},
		{"", "keys share on", "is on"},
		{"", "service edit tv -no-key -name Shows", "Saved"},
		{"short\n", "backup " + filepath.ToSlash(filepath.Join(t.TempDir(), "b.zip")), "!at least 8"},
	} {
		out, err := run(step.typed, strings.Fields(step.args)...)
		want, fails := strings.CutPrefix(step.want, "!")
		if fails && err != nil {
			out = err.Error()
		}
		if fails != (err != nil) || !strings.Contains(out, want) {
			t.Errorf("%s: %q, %v", step.args, out, err)
		}
		if step.typed == "secret\n" {
			if out, _ := run("", "services"); !strings.Contains(out, ":8989/tv") || !strings.Contains(out, "yes") {
				t.Errorf("services = %s", out)
			}
		}
	}
	out, err := run("", "hosts")
	if a, b := strings.Index(out, "192.0.2.2"), strings.Index(out, "192.0.2.3"); err != nil || a < 0 || b < a || strings.Contains(out, "192.0.2.1") {
		t.Errorf("hosts = %s, %v", out, err)
	}
	if out, _ := run("", "services"); !strings.Contains(out, "Shows") || strings.Contains(out, "yes") {
		t.Errorf("services = %s", out)
	}
}

func TestLocalAddress(t *testing.T) {
	for listen, want := range map[string]string{
		"192.168.1.10:7780 127.0.0.1:7781": "127.0.0.1:7781", ":7780": "127.0.0.1:7780", "[::]:7780": "127.0.0.1:7780", "[::1]:7780": "[::1]:7780", "192.168.1.10:7780": "192.168.1.10:7780",
	} {
		if got := localAddress(strings.Fields(listen)); got != want {
			t.Errorf("%s: %s", listen, got)
		}
	}
}

func TestByNameWantsAnIDForDoubles(t *testing.T) {
	names := func(s string) (string, string) { return s, strings.ToLower(s[:1]) }
	if _, err := byName([]string{"A1", "A2"}, "a", names); err == nil || !strings.Contains(err.Error(), "A1, A2") {
		t.Errorf("err = %v", err)
	}
	if got, err := byName([]string{"A1", "A2"}, "A2", names); err != nil || got != "A2" {
		t.Errorf("got %s, %v", got, err)
	}
}
