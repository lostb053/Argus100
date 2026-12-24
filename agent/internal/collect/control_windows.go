package collect

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"unsafe"

	gops "github.com/shirou/gopsutil/v4/process"
	"golang.org/x/sys/windows"
)

// closeWithin is how long a program that was asked to close has for that.
const closeWithin = 10 * time.Second

// Do implements Controller.
func (l *Local) Do(ctx context.Context, w Way, what string) error {
	switch {
	case !slices.Contains([]string{DoStart, DoStop, DoRestart}, what):
	case w.Kind == UnitDocker:
		return dockerDo(ctx, what, w.Name)
	case w.Kind == UnitWindows && what == DoStop:
		return stopService(ctx, w.Name)
	case w.Kind == UnitWindows:
		return restartService(ctx, w.Name)
	case w.Kind == WayProgram && what == DoStart:
		return startProgram(ctx, w)
	case w.Kind == WayProgram:
		if err := endProgram(ctx, w); err != nil || what == DoStop {
			return err
		}
		return startProgram(ctx, w)
	}
	return errWay
}

func dockerDo(ctx context.Context, what, name string) error {
	if !safeName.MatchString(name) {
		return errWay
	}
	exe, err := exec.LookPath("docker.exe")
	if err != nil {
		return errNoDocker
	}
	out, err := hidden(ctx, exe, what, name).CombinedOutput()
	return startError(string(out), err)
}

func stopService(ctx context.Context, name string) error {
	h, done, err := openService(name)
	if err != nil {
		return err
	}
	defer done()
	return stopAndWait(ctx, h)
}

// Runs implements Controller.
func (*Local) Runs(ctx context.Context, w Way) (bool, error) {
	switch w.Kind {
	case UnitDocker:
		if !safeName.MatchString(w.Name) {
			return false, errWay
		}
		exe, err := exec.LookPath("docker.exe")
		if err != nil {
			return false, errNoDocker
		}
		out, err := hidden(ctx, exe, "inspect", "-f", "{{.State.Running}}", w.Name).CombinedOutput()
		if err != nil {
			return false, startError(string(out), err)
		}
		return parseRuns(string(out))
	case UnitWindows:
		return serviceRuns(w.Name)
	case WayProgram:
		p, err := readProcesses(ctx)
		if err != nil {
			return false, err
		}
		return len(p.of(ctx, w)) > 0, nil
	}
	return false, errWay
}

func serviceRuns(name string) (bool, error) {
	scm, err := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_CONNECT)
	if err != nil {
		return false, err
	}
	defer func() { _ = windows.CloseServiceHandle(scm) }()
	u := windowsService(scm, name)
	switch u.State {
	case "unknown":
		return false, errors.New(u.Detail)
	case "not found":
		return false, windows.ERROR_SERVICE_DOES_NOT_EXIST
	}
	return u.State != "stopped" && u.State != "stopping", nil
}

// of returns the processes of a program: what listens on its port, and those
// with the same command line. While that isn't known, all with its file are.
func (p *processes) of(ctx context.Context, w Way) []uint32 {
	lines := []string{w.Line}
	var out []uint32
	if pid, ok := p.listeners[w.Port]; ok && w.Port != 0 && strings.EqualFold(p.all[pid].file, w.Name) && samePath(programPath(ctx, pid), w.Path) {
		out = append(out, pid)
		if its := programLine(ctx, pid); its != "" {
			lines = append(lines, its) // it may be a second process of the same program
		}
	}
	for pid, its := range p.all {
		if slices.Contains(out, pid) || !strings.EqualFold(its.file, w.Name) || !samePath(programPath(ctx, pid), w.Path) {
			continue
		}
		if w.Line == "" || slices.Contains(lines, programLine(ctx, pid)) {
			out = append(out, pid)
		}
	}
	return out
}

func samePath(a, b string) bool {
	return a != "" && strings.EqualFold(filepath.Clean(a), filepath.Clean(b))
}

func programPath(ctx context.Context, pid uint32) string {
	path, err := (&gops.Process{Pid: int32(pid)}).ExeWithContext(ctx) //nolint:gosec // a process ID
	if err != nil {
		return hiddenPath(pid)
	}
	return path
}

// hiddenPath asks Windows itself for the file of a program that belongs to
// another user. It may tell that, but not let this one open the program.
func hiddenPath(pid uint32) string {
	buf := make([]uint16, windows.MAX_LONG_PATH/2)
	in := struct {
		pid  uintptr
		name windows.NTUnicodeString
	}{uintptr(pid), windows.NTUnicodeString{MaximumLength: uint16(len(buf) * 2), Buffer: &buf[0]}} //nolint:gosec // it fits
	if err := windows.NtQuerySystemInformation(windows.SystemProcessIdInformation, unsafe.Pointer(&in), uint32(unsafe.Sizeof(in)), nil); err != nil { //nolint:gosec // how this call wants it
		return ""
	}
	return onDrive(windows.UTF16ToString(buf[:in.name.Length/2]))
}

// onDrive turns \Device\HarddiskVolume3\Films.exe into C:\Films.exe.
func onDrive(path string) string {
	drives, err := windows.GetLogicalDrives()
	if err != nil {
		return ""
	}
	for i := range 26 {
		if drives&(1<<i) == 0 {
			continue
		}
		drive := string(rune('A'+i)) + ":"
		name, err := windows.UTF16PtrFromString(drive)
		if err != nil {
			continue
		}
		var device [windows.MAX_PATH]uint16
		if _, err := windows.QueryDosDevice(name, &device[0], uint32(len(device))); err != nil {
			continue
		}
		if rest, ok := strings.CutPrefix(path, windows.UTF16ToString(device[:])+`\`); ok {
			return drive + `\` + rest
		}
	}
	return ""
}

func programLine(ctx context.Context, pid uint32) string {
	line, err := (&gops.Process{Pid: int32(pid)}).CmdlineWithContext(ctx) //nolint:gosec // a process ID
	if err != nil {
		return ""
	}
	return line
}

// endProgram asks a program to close, and ends it if it doesn't. One without a
// window can't be asked.
func endProgram(ctx context.Context, w Way) error {
	p, err := readProcesses(ctx)
	if err != nil {
		return err
	}
	pids := p.of(ctx, w)
	for _, pid := range pids {
		if pid == uint32(os.Getpid()) { //nolint:gosec // it is one
			return errors.New("that is Argus itself")
		}
		if !sameUser(pid) {
			return errors.New("it belongs to another user")
		}
	}
	for _, pid := range pids {
		if err := endProcess(ctx, pid); err != nil {
			return err
		}
	}
	return nil
}

func endProcess(ctx context.Context, pid uint32) error {
	h, err := windows.OpenProcess(windows.SYNCHRONIZE|windows.PROCESS_TERMINATE, false, pid)
	if errors.Is(err, windows.ERROR_INVALID_PARAMETER) {
		return nil // gone with the one before
	}
	if err != nil {
		return err
	}
	defer func() { _ = windows.CloseHandle(h) }()
	if hidden(ctx, filepath.Join(system32(), "taskkill.exe"), "/PID", fmt.Sprint(pid)).Run() == nil && ended(h, closeWithin) {
		return nil
	}
	if err := windows.TerminateProcess(h, 1); err != nil && !ended(h, 0) {
		return err
	}
	if !ended(h, closeWithin) {
		return errors.New("it doesn't stop")
	}
	return nil
}

func ended(process windows.Handle, within time.Duration) bool {
	r, err := windows.WaitForSingleObject(process, uint32(within.Milliseconds())) //nolint:gosec // it is short
	return err == nil && r == windows.WAIT_OBJECT_0
}

func system32() string {
	dir, err := windows.GetSystemDirectory()
	if err != nil {
		return `C:\Windows\System32`
	}
	return dir
}

// Options implements Controller.
func (*Local) Options(ctx context.Context, names []string, w Way) (*Options, error) {
	programs, err := programOptions(ctx, names)
	if err != nil {
		return nil, err
	}
	services, err := serviceOptions()
	if err != nil {
		return nil, err
	}
	o := &Options{Kinds: []string{WayProgram, UnitWindows, UnitDocker}, Programs: sorted(programs, names), Services: sorted(services, names)}
	var containers []Option
	if exe, err := exec.LookPath("docker.exe"); err == nil {
		dctx, cancel := context.WithTimeout(ctx, statsTimeout)
		defer cancel()
		// Without an answer, Docker is just not running.
		if ps, err := hidden(dctx, exe, "ps", "-a", "--format", dockerFormat).Output(); err == nil {
			if containers, err = containerOptions(string(ps)); err != nil {
				return nil, err
			}
		}
	}
	o.Containers = sorted(containers, names)
	o.Logs = logOptions(names, w)
	return o, nil
}

// programOptions lists the programs that run, and those in the usual places
// that go by one of the names.
func programOptions(ctx context.Context, names []string) ([]Option, error) {
	all, err := allProcesses()
	if err != nil {
		return nil, fmt.Errorf("listing programs: %w", err)
	}
	windowsDir := filepath.Dir(system32()) + `\`
	seen := map[string]bool{}
	var out []Option
	add := func(path string, runs bool) {
		if key := strings.ToLower(path); path != "" && !seen[key] && !strings.HasPrefix(key, strings.ToLower(windowsDir)) {
			seen[key] = true
			out = append(out, Option{Name: filepath.Base(path), Path: path, Runs: runs})
		}
	}
	for pid := range all {
		if pid != uint32(os.Getpid()) { //nolint:gosec // it is one
			add(programPath(ctx, pid), true)
		}
	}
	for _, dir := range programDirs(names) {
		for _, below := range []string{"", "bin", "Server"} {
			files, _ := filepath.Glob(filepath.Join(dir, below, "*.exe"))
			for _, f := range files {
				base := strings.TrimSuffix(strings.ToLower(filepath.Base(f)), ".exe")
				if slices.ContainsFunc(names, func(n string) bool { return sameName(base, n) }) {
					add(f, false)
				}
			}
		}
	}
	return out, nil
}

// programDirs are the folders where a program with one of the names would be
// installed, or keep its files.
func programDirs(names []string) []string {
	var out []string
	roots := []string{os.Getenv("ProgramData"), os.Getenv("ProgramFiles"), os.Getenv("ProgramFiles(x86)"), os.Getenv("LOCALAPPDATA"), os.Getenv("APPDATA"), os.Getenv("SystemDrive") + `\`}
	if local := os.Getenv("LOCALAPPDATA"); local != "" {
		roots = append(roots, filepath.Join(local, "Programs"))
	}
	for _, root := range roots {
		if !filepath.IsAbs(root) {
			continue
		}
		entries, _ := os.ReadDir(root)
		for _, e := range entries {
			if e.IsDir() && slices.ContainsFunc(names, func(n string) bool { return sameName(e.Name(), n) }) {
				out = append(out, filepath.Join(root, e.Name()))
			}
		}
	}
	return out
}

func serviceOptions() ([]Option, error) {
	list, _, err := listServices(windows.SERVICE_STATE_ALL)
	if err != nil {
		return nil, fmt.Errorf("listing services: %w", err)
	}
	var out []Option
	for _, s := range list {
		o := Option{Name: windows.UTF16PtrToString(s.ServiceName), Title: windows.UTF16PtrToString(s.DisplayName), Runs: s.ServiceStatusProcess.CurrentState == windows.SERVICE_RUNNING}
		if o.Title == o.Name {
			o.Title = ""
		}
		out = append(out, o)
	}
	return out, nil
}

// listServices returns services, and the memory that their names are in.
func listServices(state uint32) ([]windows.ENUM_SERVICE_STATUS_PROCESS, []byte, error) {
	scm, err := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_CONNECT|windows.SC_MANAGER_ENUMERATE_SERVICE)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = windows.CloseServiceHandle(scm) }()
	buf := make([]byte, 128<<10)
	var n uint32
	for {
		var missing uint32
		err := windows.EnumServicesStatusEx(scm, windows.SC_ENUM_PROCESS_INFO, windows.SERVICE_WIN32, state, &buf[0], uint32(len(buf)), &missing, &n, nil, nil) //nolint:gosec // it is short
		if err == nil {
			break
		}
		if !errors.Is(err, windows.ERROR_MORE_DATA) {
			return nil, nil, err
		}
		buf = make([]byte, len(buf)+int(missing)+16<<10)
	}
	if n == 0 {
		return nil, buf, nil
	}
	return unsafe.Slice((*windows.ENUM_SERVICE_STATUS_PROCESS)(unsafe.Pointer(&buf[0])), n), buf, nil //nolint:gosec // how this call wants it
}

// dataOption is how programs are told where to keep their files, as in
// Films.exe -data="C:\Films 2".
var dataOption = regexp.MustCompile(`(?i)[-/]{1,2}(?:data|datadir|config-dir|config)[= ](?:"([^"]+)"|(\S+))`)

// logOptions looks for logs near a program, and in the usual places.
func logOptions(names []string, w Way) []string {
	var dirs []string
	if w.Path != "" {
		if m := dataOption.FindStringSubmatch(w.Line); m != nil {
			dirs = append(dirs, m[1]+m[2])
		} else {
			dirs = programDirs(names)
		}
		dirs = append(dirs, filepath.Dir(w.Path), filepath.Dir(filepath.Dir(w.Path)), w.Dir)
	} else {
		dirs = programDirs(names)
	}
	var lines []string
	for _, d := range dirs {
		if !filepath.IsAbs(d) || filepath.Dir(d) == d { // not a whole drive
			continue
		}
		for _, below := range []string{"logs", "log", `Server\log`} {
			for _, l := range filesIn(filepath.Join(d, below), isLog) {
				if !slices.Contains(lines, l) {
					lines = append(lines, l)
				}
			}
		}
	}
	return likelyLogs(lines, filepath.Dir)
}

// Log implements Controller.
func (*Local) Log(ctx context.Context, l Log) (string, error) {
	switch {
	case l.Kind == "" && filepath.IsAbs(l.Path):
		return fileLog(l.Path)
	case l.Kind != UnitDocker || !safeName.MatchString(l.Name):
		return "", ErrNoLog
	}
	exe, err := exec.LookPath("docker.exe")
	if err != nil {
		return "", errNoDocker
	}
	out, err := hidden(ctx, exe, "logs", "--tail", logLines, l.Name).CombinedOutput()
	return parseLog(string(out), err)
}

// Composes implements Controller.
func (*Local) Composes(ctx context.Context) ([]string, error) {
	exe, err := exec.LookPath("docker.exe")
	if err != nil {
		return nil, errNoDocker
	}
	out, err := hidden(ctx, exe, "ps", "-a", "--format", "{{.Labels}}").Output()
	if err != nil {
		return nil, errDockerDown
	}
	// Windows doesn't tell E:\ from e:\, but Docker keeps what was typed.
	var files []string
	for _, p := range parseComposes(string(out)) {
		if !slices.ContainsFunc(files, func(f string) bool { return samePath(f, p) }) {
			files = append(files, p)
		}
	}
	return files, nil
}
