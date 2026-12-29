package update

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The test program doubles as the update, which is started with -version.
func TestMain(m *testing.M) {
	if len(os.Args) == 2 && os.Args[1] == "-version" {
		fmt.Println("2.0.0")
		return
	}
	os.Exit(m.Run())
}

func TestNewer(t *testing.T) {
	for _, c := range []struct {
		current, latest string
		want            bool
	}{
		{"1.2.3", "v1.2.4", true}, {"1.9.0", "v1.10.0", true}, {"1.2.3", "v1.2.3", false},
		{"2.0.0", "v1.9.9", false}, {"1.0.0", "nightly", false},
	} {
		if got := newer(c.current, c.latest); got != c.want {
			t.Errorf("newer(%q, %q) = %v", c.current, c.latest, got)
		}
	}
}

func TestUnreleasedBuildsGoByDate(t *testing.T) {
	u := release(t, nil, "")
	u.Version = "a1b2c3d"
	for built, want := range map[string]bool{"2026-04-30T12:00:00Z": true, "2026-05-02T12:00:00Z": false} {
		var err error
		if u.Built, err = time.Parse(time.RFC3339, built); err != nil {
			t.Fatal(err)
		}
		if r, err := u.Check(context.Background()); err != nil || r.Newer != want {
			t.Errorf("built %s: newer = %v, %v", built, r.Newer, err)
		}
	}
}

func TestChangelog(t *testing.T) {
	u := release(t, nil, "")
	c, err := u.Changelog(context.Background())
	if err != nil || c.Current != "1.0.0" || len(c.Releases) != 2 {
		t.Fatalf("%+v, %v", c, err)
	}
	if r := c.Releases[0]; r.Version != "2.0.0" || !r.Newer || r.Notes != "**New**\r\n" || r.Published.Month() != time.May {
		t.Errorf("the new release: %+v", r)
	}
	if r := c.Releases[1]; r.Version != "1.0.0" || r.Newer || r.Notes != "" {
		t.Errorf("the installed release: %+v", r)
	}
	u.releases = u.latest // an object, not a list
	if _, err := u.Changelog(context.Background()); err == nil {
		t.Error("an answer that is no list was accepted")
	}
}

// release serves version 2.0.0 with program under the name "agent".
func release(t *testing.T, program []byte, sum string) *Updater {
	t.Helper()
	mux := http.NewServeMux()
	answer := func(path, body string) {
		mux.HandleFunc("GET "+path, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(body)) })
	}
	answer("/latest", `{"tag_name":"v2.0.0","html_url":"https://github.com/x","published_at":"2026-05-01T12:00:00Z"}`)
	answer("/releases", `[{"tag_name":"v2.0.0","body":"**New**\r\n","published_at":"2026-05-01T12:00:00Z"},
		{"tag_name":"v2.0.0-beta","prerelease":true},{"tag_name":"nightly"},
		{"tag_name":"v1.0.0","body":null,"published_at":"2026-04-01T12:00:00Z"}]`)
	answer("/dl/v2.0.0/agent", string(program))
	pub, private, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKIXPublicKey(pub)
	if err != nil {
		t.Fatal(err)
	}
	sums := sum + "  agent\n"
	answer("/dl/v2.0.0/SHA256SUMS.txt", sums)
	answer("/dl/v2.0.0/SHA256SUMS.txt.sig", string(ed25519.Sign(private, []byte(sums))))
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	exe := filepath.Join(t.TempDir(), "argus-agent.exe")
	if err := os.WriteFile(exe, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	return &Updater{Version: "1.0.0", Asset: "agent", key: pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der}), exe: exe, latest: srv.URL + "/latest", releases: srv.URL + "/releases", downloads: srv.URL + "/dl", client: srv.Client()}
}

func sum(b []byte) string { return fmt.Sprintf("%x", sha256.Sum256(b)) }

func content(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path) //nolint:gosec // a test file
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestApply(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	program := []byte(content(t, self))
	u := release(t, program, sum(program))
	if v, err := u.Apply(context.Background()); err != nil || v != "2.0.0" {
		t.Fatalf("%q, %v", v, err)
	}
	if content(t, u.exe) != string(program) || content(t, u.exe+".old") != "old" {
		t.Error("the programs were not swapped")
	}
	u.CleanUp()
	if _, err := os.Stat(u.exe + ".old"); !errors.Is(err, os.ErrNotExist) {
		t.Error("the old program is still there")
	}
	u.Version = "2.0.0"
	if _, err := u.Apply(context.Background()); !errors.Is(err, ErrCurrent) {
		t.Errorf("updating again: %v", err)
	}
}

func TestApplyKeepsTheOldProgram(t *testing.T) {
	broken := []byte("not a program")
	for name, c := range map[string]struct{ sum, want string }{
		"wrong checksum": {sum([]byte("other")), "checksum is wrong"},
		"no checksum":    {"zz", "no checksum"},
		"does not start": {sum(broken), "does not start"},
	} {
		t.Run(name, func(t *testing.T) {
			u := release(t, broken, c.sum)
			if _, err := u.Apply(context.Background()); err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("got %v, want %q", err, c.want)
			}
			if content(t, u.exe) != "old" {
				t.Error("the program was replaced")
			}
			if left, _ := os.ReadDir(filepath.Dir(u.exe)); len(left) != 1 {
				t.Errorf("files left behind: %v", left)
			}
		})
	}
}

func TestApplyWantsTheRightSignature(t *testing.T) {
	program := []byte("not a program")
	for name, c := range map[string]struct {
		key  []byte
		want string
	}{
		"no key":          {nil, "can't check"},
		"somebody else's": {release(t, program, sum(program)).key, "not signed by Argus"},
	} {
		t.Run(name, func(t *testing.T) {
			u := release(t, program, sum(program))
			u.key = c.key
			if _, err := u.Apply(context.Background()); err == nil || !strings.Contains(err.Error(), c.want) || content(t, u.exe) != "old" {
				t.Errorf("got %v, want %q", err, c.want)
			}
		})
	}
}

func TestRunsWantsTheRightVersion(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if err := runs(t.Context(), self, "3.0.0"); err == nil || !strings.Contains(err.Error(), "version 2.0.0, not 3.0.0") {
		t.Errorf("got %v", err)
	}
}
