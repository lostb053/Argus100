//go:build !windows

package collect

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestKeysScript(t *testing.T) {
	home := t.TempDir()
	run := func(marks, lines []string) string {
		t.Helper()
		c := exec.Command("/bin/sh", "-c", keysScript(marks, lines)) //nolint:gosec // a test
		c.Env = append(os.Environ(), "HOME="+home)
		if out, err := c.CombinedOutput(); err != nil || string(out) != keysWritten+"\n" {
			t.Fatalf("%s, %v", out, err)
		}
		b, err := os.ReadFile(filepath.Join(home, ".ssh", "authorized_keys")) //nolint:gosec // a test
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	if got := run([]string{"argus:a "}, []string{"ssh-x AAA argus:a Kek's phone"}); got != "ssh-x AAA argus:a Kek's phone\n" {
		t.Errorf("got %q", got)
	}
	// A key of somebody's own, whose line isn't ended, in a file that is a link.
	own, link := filepath.Join(home, "real"), filepath.Join(home, ".ssh", "authorized_keys")
	if err := os.WriteFile(own, []byte("ssh-x AAA argus:a old\nssh-x MINE me@pc"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(own, link); err != nil {
		t.Fatal(err)
	}
	if got := run([]string{"argus:a ", "argus:b "}, []string{"ssh-x BBB argus:b new"}); got != "ssh-x MINE me@pc\nssh-x BBB argus:b new\n" {
		t.Errorf("got %q", got)
	}
	if got := run([]string{"argus:b "}, nil); got != "ssh-x MINE me@pc\n" {
		t.Errorf("got %q", got)
	}
	if st, err := os.Lstat(link); err != nil || st.Mode()&os.ModeSymlink == 0 {
		t.Error("the link was replaced")
	}
	if left, _ := filepath.Glob(filepath.Join(home, ".argus*")); len(left) != 0 {
		t.Errorf("left %v", left)
	}
}
