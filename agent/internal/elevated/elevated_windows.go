package elevated

import (
	"errors"
	"fmt"
	"os"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// shellExecuteInfo is SHELLEXECUTEINFOW.
type shellExecuteInfo struct {
	size         uint32
	mask         uint32
	hwnd         windows.Handle
	verb         *uint16
	file         *uint16
	parameters   *uint16
	directory    *uint16
	show         int32
	instApp      windows.Handle
	idList       uintptr
	class        *uint16
	keyClass     windows.Handle
	hotKey       uint32
	iconOrScreen windows.Handle
	process      windows.Handle
}

const seeMaskNoCloseProcess = 0x40

var shellExecuteEx = windows.NewLazySystemDLL("shell32.dll").NewProc("ShellExecuteExW")

// ErrSlow means that it isn't done in time. It may still be going on.
var ErrSlow = errors.New("that is taking too long")

// CanAsk reports whether there is a need to ask, and somebody who sees it.
func CanAsk() bool {
	var session uint32
	err := windows.ProcessIdToSessionId(windows.GetCurrentProcessId(), &session)
	return err == nil && session != 0 && !windows.GetCurrentProcessToken().IsElevated()
}

// Run starts this program with args as an administrator, once somebody accepts
// that, and
// waits until it ends, but not longer than within from then on.
func Run(args []string, within time.Duration) (code uint32, err error) {
	self, err := os.Executable()
	if err != nil {
		return 0, err
	}
	verb, err1 := windows.UTF16PtrFromString("runas")
	file, err2 := windows.UTF16PtrFromString(self)
	line, err3 := windows.UTF16PtrFromString(windows.ComposeCommandLine(args))
	if err := errors.Join(err1, err2, err3); err != nil {
		return 0, err
	}
	info := shellExecuteInfo{mask: seeMaskNoCloseProcess, verb: verb, file: file, parameters: line, show: windows.SW_HIDE}
	info.size = uint32(unsafe.Sizeof(info))
	if ok, _, err := shellExecuteEx.Call(uintptr(unsafe.Pointer(&info))); ok == 0 { //nolint:gosec // how this call takes its options
		if errors.Is(err, windows.ERROR_CANCELLED) {
			return 0, ErrDeclined
		}
		return 0, fmt.Errorf("ask for administrator rights: %w", err)
	}
	defer func() { _ = windows.CloseHandle(info.process) }()
	if ev, err := windows.WaitForSingleObject(info.process, uint32(within.Milliseconds())); err != nil || ev != windows.WAIT_OBJECT_0 { //nolint:gosec // it is short
		return 0, ErrSlow
	}
	err = windows.GetExitCodeProcess(info.process, &code)
	return code, err
}
