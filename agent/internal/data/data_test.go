package data

import (
	"bytes"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func open(t *testing.T, dir string) *DB {
	t.Helper()
	d, err := Open(dir)
	must(t, err)
	t.Cleanup(func() { _ = d.Close() })
	return d
}

func count(t *testing.T, d *DB, table string) (n int) {
	t.Helper()
	must(t, d.QueryRow(`SELECT COUNT(*) FROM `+table).Scan(&n))
	return n
}

func TestSecrets(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "a#b !c%20") // a name that needs escaping
	must(t, os.Mkdir(dir, 0o700))
	d := open(t, dir)
	must(t, d.SetSecret(d, "a", []byte("hunter2hunter2")))
	if _, err := d.Secret(d, "b"); !errors.Is(err, ErrNoSecret) {
		t.Errorf("missing secret: %v", err)
	}
	// Moved to another name, it no longer opens.
	_, err := d.Exec(`INSERT INTO secrets SELECT 'b', value FROM secrets WHERE name = 'a'`)
	must(t, err)
	if _, err := d.Secret(d, "b"); err == nil {
		t.Error("a secret opened under another name")
	}
	must(t, d.DeleteSecret(d, "b"))

	copied := filepath.Join(t.TempDir(), "copy.db")
	must(t, d.CopyTo(copied))
	must(t, d.Close())
	for _, f := range []string{filepath.Join(dir, File), copied} {
		b, err := os.ReadFile(f)
		must(t, err)
		if bytes.Contains(b, []byte("hunter2")) {
			t.Errorf("%s has the secret in plain text", f)
		}
	}
	again := open(t, dir)
	if v, err := again.Secret(again, "a"); err != nil || string(v) != "hunter2hunter2" {
		t.Errorf("read back %q, %v", v, err)
	}
	must(t, os.Rename(copied, filepath.Join(filepath.Dir(copied), File)))
	c := open(t, filepath.Dir(copied))
	if n := count(t, c, "secrets"); n != 0 {
		t.Errorf("%d secrets in the copy", n)
	}
}

func TestNewerDatabaseIsRefused(t *testing.T) {
	dir := t.TempDir()
	d := open(t, dir)
	_, err := d.Exec(`PRAGMA user_version = 99`)
	must(t, err)
	must(t, d.Close())
	if _, err := Open(dir); err == nil {
		t.Error("opened a database from a newer agent")
	}
}

// oldFiles writes what version 1.0 kept.
func oldFiles(t *testing.T, dir string) {
	t.Helper()
	for name, q := range map[string]string{
		oldUptime: `CREATE TABLE checks (service TEXT NOT NULL, at INTEGER NOT NULL, up INTEGER NOT NULL, took_ms INTEGER NOT NULL, PRIMARY KEY (service, at)) WITHOUT ROWID;
			INSERT INTO checks VALUES ('s', 1, 1, 5), ('s', 2, 0, 6);`,
		oldReliability: `CREATE TABLE polls (id INTEGER PRIMARY KEY, host TEXT NOT NULL, source TEXT NOT NULL, at INTEGER NOT NULL, took_ms INTEGER NOT NULL, kind TEXT NOT NULL, error TEXT NOT NULL, reconnected INTEGER NOT NULL);
			INSERT INTO polls VALUES (7, 'server', 'ssh', 1000, 5, '', '', 1);`,
	} {
		db, err := sql.Open("sqlite", filepath.Join(dir, name))
		must(t, err)
		_, err = db.Exec(q)
		must(t, errors.Join(err, db.Close()))
	}
	sealed := func(s string) string {
		b, err := seal([]byte(s))
		must(t, err)
		return base64.StdEncoding.EncodeToString(b)
	}
	raw, err := json.Marshal(map[string]any{
		"version": 1, "shareKeys": true, "docker": []string{"pc"},
		"hosts":    []any{map[string]any{"id": "pc", "name": "PC", "addresses": []any{map[string]any{"label": "LAN", "address": "10.0.0.4", "priority": 1}}}},
		"services": []any{map[string]any{"id": "s", "name": "Sonarr", "type": "sonarr", "host": "pc", "scheme": "http", "port": 8989, "path": "/tv", "keepKey": true}},
		"sealed":   map[string]string{"pairing secret": sealed("pair"), "s": sealed("apikey")},
	})
	must(t, err)
	must(t, os.WriteFile(filepath.Join(dir, oldServices), raw, 0o600))
}

func TestTakesOverOldFiles(t *testing.T) {
	dir := t.TempDir()
	oldFiles(t, dir)
	d := open(t, dir)
	if c, p := count(t, d, "checks"), count(t, d, "polls"); c != 2 || p != 1 {
		t.Errorf("%d checks, %d polls", c, p)
	}
	var addresses, path string
	var port int
	var keep bool
	must(t, d.QueryRow(`SELECT addresses, path, port, keep_key FROM hosts JOIN services ON host = hosts.id`).Scan(&addresses, &path, &port, &keep))
	if port != 8989 || path != "/tv" || !keep || !bytes.Contains([]byte(addresses), []byte("10.0.0.4")) {
		t.Errorf("got %s %s %d %v", addresses, path, port, keep)
	}
	for name, want := range map[string]string{SecretPairing: "pair", SecretService + "s": "apikey"} {
		if v, err := d.Secret(d, name); err != nil || string(v) != want {
			t.Errorf("%s = %q, %v", name, v, err)
		}
	}
	var share bool
	var docker []string
	must(t, errors.Join(Setting(d, SettingShareKeys, &share), Setting(d, SettingDocker, &docker)))
	if !share || len(docker) != 1 {
		t.Errorf("sharing %v, docker %v", share, docker)
	}
	for _, f := range []string{oldServices, oldUptime, oldReliability} {
		if _, err := os.Stat(filepath.Join(dir, oldFolder, f)); err != nil {
			t.Error("not kept:", err)
		}
		if _, err := os.Stat(filepath.Join(dir, f)); err == nil {
			t.Errorf("%s is still in the way", f)
		}
	}
}

func TestDamagedOldFilesStay(t *testing.T) {
	dir := t.TempDir()
	oldFiles(t, dir)
	list := filepath.Join(dir, oldServices)
	good, err := os.ReadFile(list)
	must(t, err)
	must(t, os.WriteFile(list, []byte("{"), 0o600))
	for range 2 {
		if _, err := Open(dir); err == nil {
			t.Fatal("took over a damaged file")
		}
	}
	// Once it is repaired, everything is still there to take over.
	must(t, os.WriteFile(list, good, 0o600))
	if d := open(t, dir); count(t, d, "checks") != 2 || count(t, d, "services") != 1 {
		t.Error("something was lost")
	}
}
