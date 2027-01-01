package agent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLogStartsAnew(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.log")
	l, err := openLog(path, 10)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"first\n", "second\n", "third\n", "a line that is longer than that\n", "last\n"} {
		if _, err := l.Write([]byte(s)); err != nil {
			t.Fatal(err)
		}
	}
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	now, _ := os.ReadFile(path)             //nolint:gosec // in the test's folder
	before, _ := os.ReadFile(path + ".old") //nolint:gosec // likewise
	if string(now) != "last\n" || !strings.HasPrefix(string(before), "a line") {
		t.Errorf("now %q, before %q", now, before)
	}
}
