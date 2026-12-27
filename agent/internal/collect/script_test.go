package collect

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestScript(t *testing.T) {
	windows := runtime.GOOS == "windows"
	pick := func(win, other string) string {
		if windows {
			return win
		}
		return other
	}
	for _, c := range []struct {
		name, script, last string
		fails              bool
	}{
		{"words", pick("$n = 'Grün'\nWrite-Output \"$n's done\"", "n=Grün\necho \"$n's done\""), "Grün's done", false},
		{"code", pick("cmd /c exit 3", "sh -c 'exit 3'"), "", true},
		{"both", pick("'a'; [Console]::Error.WriteLine('b')", "echo a; echo b >&2"), "", false},
		{"nothing", "", "", false},
		{"wrong", pick("Get-Item C:\\nowhere-at-all\n'after'", "exit 1"), "", true},
	} {
		out, err := (&Local{}).Script(t.Context(), c.script)
		if errors.Is(err, ErrScript) != c.fails || err != nil && !c.fails || c.last != "" && LastLine(out) != c.last {
			t.Errorf("%s: got %q, %v", c.name, out, err)
		}
		if c.name == "both" && (!strings.Contains(out, "a") || !strings.Contains(out, "b")) || strings.Contains(out, "after") {
			t.Errorf("%s: got %q", c.name, out)
		}
	}
}

func TestScriptThatHangs(t *testing.T) {
	// What it has started has to end as well.
	started, late := filepath.Join(t.TempDir(), "started"), filepath.Join(t.TempDir(), "late")
	script := "sh -c 'echo > \"" + started + "\"; sleep 8; echo > \"" + late + "\"'\ntrue"
	if runtime.GOOS == "windows" {
		script = "cmd /c \"echo x> " + started + " & ping -n 9 127.0.0.1 >nul & echo x> " + late + "\""
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	began := time.Now()
	if _, err := (&Local{}).Script(ctx, script); !errors.Is(err, context.DeadlineExceeded) || time.Since(began) > 12*time.Second {
		t.Errorf("got %v after %v", err, time.Since(began))
	}
	if _, err := os.Stat(started); err != nil {
		t.Fatal("it never ran:", err)
	}
	time.Sleep(time.Until(began.Add(15 * time.Second)))
	if _, err := os.Stat(late); err == nil {
		t.Error("what it started went on")
	}
}

func TestTailWriter(t *testing.T) {
	w := &tailWriter{max: 10}
	for range 1000 {
		_, _ = w.Write([]byte("abcdefg"))
	}
	if _, _ = w.Write([]byte("the end")); len(w.text) > 30 || !strings.HasSuffix(w.String(), "the end") {
		t.Errorf("got %q", w.String())
	}
}
