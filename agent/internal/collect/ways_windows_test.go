package collect

import (
	"context"
	"errors"
	"flag"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

// TestServeForWays is the program that the test below starts, in a process of
// its own.
func TestServeForWays(t *testing.T) {
	if flag.Arg(0) != "serve" {
		t.Skip("only for TestProgram")
	}
	l, err := net.Listen("tcp", "127.0.0.1:"+flag.Arg(1))
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(time.Minute)
	_ = l.Close()
}

// listener waits until something listens on port, or nothing does, and returns
// its process.
func listener(t *testing.T, port int, want bool) uint32 {
	t.Helper()
	for range 100 {
		p, err := readProcesses(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		if pid, ok := p.listeners[port]; ok == want {
			return pid
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("listening on port %d stays %v", port, !want)
	return 0
}

func end(t *testing.T, pid uint32, port int) {
	t.Helper()
	p, err := os.FindProcess(int(pid))
	if err == nil {
		err = p.Kill()
	}
	if err != nil {
		t.Fatal(err)
	}
	listener(t, port, false)
}

func TestProgram(t *testing.T) {
	free, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := free.Addr().(*net.TCPAddr).Port
	_ = free.Close()
	// Under another name than its parent, as only the first process of a program
	// is the one to start.
	dir := t.TempDir()
	program, err := os.ReadFile(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "served.exe")
	if err := os.WriteFile(path, program, 0o700); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(path, "-test.run=^TestServeForWays$", "serve", strconv.Itoa(port), "two words")
	cmd.Dir = dir
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	go func() { _ = cmd.Wait() }()
	pid := listener(t, port, true)

	l := &Local{}
	served := []Served{{Port: port}}
	found, _, err := l.Ways(t.Context(), served, nil)
	w := found[port]
	if err != nil || w.Kind != WayProgram || w.Denied || w.Port != port || w.Path != path || !slices.Contains([]string{cmd.Dir, cmd.Dir + `\`}, w.Dir) {
		t.Fatalf("got %+v, %v", w, err)
	}
	if err := l.Start(t.Context(), w); !errors.Is(err, ErrRuns) {
		t.Errorf("while it runs: got %v", err)
	}
	other := w
	other.Name = "other.exe"
	if err := l.Start(t.Context(), other); err == nil || errors.Is(err, ErrRuns) {
		t.Errorf("while something else has its port: got %v", err)
	}
	end(t, pid, port)

	// As in a task of the scheduler, which has lower priorities.
	own := windows.CurrentProcess()
	lower := map[int32]uint32{windows.ProcessIoPriority: ioNormal - 1, windows.ProcessPagePriority: pageNormal - 1}
	for kind, v := range lower {
		before, err := priority(own, kind)
		if err == nil {
			err = setPriority(own, kind, v)
		}
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = setPriority(own, kind, before) }()
	}
	if err := l.Start(t.Context(), w); err != nil {
		t.Fatal(err)
	}
	pid = listener(t, port, true)
	again, _, err := l.Ways(t.Context(), served, nil)
	if err != nil || again[port] != w {
		t.Errorf("it was started as %+v, not %+v: %v", again[port], w, err)
	}
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		t.Fatal(err)
	}
	if class, err := windows.GetPriorityClass(h); err != nil || class != windows.NORMAL_PRIORITY_CLASS {
		t.Errorf("got priority %x, %v", class, err)
	}
	for kind, v := range lower {
		if its, err := priority(h, kind); err != nil || its != v+1 {
			t.Errorf("the program has %d for kind %d, %v", its, kind, err)
		}
		if mine, err := priority(own, kind); err != nil || mine != v {
			t.Errorf("the agent has %d for kind %d afterwards, %v", mine, kind, err)
		}
	}
	_ = windows.CloseHandle(h)

	// Chosen by hand, only its file is known until it was seen.
	w.Line, w.Port = "", 0
	runs := func(want bool) {
		t.Helper()
		if got, err := l.Runs(t.Context(), w); err != nil || got != want {
			t.Errorf("it runs: %v, %v", got, err)
		}
	}
	runs(true)
	if err := l.Do(t.Context(), w, DoStart); !errors.Is(err, ErrRuns) {
		t.Errorf("while it runs: got %v", err)
	}
	o, err := l.Options(t.Context(), []string{"Served"}, w)
	if err != nil {
		t.Fatal(err)
	}
	if len(o.Programs) == 0 || !o.Programs[0].Fits || !o.Programs[0].Runs || !samePath(o.Programs[0].Path, path) {
		t.Errorf("the closest programs are %+v", o.Programs[:min(3, len(o.Programs))])
	}
	if !slices.ContainsFunc(o.Services, func(s Option) bool { return s.Name == "Spooler" && s.Title != "" }) {
		t.Errorf("no print spooler among %d services", len(o.Services))
	}
	w.Line, w.Port = again[port].Line, port
	if err := l.Do(t.Context(), w, DoRestart); err != nil {
		t.Fatal(err)
	}
	if now := listener(t, port, true); now == pid {
		t.Error("it is still the same process")
	}
	other = w
	other.Line += " three"
	other.Port = 0
	if got, err := l.Runs(t.Context(), other); err != nil || got {
		t.Errorf("with other options it is another one: %v, %v", got, err)
	}
	if err := l.Do(t.Context(), w, DoStop); err != nil {
		t.Fatal(err)
	}
	runs(false)
	if err := l.Do(t.Context(), w, DoStop); err != nil {
		t.Errorf("stopping what doesn't run: %v", err)
	}
}

func TestLogOptions(t *testing.T) {
	dir := t.TempDir()
	for _, f := range []string{`logs\films.txt`, `logs\films.0.txt`, `bin\Films.exe`, `other\logs\more.log`} {
		p := filepath.Join(dir, f)
		if err := errors.Join(os.MkdirAll(filepath.Dir(p), 0o700), os.WriteFile(p, []byte("x"), 0o600)); err != nil {
			t.Fatal(err)
		}
	}
	w := Way{Kind: WayProgram, Path: filepath.Join(dir, `bin\Films.exe`)}
	if got := logOptions([]string{"no such name"}, w); !slices.Equal(got, []string{filepath.Join(dir, `logs\films.txt`)}) {
		t.Errorf("got %q", got)
	}
	w.Line = `Films.exe /nobrowser /data="` + filepath.Join(dir, "other") + `"`
	if got := logOptions([]string{"no such name"}, w); !slices.Contains(got, filepath.Join(dir, `other\logs\more.log`)) {
		t.Errorf("got %q", got)
	}
}

// Windows tells the files of programs that can't be opened, too.
func TestHiddenPath(t *testing.T) {
	own, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if got := hiddenPath(uint32(os.Getpid())); !samePath(got, own) { //nolint:gosec // it is one
		t.Errorf("got %q, not %q", got, own)
	}
	if got := onDrive(`\Device\Nowhere\Films.exe`); got != "" {
		t.Errorf("got %q", got)
	}
	all, err := allProcesses()
	if err != nil {
		t.Fatal(err)
	}
	for pid, its := range all {
		if strings.EqualFold(its.file, "services.exe") {
			if got := hiddenPath(pid); !samePath(got, filepath.Join(system32(), "services.exe")) {
				t.Errorf("got %q", got)
			}
		}
	}
}

// Restarting a service needs an administrator, and a computer where it doesn't
// matter: a runner of GitHub's.
func TestService(t *testing.T) {
	const name = "Spooler"
	l := &Local{}
	_, services, err := l.Ways(t.Context(), nil, []string{name, "no such service"})
	if err != nil || services[name].Kind != UnitWindows || !services["no such service"].Denied {
		t.Fatalf("got %+v, %v", services, err)
	}
	if os.Getenv("CI") == "" || services[name].Denied {
		t.Skip("not here")
	}
	for _, step := range []struct {
		do   string
		runs bool
	}{{DoStop, false}, {DoStart, true}} {
		if err := l.Do(t.Context(), services[name], step.do); err != nil {
			t.Fatal(err)
		}
		if step.runs {
			started(t, name)
		}
		if got, err := l.Runs(t.Context(), services[name]); err != nil || got != step.runs {
			t.Errorf("after %s it runs: %v, %v", step.do, got, err)
		}
	}
	before, err := pidOf(name)
	if err != nil {
		t.Fatal(err)
	}
	if err := l.Start(t.Context(), services[name]); err != nil {
		t.Fatal(err)
	}
	for range 100 {
		if now, err := pidOf(name); err == nil && now != 0 && now != before {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Error("it was not restarted")
}

// started waits until a service has a process.
func started(t *testing.T, name string) {
	t.Helper()
	for range 100 {
		if pid, err := pidOf(name); err == nil && pid != 0 {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatal("it was not started")
}

func pidOf(service string) (uint32, error) {
	p, err := readProcesses(context.Background())
	if err != nil {
		return 0, err
	}
	for pid, name := range p.services {
		if name == service {
			return pid, nil
		}
	}
	return 0, nil
}

// Whatever Allow tells people to run has to be something Windows understands.
func TestRights(t *testing.T) {
	sd, err := windows.GetNamedSecurityInfo("Spooler", windows.SE_SERVICE, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		t.Fatal(err)
	}
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	more := letRestart(sd, user.User.Sid.String())
	if _, err := windows.SecurityDescriptorFromString(more); err != nil {
		t.Errorf("%s: %v", more, err)
	}
}
