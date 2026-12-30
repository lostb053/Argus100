package main

import (
	"bufio"
	"bytes"
	"log/slog"
	"net/http"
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
	svc, err := a.openServices()
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(api.Handler(a.poller, api.Logs{}, svc, version, time.Now()))
	t.Cleanup(srv.Close)
	client := newClient(a.cfg)
	client.base = srv.URL
	return func(typed string, args ...string) (string, error) {
		var out bytes.Buffer
		c := &cli{c: client, cfg: a.cfg, cfgPath: path, out: &out, in: bufio.NewReader(strings.NewReader(typed))}
		run := map[string]command{"service": (*cli).service, "services": (*cli).services, "host": (*cli).host, "hosts": (*cli).hosts,
			"address": (*cli).address, "keys": (*cli).keys, "pair": (*cli).pair, "backup": (*cli).backup, "check": (*cli).check, "alerts": (*cli).alerts, "checks": (*cli).checks,
			"fixes": (*cli).fixes, "fix": (*cli).fix, "runs": (*cli).runs, "log": (*cli).log, "compose": (*cli).compose, "access": (*cli).access, "pause": (*cli).pause, "resume": (*cli).resume, "dismiss": (*cli).dismiss}[args[0]]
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
		{"", "access", "Nobody but this computer"},
		{"", "access browser", "Code: "},
		{"", "access agent nas", "."},
		{"", "access agent nas", "."},
		{"", "access", "nas (2)"},
		{"", "access rename nas Backup", "is now Backup"},
		{"", "access remove backup", "is out"},
		{"", "access remove backup", "!there is no"},
		{"", "access old maybe", "!on or off"},
		{"", "access old on", "gets in"},
		{"", "access http", "Only this computer"},
		{"", "access http nas", "!nas"},
		{"", "access http 192.0.2.1-9 192.0.2.30", "192.0.2.1-9, 192.0.2.30"},
		{"", "access http none", "Only this computer"},
		{"", "access certificate", "made itself"},
		{"", "access certificate a.pem b.pem", "!no certificate"},
		{"", "pause", "Nothing is paused"},
		{"", "pause tv 2h", "left alone until"},
		{"", "pause tv 30h", "!24 hours"},
		{"", "pause tv soon", "!such as 30m"},
		{"", "pause nobody", "!nobody"},
		{"", "pause", "TV is paused"},
		{"", "resume tv", "looked after again"},
		{"", "dismiss", "nothing to dismiss"},
		{"", "dismiss pc:disk:/x", "!nothing to dismiss"},
		{"", "service edit tv -no-key -name Shows", "Saved"},
		{"", "alerts ntfy off -topic no/pe", "argus-"},
		{"", "alerts ntfy on -topic no/pe", "!a topic has"},
		{"", "alerts ntfy on -topic mine -server https://ntfy.example", "https://ntfy.example/mine"},
		{"nonsense\n", "alerts telegram on", "!BotFather"},
		{"ftp://x\n", "alerts webhook on", "!https://"},
		{"https://hooks.example/secret\n", "alerts webhook on", "a saved address"},
		{"", "alerts pigeon on", "!ntfy, telegram, webhook"},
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

func TestCheckCommands(t *testing.T) {
	run := testAgent(t)
	asks := http.StatusUnauthorized
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(asks) }))
	t.Cleanup(site.Close)
	folder := t.TempDir()
	if err := os.WriteFile(filepath.Join(folder, "monday.zip"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, step := range []struct {
		args []string
		want string // in the output, or in the error after "!"
	}{
		{[]string{"checks"}, "There are no checks"},
		{[]string{"check", "login", "My photos", site.URL}, "login at 127.0.0.1"},
		{[]string{"check", "backup", "Nightly", filepath.Join(folder, "nowhere")}, "!no such folder"},
		{[]string{"check", "backup", "Nightly", folder, "-host", "server"}, "!one of: pc"},
		{[]string{"check", "backup", "Nightly", folder, "-every", "fortnight"}, "!say hour, day"},
		{[]string{"check", "backup", "Nightly", folder}, "every day, last seen monday.zip"},
		{[]string{"check", "backup", "nightly", folder, "-every", "week", "-host", "PC"}, "every week"}, // changed
		{[]string{"checks"}, "behind a login"},
		{[]string{"check", "now", "nobody"}, "!nobody"},
		{[]string{"check", "now"}, "up to date"},
		{[]string{"check", "remove", "NIGHTLY"}, "Removed"},
		{[]string{"check", "login", "My photos"}, "!argus-agent help"},
	} {
		out, err := run("", step.args...)
		want, fails := strings.CutPrefix(step.want, "!")
		if fails && err != nil {
			out = err.Error()
		}
		if fails != (err != nil) || !strings.Contains(out, want) {
			t.Errorf("%q: %q, %v", step.args, out, err)
		}
	}
	asks = http.StatusOK
	if out, err := run("", "check", "now", "my photos"); err != nil || strings.Contains(out, "ightly") {
		t.Errorf("got %q, %v", out, err)
	}
	if out, _ := run("", "check", "now"); !strings.Contains(out, "! is open to everyone, without a login") {
		t.Errorf("got %q", out)
	}
	if _, err := run("", "check", "login", "Other", site.URL); err == nil || !strings.Contains(err.Error(), "nobody asks for a login") {
		t.Errorf("an open address: got %v", err)
	}
}

func TestFixCommands(t *testing.T) {
	run := testAgent(t)
	script := filepath.Join(t.TempDir(), "clear.sh")
	if err := os.WriteFile(script, []byte("rm -rf cache\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, step := range []struct {
		args []string
		want string // in the output, or in the error after "!"
	}{
		{[]string{"fixes"}, "argus-agent fixes on"},
		{[]string{"host", "add", "Server", "192.0.2.1"}, "Saved"},
		{[]string{"service", "add", "Shop", "-type", "generic", "-host", "server", "-port", "81"}, "Saved"},
		{[]string{"fixes", "maybe"}, "!on or off"},
		{[]string{"fix", "Shop"}, "!switched off"},
		{[]string{"fixes", "on"}, "can't run anything on this machine"},
		{[]string{"fixes", "find"}, "HOW IT IS STARTED AGAIN"},
		{[]string{"fix", "shop"}, "!doesn't know how"},
		{[]string{"fix", "nobody"}, "!there is no"},
		{[]string{"fix"}, "!argus-agent help"},
		{[]string{"fix", "shop", "explode"}, "!argus-agent help"},
		{[]string{"runs", "shop"}, "can't run anything on this machine"},
		{[]string{"runs", "shop", "container", "x"}, "!can't run anything on this machine"},
		{[]string{"runs", "shop", "magic", "x"}, "!argus-agent help"},
		{[]string{"runs", "shop", "-restart", "maybe"}, "!on or off"},
		{[]string{"runs", "shop", "-restart", "on"}, "by itself when it stops"},
		{[]string{"runs", "shop", "-by-itself", "later"}, "!restart, fix or off"},
		{[]string{"runs", "shop", "-by-itself", "fix"}, "!has no fix"},
		{[]string{"runs", "shop", "-fix", script, "-fix-name", "Clear it"}, "!can't run a script on this machine"},
		{[]string{"runs", "shop", "-fix-name", "Clear it"}, "!give -fix"},
		{[]string{"runs", "shop", "-fix", script}, "!give -fix"},
		{[]string{"runs", "shop", "-fix", script, "-no-fix"}, "!give -fix"},
		{[]string{"runs", "shop", "-no-fix"}, "!has no fix"},
		{[]string{"fix", "shop", "fix"}, "!has no fix"},
		{[]string{"fix", "shop", "fix", "a", "b"}, "!argus-agent help"},
		{[]string{"runs", "shop", "-log", "shop.log"}, "!not the whole path"},
		{[]string{"runs", "shop", "-log", "/var/log/shop.log", "-log", "/x.log"}, "/x.log"},
		{[]string{"runs", "shop", "-no-logs"}, "by itself when it stops"},
		{[]string{"log", "shop"}, "!no log"},
		{[]string{"compose", "x.yaml", "-host", "server"}, "!can't read files on this machine"},
		{[]string{"fixes", "add", "Clear the cache"}, "!give a name"},
		{[]string{"fixes", "add", "Clear the cache", filepath.Join(t.TempDir(), "none.sh")}, "!none.sh"},
		{[]string{"fixes", "add", "Clear the cache", "-"}, "!write what it should run"},
		{[]string{"fixes", "add", "Clear the cache", script, "-host", "nas"}, "!can't run a script on \"nas\""},
		{[]string{"fixes", "remove", "Clear the cache"}, "!there is no"},
		{[]string{"fixes", "off"}, "starts nothing again"},
	} {
		out, err := run("", step.args...)
		want, fails := strings.CutPrefix(step.want, "!")
		if fails && err != nil {
			out = err.Error()
		}
		if fails != (err != nil) || !strings.Contains(out, want) {
			t.Errorf("%q: %q, %v", step.args, out, err)
		}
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
