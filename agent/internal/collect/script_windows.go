package collect

import (
	"context"
	"os"
	"path/filepath"

	"golang.org/x/sys/windows"
)

// scriptHead has a script stop at the first thing that goes wrong, and scriptEnd
// passes on what the last program said: PowerShell itself would call both a success.
// The mark at the start tells PowerShell that the file is UTF-8.
const (
	scriptHead = "\uFEFF$ErrorActionPreference = 'Stop'; [Console]::OutputEncoding = [Text.UTF8Encoding]::new($false); $LASTEXITCODE = 0\r\n"
	scriptEnd  = "\r\nif ($LASTEXITCODE) { exit $LASTEXITCODE }\r\n"
)

// Script implements Scripter, with PowerShell.
func (*Local) Script(ctx context.Context, script string) (string, error) {
	// A folder that only this user can write to.
	dir, err := os.MkdirTemp("", "argus-fix-")
	if err != nil {
		return "", err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	file := filepath.Join(dir, "fix.ps1")
	if err := os.WriteFile(file, []byte(scriptHead+script+scriptEnd), 0o600); err != nil {
		return "", err
	}
	out := &tailWriter{max: logBytes}
	cmd := hidden(ctx, powershell(), "-NoLogo", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-File", file)
	cmd.Stdout, cmd.Stderr, cmd.WaitDelay = out, out, scriptGrace
	// A job holds the script and all it starts, so that they end together. Ended
	// one by one, a script would go on to its next line in between.
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return "", err
	}
	// What a script leaves running on purpose goes on: closing ends nothing.
	defer func() { _ = windows.CloseHandle(job) }()
	cmd.Cancel = func() error {
		_ = windows.TerminateJobObject(job, 1)
		return cmd.Process.Kill()
	}
	if err := cmd.Start(); err != nil {
		return "", err
	}
	if err := join(job, cmd.Process.Pid); err != nil && ctx.Err() == nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return "", err
	}
	return scriptDone(ctx, out, cmd.Wait())
}

// join puts a program that has just started into a job.
func join(job windows.Handle, pid int) error {
	p, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(pid)) //nolint:gosec // Windows hands it out as one.
	if err != nil {
		return err
	}
	defer func() { _ = windows.CloseHandle(p) }()
	return windows.AssignProcessToJobObject(job, p)
}

func powershell() string { return system("WindowsPowerShell", "v1.0", "powershell.exe") }

// system is a program that comes with Windows, wherever the search path leads.
func system(path ...string) string {
	return filepath.Join(append([]string{os.Getenv("SystemRoot"), "System32"}, path...)...)
}
