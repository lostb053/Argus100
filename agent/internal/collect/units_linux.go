package collect

import (
	"context"
	"os/exec"
)

// ReadUnits implements UnitReader.
func (l *Local) ReadUnits(ctx context.Context) ([]Unit, error) {
	out, err := exec.CommandContext(ctx, "/bin/sh", "-c", linuxUnitsScript(l.watch, l.docker.Load())).Output() //nolint:gosec // watch names are checked by the config
	if err != nil {
		return nil, err
	}
	return parseLinuxUnits(string(out), l.watch)
}

// localState is what the collector remembers between its rounds: here, nothing.
type localState struct{}
