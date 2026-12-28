package config

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestSaveReplacesInOneStep(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0o640); err != nil { //nolint:gosec // what is tested
		t.Fatal(err)
	}
	before, _ := os.Stat(path)
	if err := Save(path, []byte("new")); err != nil {
		t.Fatal(err)
	}
	after, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(path); string(b) != "new" { //nolint:gosec // in the test's folder
		t.Errorf("it holds %q", b)
	}
	if os.SameFile(before, after) {
		t.Error("it was written into the old file")
	}
	if runtime.GOOS != "windows" && after.Mode().Perm() != 0o640 {
		t.Errorf("mode = %v", after.Mode())
	}
	if left, _ := filepath.Glob(path + ".*"); len(left) > 0 {
		t.Errorf("left behind: %v", left)
	}
}

func TestSaveFollowsLinks(t *testing.T) {
	dir := t.TempDir()
	path, link := filepath.Join(dir, "real.yaml"), filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(path, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(path, link); err != nil {
		t.Skip(err)
	}
	if err := Save(link, []byte("new")); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(path); string(b) != "new" { //nolint:gosec // in the test's folder
		t.Errorf("it holds %q", b)
	}
	if err := Save(filepath.Join(dir, "missing.yaml"), nil); err == nil {
		t.Error("a missing config was saved")
	}
}
