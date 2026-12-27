package collect

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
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
	// With what it has started, which would go on otherwise.
	cmd.Cancel = func() error {
		all := hidden(context.WithoutCancel(ctx), system("taskkill.exe"), "/T", "/F", "/PID", strconv.Itoa(cmd.Process.Pid))
		if err := all.Run(); err != nil {
			return cmd.Process.Kill()
		}
		return nil
	}
	return scriptDone(ctx, out, cmd.Run())
}

func powershell() string { return system("WindowsPowerShell", "v1.0", "powershell.exe") }

// system is a program that comes with Windows, wherever the search path leads.
func system(path ...string) string {
	return filepath.Join(append([]string{os.Getenv("SystemRoot"), "System32"}, path...)...)
}
