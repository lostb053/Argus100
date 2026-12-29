package collect

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// hidden runs a console program without a window popping up.
func hidden(ctx context.Context, exe string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, exe, args...) //nolint:gosec // only called with programs and options fixed in this package
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	return cmd
}

// ReadUnits implements UnitReader: every container, and the watched services.
func (l *Local) ReadUnits(ctx context.Context) ([]Unit, error) {
	var units []Unit
	var problem error
	if l.docker.Load() {
		var err error
		units, err = l.containers(ctx)
		if errors.Is(err, errDockerDown) || errors.Is(err, errNoDocker) {
			problem = err
		} else if err != nil {
			return nil, err
		}
	}
	names := notContainers(l.watch, units)
	if len(names) == 0 {
		return units, problem
	}
	// The least access that works, so no administrator rights are needed.
	scm, err := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_CONNECT)
	if err != nil {
		return units, fmt.Errorf("service manager: %w", err)
	}
	defer func() { _ = windows.CloseServiceHandle(scm) }()
	for _, name := range names {
		units = append(units, windowsService(scm, name))
	}
	return units, problem
}

// statsTimeout leaves the services time within the poller's limit.
const statsTimeout = 8 * time.Second

func (l *Local) containers(ctx context.Context) ([]Unit, error) {
	exe, err := exec.LookPath("docker.exe")
	if err != nil {
		return nil, errNoDocker
	}
	ps, err := hidden(ctx, exe, "ps", "-a", "--format", dockerFormat).Output()
	if err != nil {
		return nil, errDockerDown
	}
	units, err := parseDocker(string(ps), "", l.watch)
	if err != nil {
		return nil, err
	}
	// Usage is extra: without it, the containers are still listed.
	stats := l.usage.get(time.Now(), units, func() string {
		sctx, cancel := context.WithTimeout(ctx, statsTimeout)
		defer cancel()
		out, err := hidden(sctx, exe, "stats", "--no-stream", "--format", dockerFormat).Output()
		if err != nil {
			return ""
		}
		return string(out)
	})
	units, err = parseDocker(string(ps), stats, l.watch)
	if err == nil {
		markOutOfMemory(units, outOfMemory(ctx, exe, units))
	}
	return units, err
}

// outOfMemory asks about the containers that were killed, if any.
func outOfMemory(ctx context.Context, exe string, units []Unit) string {
	args := []string{"inspect", "--format", oomFormat}
	for _, u := range units {
		if strings.HasPrefix(u.Detail, "Exited (137)") && len(args) < 50 {
			args = append(args, u.ID)
		}
	}
	if len(args) == 3 {
		return ""
	}
	out, _ := hidden(ctx, exe, args...).Output()
	return string(out)
}

var serviceStates = map[uint32]string{
	windows.SERVICE_STOPPED: "stopped", windows.SERVICE_START_PENDING: "starting",
	windows.SERVICE_STOP_PENDING: "stopping", windows.SERVICE_RUNNING: "running",
	windows.SERVICE_CONTINUE_PENDING: "resuming", windows.SERVICE_PAUSE_PENDING: "pausing",
	windows.SERVICE_PAUSED: "paused",
}

func windowsService(scm windows.Handle, name string) Unit {
	u := Unit{Kind: UnitWindows, Name: name, State: "unknown", Watched: true}
	p, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return u
	}
	h, err := windows.OpenService(scm, p, windows.SERVICE_QUERY_STATUS)
	if err != nil {
		u.Detail = err.Error()
		if errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
			u.State, u.Detail = "not found", ""
		}
		return u
	}
	defer func() { _ = windows.CloseServiceHandle(h) }()
	var st windows.SERVICE_STATUS_PROCESS
	var size uint32
	if err := windows.QueryServiceStatusEx(h, windows.SC_STATUS_PROCESS_INFO, (*byte)(unsafe.Pointer(&st)), uint32(unsafe.Sizeof(st)), &size); err != nil { //nolint:gosec // how this call wants it
		u.Detail = err.Error()
		return u
	}
	u.State = serviceStates[st.CurrentState]
	u.Up = st.CurrentState == windows.SERVICE_RUNNING
	if st.ProcessId != 0 {
		u.Run = strconv.FormatUint(uint64(st.ProcessId), 10)
	}
	return u
}
