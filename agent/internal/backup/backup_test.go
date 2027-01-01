package backup

import (
	"archive/zip"
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/lostb053/Argus100/agent/internal/data"
	"github.com/lostb053/Argus100/agent/internal/encryption"
)

const password = "correct horse"

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func open(t *testing.T, dir string) *data.DB {
	t.Helper()
	d, err := data.Open(dir)
	must(t, err)
	t.Cleanup(func() { _ = d.Close() })
	return d
}

func same(b []byte) ([]byte, error) { return b, nil }

func makeBackup(t *testing.T) []byte {
	t.Helper()
	dir := t.TempDir()
	d := open(t, dir)
	must(t, d.SetSecret(d, "service:s", []byte("apikey-from-pc1")))
	_, err := d.Exec(`INSERT INTO checks VALUES ('s', 1, 1, 5)`)
	must(t, err)
	var out bytes.Buffer
	must(t, Write(&out, d, dir, []byte("token: from-pc1\n"), map[string][]byte{"machine-key:server": []byte("PRIVATE KEY")}, "1.1.0", password))
	if left, _ := filepath.Glob(filepath.Join(dir, "backup-*")); len(left) > 0 {
		t.Errorf("left behind %v", left)
	}
	return out.Bytes()
}

func TestRoundTrip(t *testing.T) {
	zipped := makeBackup(t)
	z, err := zip.NewReader(bytes.NewReader(zipped), int64(len(zipped)))
	must(t, err)
	for _, f := range z.File {
		r, err := f.Open()
		must(t, err)
		b, err := io.ReadAll(r)
		must(t, err)
		for _, secret := range []string{"apikey-from-pc1", "PRIVATE KEY", "from-pc1"} {
			if bytes.Contains(b, []byte(secret)) {
				t.Errorf("%s has %q in plain text", f.Name, secret)
			}
		}
	}

	dir := t.TempDir()
	cfg := filepath.Join(dir, "config.yaml")
	must(t, os.WriteFile(cfg, []byte("token: pc2\n"), 0o600))
	d := open(t, dir)
	must(t, d.SetSecret(d, "old", []byte("x")))
	must(t, Stage(bytes.NewReader(zipped), int64(len(zipped)), dir, password, same))
	if _, err := d.Secret(d, "old"); err != nil {
		t.Error("staging touched the database in use")
	}
	must(t, d.Close())
	done, kept, err := Apply(dir, cfg)
	if err != nil || !done || kept {
		t.Fatalf("apply = %v %v %v", done, kept, err)
	}
	d = open(t, dir)
	for name, want := range map[string]string{"service:s": "apikey-from-pc1", "machine-key:server": "PRIVATE KEY"} {
		if v, err := d.Secret(d, name); err != nil || string(v) != want {
			t.Errorf("%s = %q, %v", name, v, err)
		}
	}
	if _, err := d.Secret(d, "old"); !errors.Is(err, data.ErrNoSecret) {
		t.Errorf("old secret: %v", err)
	}
	var n int
	must(t, d.QueryRow(`SELECT COUNT(*) FROM checks`).Scan(&n))
	if b, _ := os.ReadFile(cfg); n != 1 || string(b) != "token: from-pc1\n" {
		t.Errorf("%d checks, config %q", n, b)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, previousDir, configFile)); string(b) != "token: pc2\n" {
		t.Errorf("old config kept as %q", b)
	}
	// What was replaced can be opened again.
	must(t, os.Rename(filepath.Join(dir, previousDir), filepath.Join(t.TempDir(), "back")))
	if done, _, err := Apply(dir, cfg); done || err != nil {
		t.Errorf("applied twice: %v %v", done, err)
	}
}

func TestConfigThatCannotBeReplaced(t *testing.T) {
	zipped := makeBackup(t)
	dir := t.TempDir()
	must(t, Stage(bytes.NewReader(zipped), int64(len(zipped)), dir, password, same))
	done, kept, err := Apply(dir, filepath.Join(dir, "elsewhere", "config.yaml"))
	if err != nil || !done || !kept {
		t.Fatalf("apply = %v %v %v", done, kept, err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "config-from-backup.yaml")); string(b) != "token: from-pc1\n" {
		t.Errorf("restored config = %q", b)
	}
}

func TestRefuses(t *testing.T) {
	zipped := makeBackup(t)
	stage := func(b []byte, pw string, cfg func([]byte) ([]byte, error)) error {
		dir := t.TempDir()
		err := Stage(bytes.NewReader(b), int64(len(b)), dir, pw, cfg)
		if left, _ := os.ReadDir(dir); err != nil && len(left) > 0 {
			t.Errorf("a refused backup left %v", left)
		}
		return err
	}
	if err := stage(zipped, "wrong password", same); !errors.Is(err, encryption.ErrPassword) {
		t.Errorf("wrong password: %v", err)
	}
	if err := stage([]byte("no zip"), password, same); err == nil {
		t.Error("accepted something else")
	}
	bad := errors.New("bad config")
	if err := stage(zipped, password, func([]byte) ([]byte, error) { return nil, bad }); !errors.Is(err, bad) {
		t.Errorf("bad config: %v", err)
	}
	// The database replaced by another one.
	in, err := zip.NewReader(bytes.NewReader(zipped), int64(len(zipped)))
	must(t, err)
	var out bytes.Buffer
	w := zip.NewWriter(&out)
	f, err := in.Open(privateFile)
	must(t, err)
	dst, err := w.Create(privateFile)
	must(t, err)
	_, err = io.Copy(dst, f)
	must(t, err)
	dst, err = w.Create(data.File)
	must(t, err)
	_, err = dst.Write([]byte("something else"))
	must(t, errors.Join(err, w.Close()))
	if err := stage(out.Bytes(), password, same); err == nil {
		t.Error("accepted a changed database")
	}
	if err := Write(io.Discard, open(t, t.TempDir()), t.TempDir(), nil, nil, "", "short"); err == nil {
		t.Error("accepted a short password")
	}
}
