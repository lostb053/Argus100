package collect

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

// put writes a file that is so old.
func put(t *testing.T, path, text string, age time.Duration) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	at := time.Now().Add(-age)
	if err := os.Chtimes(path, at, at); err != nil {
		t.Fatal(err)
	}
}

type look func(path string, enough time.Time) (*File, error)

// lookers are the ways to look into a folder: here, and with the script that is
// sent to other machines.
func lookers(t *testing.T) map[string]look {
	t.Helper()
	out := map[string]look{"local": func(path string, enough time.Time) (*File, error) {
		return NewLocal(nil, nil).Newest(t.Context(), path, enough)
	}}
	if runtime.GOOS == "linux" {
		out["script"] = func(path string, _ time.Time) (*File, error) {
			b, err := exec.Command("/bin/sh", "-c", linuxNewestScript(path)).Output() //nolint:gosec // the script under test
			if err != nil {
				t.Fatal(err)
			}
			return parseNewest(string(b), time.Now())
		}
	}
	return out
}

func TestNewest(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "it's a $HOME `x`")
	put(t, filepath.Join(dir, "2026-01", "old.zip"), "x", 50*time.Hour)
	put(t, filepath.Join(dir, "2026-02", "the newest one.zip"), "x", 5*time.Hour)
	put(t, filepath.Join(dir, "2026-02", "failed.zip"), "", time.Minute)
	put(t, filepath.Join(dir, "2026-02", "from the future.zip"), "x", -90*24*time.Hour)
	put(t, filepath.Join(dir, "zz.txt"), "x", 80*time.Hour)
	for name, newest := range lookers(t) {
		t.Run(name, func(t *testing.T) {
			f, err := newest(dir, time.Now())
			if err != nil || f == nil || f.Name != "the newest one.zip" || f.Size != 1 {
				t.Fatalf("got %v, %v", f, err)
			}
			if age := time.Since(f.Modified); age < 5*time.Hour-time.Minute || age > 5*time.Hour+time.Minute {
				t.Errorf("it is %v old, want 5h", age)
			}
			f, err = newest(filepath.Join(dir, "zz.txt"), time.Now())
			if err != nil || f == nil || f.Name != "zz.txt" {
				t.Errorf("a single file: got %v, %v", f, err)
			}
			if _, err = newest(filepath.Join(dir, "nowhere"), time.Now()); !errors.Is(err, ErrNoFolder) {
				t.Errorf("no folder: got %v", err)
			}
			empty := t.TempDir()
			if f, err = newest(empty, time.Now()); f != nil || err != nil {
				t.Errorf("an empty folder: got %v, %v", f, err)
			}
		})
	}
}

func TestNewestStopsEarly(t *testing.T) {
	dir := t.TempDir()
	put(t, filepath.Join(dir, "a.zip"), "x", time.Minute)
	put(t, filepath.Join(dir, "b.zip"), "x", time.Hour)
	local := NewLocal(nil, nil)
	f, err := local.Newest(t.Context(), dir, time.Now().Add(-2*time.Hour))
	if err != nil || f.Name != "b.zip" {
		t.Errorf("got %v, %v; want the first one that is new enough", f, err)
	}
	ctx, cancel := context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
	defer cancel()
	if _, err := local.Newest(ctx, dir, time.Now()); !errors.Is(err, ErrTooMany) {
		t.Errorf("out of time: got %v", err)
	}
}

func TestParseNewest(t *testing.T) {
	now := time.Unix(2_000_000, 0)
	for _, c := range []struct {
		out  string
		file string
		age  time.Duration
		err  string
	}{
		// The other machine's clock is an hour behind.
		{"now 1996400\nexit 0\n1996300 7 /srv/backup/a b.tar\n\n", "a b.tar", 100 * time.Second, ""},
		{"now 1996400\nexit 1\n1996300 7 /srv/backup/a.tar\nfind: '/srv/backup/lost+found': Permission denied\n", "a.tar", 100 * time.Second, ""},
		{"now 1996400\nexit 1\n\nfind: '/root/backup': Permission denied\n", "", 0, ErrDenied.Error()},
		{"now 1996400\nexit 1\n\nfind: unrecognized: -exec\n", "", 0, "find: unrecognized: -exec"},
		{"now 1996400\nexit 124\n1996300 7 /srv/backup/a.tar\n\n", "a.tar", 100 * time.Second, ErrTooMany.Error()},
		{"now 1996400\nexit missing\n", "", 0, ErrNoFolder.Error()},
		{"now 1996400\nexit 0\n\n\n", "", 0, ""},
		{"", "", 0, `unexpected answer ""`},
	} {
		f, err := parseNewest(c.out, now)
		if (err == nil) != (c.err == "") || err != nil && err.Error() != c.err {
			t.Errorf("%q: error %v, want %q", c.out, err, c.err)
		}
		if (f == nil) != (c.file == "") || f != nil && (f.Name != c.file || now.Sub(f.Modified) != c.age) {
			t.Errorf("%q: got %v, want %s, %v old", c.out, f, c.file, c.age)
		}
	}
}
