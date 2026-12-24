package drivereader

import (
	"context"
	"encoding/binary"
	"encoding/xml"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unicode/utf16"

	"golang.org/x/sys/windows"

	"github.com/lostb053/Argus100/agent/internal/collect"
	"github.com/lostb053/Argus100/agent/internal/elevated"
)

const (
	taskName = "argus-agent drives"
	exeName  = "argus-agent-drives.exe"
	// The options Ask starts this program with, see main.
	installFlag = "-install-drive-reader"
	removeFlag  = "-remove-drive-reader"

	firstRunTimeout = 60 * time.Second
	askTimeout      = 90 * time.Second // longer, for what comes before the first run
)

// Now looks at what is set up.
func Now() State {
	s := State{Useful: !windows.GetCurrentProcessToken().IsElevated()}
	if dir, err := collect.DriveReaderDir(); err == nil {
		_, err = os.Stat(filepath.Join(dir, exeName))
		s.On = err == nil
	}
	return s
}

// Read is what the scheduled task runs.
func Read(ctx context.Context) error { return collect.WriteDrives(ctx) }

// Install copies this program to Program Files, schedules it, and waits for its
// first report. It needs an administrator.
func Install() error {
	if err := needAdmin(); err != nil {
		return err
	}
	dir, err := collect.DriveReaderDir()
	if err != nil {
		return err
	}
	report, err := collect.DriveReportFile()
	if err != nil {
		return err
	}
	self, err := os.Executable()
	if err != nil {
		return err
	}
	program, err := os.ReadFile(self) //nolint:gosec // this program
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil { //nolint:gosec // Windows: takes the permissions of Program Files
		return err
	}
	exe := filepath.Join(dir, exeName)
	if err := os.WriteFile(exe, program, 0o755); err != nil { //nolint:gosec // likewise
		return err
	}
	if err := os.Remove(report); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	task := filepath.Join(dir, "task.xml")
	if err := os.WriteFile(task, utf16File(taskXML(exe)), 0o644); err != nil { //nolint:gosec // likewise
		return err
	}
	defer func() { _ = os.Remove(task) }()
	if err := schtasks("/Create", "/F", "/TN", taskName, "/XML", task); err != nil {
		return err
	}
	if err := schtasks("/Run", "/TN", taskName); err != nil {
		return err
	}
	for end := time.Now().Add(firstRunTimeout); time.Now().Before(end); time.Sleep(250 * time.Millisecond) {
		if _, err := os.Stat(report); err == nil {
			return nil
		}
	}
	return errors.New("the drive reader is set up but has not reported")
}

// Remove undoes Install. It needs an administrator.
func Remove() error {
	if err := needAdmin(); err != nil {
		return err
	}
	dir, err := collect.DriveReaderDir()
	if err != nil {
		return err
	}
	_ = schtasks("/End", "/TN", taskName) // fails when it is not running
	if err := schtasks("/Delete", "/F", "/TN", taskName); err != nil {
		return err
	}
	// Its program can stay locked for a moment after it ends.
	for range 20 {
		if err = os.RemoveAll(dir); err == nil {
			return nil
		}
		time.Sleep(250 * time.Millisecond)
	}
	return err
}

func needAdmin() error {
	if !windows.GetCurrentProcessToken().IsElevated() {
		return errors.New("this needs an administrator's terminal")
	}
	return nil
}

func schtasks(args ...string) error {
	sys, err := windows.GetSystemDirectory()
	if err != nil {
		return err
	}
	cmd := exec.Command(filepath.Join(sys, "schtasks.exe"), args...) //nolint:gosec // Windows' own, with fixed options
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("schtasks %s: %w: %s", args[0], err, strings.TrimSpace(string(out)))
	}
	return nil
}

// taskXML runs exe as SYSTEM every half hour, as often as the agent looks at
// drives. S-1-5-18 is SYSTEM, whatever the language of Windows.
func taskXML(exe string) string {
	var path strings.Builder
	_ = xml.EscapeText(&path, []byte(exe)) // a strings.Builder never fails
	return `<?xml version="1.0" encoding="UTF-16"?>
<Task version="1.2" xmlns="http://schemas.microsoft.com/windows/2004/02/mit/task">
  <RegistrationInfo><Description>Reads the health of external drives for Argus Agent.</Description></RegistrationInfo>
  <Triggers>
    <TimeTrigger>
      <Repetition><Interval>PT30M</Interval></Repetition>
      <StartBoundary>2026-01-01T00:00:00</StartBoundary>
    </TimeTrigger>
    <BootTrigger><Delay>PT30S</Delay></BootTrigger>
  </Triggers>
  <Principals><Principal id="Author"><UserId>S-1-5-18</UserId><RunLevel>HighestAvailable</RunLevel></Principal></Principals>
  <Settings>
    <MultipleInstancesPolicy>IgnoreNew</MultipleInstancesPolicy>
    <DisallowStartIfOnBatteries>false</DisallowStartIfOnBatteries>
    <StopIfGoingOnBatteries>false</StopIfGoingOnBatteries>
    <StartWhenAvailable>true</StartWhenAvailable>
    <ExecutionTimeLimit>PT5M</ExecutionTimeLimit>
  </Settings>
  <Actions Context="Author"><Exec><Command>` + path.String() + `</Command><Arguments>-read-drives</Arguments></Exec></Actions>
</Task>
`
}

func utf16File(s string) []byte {
	b := []byte{0xFF, 0xFE}
	for _, u := range utf16.Encode([]rune(s)) {
		b = binary.LittleEndian.AppendUint16(b, u)
	}
	return b
}

// Ask shows the Windows administrator prompt and, if it is accepted, sets the
// drive reader up or removes it. It returns when that is done.
func Ask(on bool) error {
	option := removeFlag
	if on {
		option = installFlag
	}
	code, err := elevated.Run([]string{option}, askTimeout)
	switch {
	case errors.Is(err, elevated.ErrSlow):
		return errors.New("setting up the drive reader is taking too long")
	case err != nil:
		return err
	case code != 0:
		return fmt.Errorf("that failed; run this program with %s in an administrator's terminal to see why", option)
	}
	return nil
}
