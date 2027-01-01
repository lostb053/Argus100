//go:build !windows

package agent

import (
	"os"
	"syscall"
)

// replace runs the new program in place of this one, in the same process, so
// the terminal or systemd doesn't notice.
func replace() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	return syscall.Exec(exe, os.Args, os.Environ()) //nolint:gosec // this program, with the arguments it was started with
}
