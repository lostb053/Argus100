package collect

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"github.com/shirou/gopsutil/v4/net"
	gops "github.com/shirou/gopsutil/v4/process"
	"golang.org/x/sys/windows"
)

// Ways implements Starter.
func (*Local) Ways(ctx context.Context, ports []Served, units []string) (map[int]Way, map[string]Way, error) {
	p, err := readProcesses(ctx)
	if err != nil {
		return nil, nil, err
	}
	byPort, byUnit := map[int]Way{}, map[string]Way{}
	for _, s := range ports {
		service, pid, ok := p.behind(s.Port)
		switch {
		case !ok || pid == uint32(os.Getpid()): //nolint:gosec // it is one
		case service != "":
			byPort[s.Port] = serviceWay(service)
		default:
			if w, ok := programWay(ctx, pid); ok {
				w.Port = s.Port
				byPort[s.Port] = w
			}
		}
	}
	for _, u := range units {
		byUnit[u] = serviceWay(u)
	}
	return byPort, byUnit, nil
}

func readProcesses(ctx context.Context) (*processes, error) {
	p := &processes{listeners: map[int]uint32{}}
	open, err := net.ConnectionsWithContext(ctx, "tcp")
	if err != nil {
		return nil, fmt.Errorf("listing ports: %w", err)
	}
	for _, c := range open {
		if c.Status == "LISTEN" {
			p.listeners[int(c.Laddr.Port)] = uint32(c.Pid) //nolint:gosec // a process ID
		}
	}
	if p.all, err = allProcesses(); err != nil {
		return nil, fmt.Errorf("listing programs: %w", err)
	}
	if p.services, err = serviceProcesses(p.all); err != nil {
		return nil, fmt.Errorf("listing services: %w", err)
	}
	return p, nil
}

// allProcesses asks Windows for the whole list at once: most processes of other
// users can't be opened one by one.
func allProcesses() (map[uint32]process, error) {
	size := uint32(512 << 10)
	for {
		buf := make([]byte, size)
		start := unsafe.Pointer(&buf[0]) //nolint:gosec // how this call wants it
		err := windows.NtQuerySystemInformation(windows.SystemProcessInformation, start, size, &size)
		if errors.Is(err, windows.STATUS_INFO_LENGTH_MISMATCH) {
			size += 64 << 10 // for those that start meanwhile
			continue
		}
		if err != nil {
			return nil, err
		}
		out := map[uint32]process{}
		for {
			i := (*windows.SYSTEM_PROCESS_INFORMATION)(start)
			out[uint32(i.UniqueProcessID)] = process{parent: uint32(i.InheritedFromUniqueProcessID), started: i.CreateTime, file: i.ImageName.String()} //nolint:gosec // process IDs
			if i.NextEntryOffset == 0 {
				return out, nil
			}
			start = unsafe.Add(start, i.NextEntryOffset)
		}
	}
}

// serviceProcesses returns the services that have a process for themselves.
func serviceProcesses(all map[uint32]process) (map[uint32]string, error) {
	scm, err := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_CONNECT|windows.SC_MANAGER_ENUMERATE_SERVICE)
	if err != nil {
		return nil, err
	}
	defer func() { _ = windows.CloseServiceHandle(scm) }()
	buf := make([]byte, 128<<10)
	var n uint32
	for {
		var missing uint32
		err := windows.EnumServicesStatusEx(scm, windows.SC_ENUM_PROCESS_INFO, windows.SERVICE_WIN32, windows.SERVICE_ACTIVE, &buf[0], uint32(len(buf)), &missing, &n, nil, nil) //nolint:gosec // it is short
		if err == nil {
			break
		}
		if !errors.Is(err, windows.ERROR_MORE_DATA) {
			return nil, err
		}
		buf = make([]byte, len(buf)+int(missing)+16<<10)
	}
	out := map[uint32]string{}
	if n == 0 {
		return out, nil
	}
	for _, s := range unsafe.Slice((*windows.ENUM_SERVICE_STATUS_PROCESS)(unsafe.Pointer(&buf[0])), n) { //nolint:gosec // how this call wants it
		if pid := s.ServiceStatusProcess.ProcessId; pid != 0 && !strings.EqualFold(all[pid].file, "svchost.exe") {
			out[pid] = windows.UTF16PtrToString(s.ServiceName)
		}
	}
	return out, nil
}

const restartRights = windows.SERVICE_QUERY_STATUS | windows.SERVICE_START | windows.SERVICE_STOP

// openService opens a service with the rights it takes to restart it. Close it
// with done.
func openService(name string) (h windows.Handle, done func(), err error) {
	p, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return 0, nil, err
	}
	scm, err := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_CONNECT)
	if err != nil {
		return 0, nil, err
	}
	if h, err = windows.OpenService(scm, p, restartRights); err != nil {
		_ = windows.CloseServiceHandle(scm)
		return 0, nil, err
	}
	return h, func() {
		_ = windows.CloseServiceHandle(h)
		_ = windows.CloseServiceHandle(scm)
	}, nil
}

func serviceWay(name string) Way {
	w := Way{Kind: UnitWindows, Name: name}
	_, done, err := openService(name)
	if err != nil {
		w.Denied = true
		return w
	}
	done()
	return w
}

// programWay describes how a program was started. Only one of the same user,
// with the same rights, can be started again just as it was.
func programWay(ctx context.Context, pid uint32) (Way, bool) {
	p := gops.Process{Pid: int32(pid)} //nolint:gosec // a process ID
	path, err := p.ExeWithContext(ctx)
	if err != nil || path == "" {
		return Way{}, false
	}
	w := Way{Kind: WayProgram, Name: filepath.Base(path)}
	if !sameUser(pid) {
		w.Denied = true
		return w, true
	}
	w.Path = path
	if w.Line, err = p.CmdlineWithContext(ctx); err != nil || w.Line == "" {
		return Way{}, false // without its options it might not be the same
	}
	if w.Dir, err = p.CwdWithContext(ctx); err != nil || w.Dir == "" {
		w.Dir = filepath.Dir(path)
	}
	return w, true
}

// sameUser reports whether a process has the user and the rights of this one.
func sameUser(pid uint32) bool {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return false
	}
	defer func() { _ = windows.CloseHandle(h) }()
	var its windows.Token
	if err := windows.OpenProcessToken(h, windows.TOKEN_QUERY, &its); err != nil {
		return false
	}
	defer func() { _ = its.Close() }()
	itsUser, err := its.GetTokenUser()
	if err != nil {
		return false
	}
	own := windows.GetCurrentProcessToken()
	user, err := own.GetTokenUser()
	return err == nil && itsUser.User.Sid.Equals(user.User.Sid) && its.IsElevated() == own.IsElevated()
}

// Start implements Starter.
func (*Local) Start(ctx context.Context, w Way) error {
	switch w.Kind {
	case UnitDocker:
		if !safeName.MatchString(w.Name) {
			return errWay
		}
		exe, err := exec.LookPath("docker.exe")
		if err != nil {
			return errNoDocker
		}
		out, err := hidden(ctx, exe, "restart", w.Name).CombinedOutput()
		return startError(string(out), err)
	case UnitWindows:
		return restartService(ctx, w.Name)
	case WayProgram:
		return startProgram(ctx, w)
	}
	return errWay
}

func restartService(ctx context.Context, name string) error {
	h, done, err := openService(name)
	if err != nil {
		return err
	}
	defer done()
	var st windows.SERVICE_STATUS
	if err := windows.QueryServiceStatus(h, &st); err != nil {
		return err
	}
	if st.CurrentState != windows.SERVICE_STOPPED && st.CurrentState != windows.SERVICE_STOP_PENDING {
		if err := windows.ControlService(h, windows.SERVICE_CONTROL_STOP, &st); err != nil {
			return err
		}
	}
	for st.CurrentState != windows.SERVICE_STOPPED {
		select {
		case <-ctx.Done():
			return errors.New("it doesn't stop")
		case <-time.After(250 * time.Millisecond):
		}
		if err := windows.QueryServiceStatus(h, &st); err != nil {
			return err
		}
	}
	return windows.StartService(h, 0, nil)
}

func startProgram(ctx context.Context, w Way) error {
	p, err := readProcesses(ctx)
	if err != nil {
		return err
	}
	if pid, taken := p.listeners[w.Port]; taken {
		if file := p.all[pid].file; !strings.EqualFold(file, w.Name) {
			return fmt.Errorf("%s has taken its port, %d", file, w.Port)
		}
		return ErrRuns
	}
	for pid, its := range p.all {
		if !strings.EqualFold(its.file, w.Name) {
			continue
		}
		// The same program may also run for something else, as Java does.
		if line, err := (&gops.Process{Pid: int32(pid)}).CmdlineWithContext(ctx); err == nil && line == w.Line { //nolint:gosec // a process ID
			return ErrRuns
		}
	}
	return withPriority(windows.ProcessIoPriority, ioNormal, func() error {
		return withPriority(windows.ProcessPagePriority, pageNormal, func() error { return launch(w) })
	})
}

// launch starts a program outside of the job the agent may be in, so that ending
// the agent's task doesn't end the program too, unless Windows insists.
func launch(w Way) error {
	var err error
	for _, breakAway := range []uint32{windows.CREATE_BREAKAWAY_FROM_JOB, 0} {
		cmd := exec.Command(w.Path) //nolint:gosec // a program that this user ran before
		cmd.Dir = w.Dir
		// The agent's own priority may be a lower one.
		cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: w.Line, CreationFlags: windows.CREATE_NO_WINDOW | windows.CREATE_NEW_PROCESS_GROUP | windows.NORMAL_PRIORITY_CLASS | breakAway}
		if err = cmd.Start(); err == nil {
			return cmd.Process.Release()
		}
		if !errors.Is(err, windows.ERROR_ACCESS_DENIED) {
			break
		}
	}
	return err
}

// The usual priorities of a process for its drives and its memory.
const (
	ioNormal   = 2
	pageNormal = 5
)

// withPriority runs do while the agent has at least the normal priority of one
// kind. Windows gives the programs of the task scheduler lower ones, and they
// hand them on to whatever they start.
func withPriority(kind int32, normal uint32, do func() error) error {
	own := windows.CurrentProcess()
	if before, err := priority(own, kind); err == nil && before < normal && setPriority(own, kind, normal) == nil {
		defer func() { _ = setPriority(own, kind, before) }()
	}
	return do()
}

func priority(process windows.Handle, kind int32) (uint32, error) {
	var v uint32
	err := windows.NtQueryInformationProcess(process, kind, unsafe.Pointer(&v), uint32(unsafe.Sizeof(v)), nil) //nolint:gosec // how this call wants it
	return v, err
}

func setPriority(process windows.Handle, kind int32, v uint32) error {
	return windows.NtSetInformationProcess(process, kind, unsafe.Pointer(&v), uint32(unsafe.Sizeof(v))) //nolint:gosec // how this call wants it
}

// Allow implements Starter.
func (*Local) Allow(_ context.Context, services []string) (string, error) {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return "", err
	}
	var commands []string
	for _, name := range services {
		if !serviceWay(name).Denied {
			continue
		}
		sd, err := windows.GetNamedSecurityInfo(name, windows.SE_SERVICE, windows.DACL_SECURITY_INFORMATION)
		if err != nil {
			return "", fmt.Errorf("%s: %w", name, err)
		}
		commands = append(commands, fmt.Sprintf(`sc.exe sdset "%s" "%s"`, name, letRestart(sd, user.User.Sid)))
	}
	return strings.Join(commands, "\n"), nil
}

// letRestart adds to who may do what with a service that sid may see its state,
// start it and stop it.
func letRestart(sd *windows.SECURITY_DESCRIPTOR, sid *windows.SID) string {
	return sd.String() + "(A;;LCRPWP;;;" + sid.String() + ")"
}
