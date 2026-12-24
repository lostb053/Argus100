package collect

import (
	"context"
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows"

	"github.com/lostb053/Argus100/agent/internal/elevated"
)

// asIfAccepted has this process do what the copy with more rights would.
func asIfAccepted(t *testing.T) {
	t.Helper()
	was := runElevated
	runElevated = func(args []string, _ time.Duration) (uint32, error) {
		if err := AsAdmin(context.Background(), args[1:]); err != nil {
			return 1, nil //nolint:nilerr // it comes through the pipe
		}
		return 0, nil
	}
	t.Cleanup(func() { runElevated = was })
}

func TestAskingInVain(t *testing.T) {
	was := runElevated
	defer func() { runElevated = was }()
	runElevated = func([]string, time.Duration) (uint32, error) { return 0, elevated.ErrDeclined }
	if err := (&Local{}).Let(t.Context(), []string{"Spooler"}); !errors.Is(err, elevated.ErrDeclined) {
		t.Errorf("got %v", err)
	}
	runElevated = func([]string, time.Duration) (uint32, error) { return 1, nil }
	if err := (&Local{}).Let(t.Context(), []string{"Spooler"}); err == nil {
		t.Error("nothing came back, and that is fine?")
	}
	asIfAccepted(t)
	if err := (&Local{}).Let(t.Context(), []string{"no such service"}); err == nil || !strings.Contains(err.Error(), "no such service") {
		t.Errorf("got %v", err)
	}
	// Whoever asked doesn't wait any more.
	if err := AsAdmin(t.Context(), []string{pipeStart + "gone", "S-1-5-18", adminLet, "Spooler"}); err == nil {
		t.Error("it did something for nobody")
	}
	if err := AsAdmin(t.Context(), []string{`C:\Windows\win.ini`, "S-1-5-18", adminLet, "Spooler"}); err == nil {
		t.Error("it wrote into a file")
	}
}

// onlyOnRunner is for what changes the computer.
func onlyOnRunner(t *testing.T) {
	t.Helper()
	if os.Getenv("CI") == "" {
		t.Skip("not here")
	}
	if !windows.GetCurrentProcessToken().IsElevated() {
		t.Fatal("the runner has no administrator's rights any more")
	}
}

func TestLet(t *testing.T) {
	onlyOnRunner(t)
	asIfAccepted(t)
	const name = "Spooler"
	rights := func() string {
		t.Helper()
		sd, err := windows.GetNamedSecurityInfo(name, windows.SE_SERVICE, windows.DACL_SECURITY_INFORMATION)
		if err != nil {
			t.Fatal(err)
		}
		return sd.String()
	}
	before := rights()
	if err := (&Local{}).Let(t.Context(), []string{name}); err != nil {
		t.Fatal(err)
	}
	sid, err := ownSID()
	if err != nil {
		t.Fatal(err)
	}
	after := rights()
	if !strings.Contains(after, "LCRPWP;;;"+sid) && !strings.Contains(after, "LCRPWP;;;LA") {
		t.Errorf("%s became %s", before, after)
	}
	for _, ace := range strings.SplitAfter(before, ")") {
		if _, ace, ok := strings.Cut(ace, "("); ok && !strings.Contains(after, ace) {
			t.Errorf("%s is missing in %s", ace, after)
		}
	}
}

// A task runs a program as Windows itself, as OliveTin and others do.
func TestTakeOver(t *testing.T) {
	onlyOnRunner(t)
	asIfAccepted(t)
	free, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := free.Addr().(*net.TCPAddr).Port
	_ = free.Close()
	dir := t.TempDir()
	program, err := os.ReadFile(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "foreign.exe")
	if err := os.WriteFile(path, program, 0o700); err != nil {
		t.Fatal(err)
	}
	task := func(args ...string) {
		t.Helper()
		if out, err := exec.Command("schtasks.exe", args...).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
	}
	const name = "argus-agent test"
	task("/Create", "/F", "/TN", name, "/RU", "SYSTEM", "/SC", "ONCE", "/ST", "00:00", "/TR", path+" -test.run=^TestServeForWays$ serve "+strconv.Itoa(port))
	defer task("/Delete", "/F", "/TN", name)
	task("/Run", "/TN", name)
	pid := listener(t, port, true)

	l := &Local{}
	served := []Served{{Port: port}}
	found, _, err := l.Ways(t.Context(), served, nil)
	w := found[port]
	if err != nil || w.Kind != WayProgram || !w.Denied || w.Name != "foreign.exe" {
		t.Fatalf("got %+v, %v", w, err)
	}
	if err := l.Do(t.Context(), w, DoStop); err != nil || listener(t, port, true) != pid {
		t.Errorf("without asking: %v", err)
	}
	// Those of other people, and other programs, stay as they are.
	if _, err := endForeign(t.Context(), strconv.Itoa(port), path+"x", "S-1-5-18"); err == nil {
		t.Error("another program was ended")
	}
	if err := l.TakeOver(t.Context(), w); err != nil {
		t.Fatal(err)
	}
	now := listener(t, port, true)
	defer end(t, now, port)
	if now == pid || !sameUser(now) {
		t.Errorf("process %d became %d, which is this user's: %v", pid, now, sameUser(now))
	}
	if again, _, err := l.Ways(t.Context(), served, nil); err != nil || again[port].Denied || again[port].Dir == "" || !strings.Contains(again[port].Line, "serve "+strconv.Itoa(port)) {
		t.Errorf("got %+v, %v", again[port], err)
	}
}
