package collect

import (
	"context"
	"os/exec"
)

func sh(ctx context.Context, script string) (string, error) {
	out, err := exec.CommandContext(ctx, "/bin/sh", "-c", script).Output() //nolint:gosec // fixed scripts with checked names
	return string(out), err
}

// Ways implements Starter.
func (*Local) Ways(ctx context.Context, ports []Served, units []string) (map[int]Way, map[string]Way, error) {
	out, err := sh(ctx, linuxWaysScript)
	if err != nil {
		return nil, nil, err
	}
	f, err := parseLinuxFacts(out)
	if err != nil {
		return nil, nil, err
	}
	byPort, byUnit := f.ways(ports, units)
	return byPort, byUnit, nil
}

// Start implements Starter.
func (*Local) Start(ctx context.Context, w Way) error {
	script, err := linuxStartScript(w)
	if err != nil {
		return err
	}
	return startError(sh(ctx, script))
}

// Allow implements Starter.
func (*Local) Allow(ctx context.Context, services []string) (string, error) {
	out, err := sh(ctx, linuxAllowScript)
	if err != nil {
		return "", err
	}
	return allowCommand(out, services)
}
