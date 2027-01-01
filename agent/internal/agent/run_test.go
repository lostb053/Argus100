package agent

import (
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"

	"github.com/lostb053/Argus100/agent/internal/config"
)

func TestPageURL(t *testing.T) {
	cases := map[string]string{
		"192.168.1.10:7780": "http://192.168.1.10:7780/#token=abc%2Fdef",
		"0.0.0.0:7780":      "http://127.0.0.1:7780/#token=abc%2Fdef",
		":7780":             "http://127.0.0.1:7780/#token=abc%2Fdef",
		"[::]:7780":         "http://127.0.0.1:7780/#token=abc%2Fdef",
	}
	for listen, want := range cases {
		got := pageURL(&config.Config{Listen: []string{listen}, Token: "abc/def"})
		if got != want {
			t.Errorf("%s: got %s, want %s", listen, got, want)
		}
	}
}

func TestPageURLSpecialCharacters(t *testing.T) {
	got := pageURL(&config.Config{Listen: []string{"127.0.0.1:7780"}, Token: "a b&c=d#e"})
	if want := "http://127.0.0.1:7780/#token=a%20b%26c%3Dd%23e"; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

func TestCheckConfig(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	path := filepath.Join(t.TempDir(), "config.yaml")
	write := func(s string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	const good = "token: \"0123456789abcdef\"\nhosts:\n  - name: pc\n    mode: local\n"

	write(good)
	if err := checkConfig(path, log); err != nil {
		t.Errorf("valid config refused: %v", err)
	}
	write(good + "lisen: []\n")
	if err := checkConfig(path, log); err == nil {
		t.Error("typo accepted")
	}
	write(good + "  - name: server\n    mode: ssh\n    ssh: {address: 192.0.2.1, user: u, key: missing-key}\n")
	if err := checkConfig(path, log); err == nil {
		t.Error("missing SSH key accepted")
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(path), "argus.db")); err == nil {
		t.Error("a check made a database")
	}
	// A running agent goes on with the other hosts, and says what is wrong.
	a, err := newAgent(path, log, serving)
	if err != nil {
		t.Fatal(err)
	}
	defer a.close()
	if _, err := a.targets[1].Collector.Collect(t.Context()); len(a.targets) != 2 || err == nil {
		t.Errorf("targets %+v, err %v", a.targets, err)
	}
}
