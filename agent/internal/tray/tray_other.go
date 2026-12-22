//go:build !windows

// Package tray is Windows only; on other systems Run reports that.
package tray

import (
	"context"
	"errors"
	"log/slog"

	"github.com/lostb053/Argus100/agent/internal/collect"
	"github.com/lostb053/Argus100/agent/internal/health"
)

// Options mirrors the Windows build so callers compile everywhere.
type Options struct {
	Version   string
	PageURL   string
	ConfigDir string
	LogFile   string
	HostNames []string
	Snapshots func() []collect.Snapshot
	Services  func() []health.Problem
	Serve     func(ctx context.Context) error
	Check     func() error
	Open      func()
	OpenNow   bool
	Log       *slog.Logger
}

// Supported reports whether this build can show a tray icon.
const Supported = false

// Run always fails outside Windows.
func Run(Options) error {
	return errors.New("tray mode is only available on Windows; run without -tray")
}
