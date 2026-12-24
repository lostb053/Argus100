package collect

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	gops "github.com/shirou/gopsutil/v4/process"
	"golang.org/x/sys/windows"

	"github.com/lostb053/Argus100/agent/internal/elevated"
)

// The agent has no administrator's rights. For the few things that take them it
// starts a copy of itself that does one of them, tells how that went, and ends.
// Windows asks each time whether that may be.

const (
	adminLet  = "let" // and the names of services
	adminEnd  = "end" // and the port and file of a program
	pipeStart = `\\.\pipe\argus-agent-`
	pipeSize  = 256 << 10 // more than the longest command line
	// adminTimeout begins once somebody accepted. It is longer than it takes to end
	// two programs that don't want to, so nothing is ended that nobody starts again.
	adminTimeout = 60 * time.Second
	adminWork    = 30 * time.Second
)

// adminAnswer is what comes back through the pipe.
type adminAnswer struct {
	Error string
	Way   Way // how the program ran that was ended
}

// runElevated is another one in tests, which nobody can answer.
var runElevated = elevated.Run

// CanAsk implements Elevator.
func (*Local) CanAsk() bool { return elevated.CanAsk() }

// Let implements Elevator.
func (*Local) Let(_ context.Context, services []string) error {
	_, err := askAdmin(append([]string{adminLet}, services...))
	return err
}

// TakeOver implements Elevator.
func (*Local) TakeOver(ctx context.Context, w Way) error {
	p, err := readProcesses(ctx)
	if err != nil {
		return err
	}
	_, pid, ok := p.behind(w.Port)
	if !ok {
		return errors.New("it doesn't run right now")
	}
	path := programPath(ctx, pid)
	if path == "" || !strings.EqualFold(filepath.Base(path), w.Name) {
		return errors.New("something else has its port")
	}
	// Before it is ended: this user may not even be able to start it.
	f, err := os.Open(path) //nolint:gosec // only to see whether that works
	if err != nil {
		return err
	}
	_ = f.Close()
	was, err := askAdmin([]string{adminEnd, strconv.Itoa(w.Port), path})
	if err != nil {
		return err
	}
	return startProgram(ctx, was)
}

func askAdmin(what []string) (Way, error) {
	sid, err := ownSID()
	if err != nil {
		return Way{}, err
	}
	name := pipeStart + rand.Text()
	pipe, err := listenOn(name)
	if err != nil {
		return Way{}, fmt.Errorf("preparing to ask: %w", err)
	}
	// Once it is closed, whoever accepts too late does nothing any more.
	defer func() { _ = pipe.Close() }()
	if _, err := runElevated(append([]string{AdminFlag, name, sid}, what...), adminTimeout); err != nil {
		return Way{}, err
	}
	var a adminAnswer
	raw, err := io.ReadAll(pipe)
	if err != nil && !errors.Is(err, windows.ERROR_BROKEN_PIPE) || json.Unmarshal(raw, &a) != nil {
		return Way{}, errors.New("nothing came back from the administrator's side")
	}
	if a.Error != "" {
		return Way{}, errors.New(a.Error)
	}
	return a.Way, nil
}

// listenOn makes a pipe that one program on this computer can write into. It is
// read once that has ended, so nothing ever waits.
func listenOn(name string) (*os.File, error) {
	p, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return nil, err
	}
	h, err := windows.CreateNamedPipe(p, windows.PIPE_ACCESS_INBOUND|windows.FILE_FLAG_FIRST_PIPE_INSTANCE,
		windows.PIPE_TYPE_BYTE|windows.PIPE_NOWAIT|windows.PIPE_REJECT_REMOTE_CLIENTS, 1, 0, pipeSize, 0, nil)
	if err != nil {
		return nil, err
	}
	return os.NewFile(uintptr(h), name), nil
}

// AsAdmin is what the copy with an administrator's rights does.
func AsAdmin(ctx context.Context, args []string) error {
	if len(args) < 3 || !strings.HasPrefix(args[0], pipeStart) {
		return errors.New("only for the agent itself")
	}
	pipe, err := answerOn(args[0])
	if err != nil {
		return fmt.Errorf("whoever asked is gone: %w", err)
	}
	defer func() { _ = pipe.Close() }()
	ctx, cancel := context.WithTimeout(ctx, adminWork)
	defer cancel()
	var a adminAnswer
	switch sid, what := args[1], args[2:]; {
	case what[0] == adminLet:
		err = letAll(what[1:], sid)
	case what[0] == adminEnd && len(what) == 3:
		a.Way, err = endForeign(ctx, what[1], what[2], sid)
	default:
		err = errWay
	}
	if err != nil {
		a.Error = err.Error()
	}
	raw, wrong := json.Marshal(a)
	if wrong == nil {
		_, wrong = pipe.Write(raw)
	}
	return errors.Join(err, wrong)
}

// answerOn opens the pipe without lending its other end any rights.
func answerOn(name string) (*os.File, error) {
	p, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return nil, err
	}
	h, err := windows.CreateFile(p, windows.GENERIC_WRITE, 0, nil, windows.OPEN_EXISTING, windows.SECURITY_SQOS_PRESENT|windows.SECURITY_ANONYMOUS, 0)
	if err != nil {
		return nil, err
	}
	return os.NewFile(uintptr(h), name), nil
}

// letAll lets a user start and stop services. What others may do stays.
func letAll(services []string, sid string) error {
	if _, err := windows.StringToSid(sid); err != nil {
		return err
	}
	for _, name := range services {
		sd, err := windows.GetNamedSecurityInfo(name, windows.SE_SERVICE, windows.DACL_SECURITY_INFORMATION)
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		next, err := windows.SecurityDescriptorFromString(letRestart(sd, sid))
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		dacl, _, err := next.DACL()
		if err == nil {
			err = windows.SetNamedSecurityInfo(name, windows.SE_SERVICE, windows.DACL_SECURITY_INFORMATION, nil, nil, dacl, nil)
		}
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
	}
	return nil
}

// systemUsers are the accounts of Windows itself: SYSTEM, and those for services.
var systemUsers = []string{"S-1-5-18", "S-1-5-19", "S-1-5-20"}

// endForeign ends the program behind a port, and returns how it was started.
// It has to be the expected one, and that of Windows or of whoever asks: those
// of other people are left alone.
func endForeign(ctx context.Context, port, path, sid string) (Way, error) {
	n, err := strconv.Atoi(port)
	if err != nil {
		return Way{}, errWay
	}
	p, err := readProcesses(ctx)
	if err != nil {
		return Way{}, err
	}
	service, pid, ok := p.behind(n)
	switch {
	case !ok || !samePath(programPath(ctx, pid), path):
		return Way{}, errors.New("it isn't the same program any more")
	case service != "":
		return Way{}, fmt.Errorf("it belongs to the service %s", service)
	case within(filepath.Dir(system32()), path):
		return Way{}, errors.New("it is a part of Windows")
	}
	owner, err := ownerOf(pid)
	if err != nil {
		return Way{}, fmt.Errorf("finding out whose it is: %w", err)
	}
	if owner != sid && !slices.Contains(systemUsers, owner) {
		return Way{}, errors.New("it belongs to somebody else who uses this computer")
	}
	w := Way{Kind: WayProgram, Name: filepath.Base(path), Path: path, Port: n}
	its := gops.Process{Pid: int32(pid)} //nolint:gosec // a process ID
	if w.Line, err = its.CmdlineWithContext(ctx); err == nil {
		w.Dir, err = its.CwdWithContext(ctx)
	}
	if err != nil || w.Line == "" || w.Dir == "" {
		// Another folder can mean another database.
		return Way{}, errors.New("there is no telling how it was started")
	}
	// The first one may only look after the one that listens.
	for _, one := range slices.Compact([]uint32{pid, p.listeners[n]}) {
		if err := endProcess(ctx, one); err != nil {
			return Way{}, err
		}
	}
	return w, nil
}

func within(dir, path string) bool {
	return strings.HasPrefix(strings.ToLower(filepath.Clean(path)), strings.ToLower(filepath.Clean(dir))+`\`)
}

func ownerOf(pid uint32) (string, error) {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return "", err
	}
	defer func() { _ = windows.CloseHandle(h) }()
	var its windows.Token
	if err := windows.OpenProcessToken(h, windows.TOKEN_QUERY, &its); err != nil {
		return "", err
	}
	defer func() { _ = its.Close() }()
	user, err := its.GetTokenUser()
	if err != nil {
		return "", err
	}
	return user.User.Sid.String(), nil
}
