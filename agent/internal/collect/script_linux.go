package collect

import (
	"context"
	"os/exec"
	"syscall"
)

// Script implements Scripter, with the shell.
func (*Local) Script(ctx context.Context, script string) (string, error) {
	out := &tailWriter{max: logBytes}
	cmd := exec.CommandContext(ctx, "/bin/sh", "-c", script) //nolint:gosec // written by whoever sits at this computer, to be run
	cmd.Stdout, cmd.Stderr, cmd.WaitDelay = out, out, scriptGrace
	// In a group of its own, so that all of it ends when it takes too long.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	return scriptDone(ctx, out, cmd.Run())
}
