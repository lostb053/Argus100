//go:build !windows

// Package winservice is Windows only; systemd does its job elsewhere.
package winservice

import (
	"context"
	"errors"
)

var errWindowsOnly = errors.New("only on Windows; on Linux use install/install-linux.sh")

// Running reports whether Windows started this process as a service.
func Running() bool { return false }

// Run always fails outside Windows.
func Run(func(ctx context.Context) error) error { return errWindowsOnly }

// Install always fails outside Windows.
func Install(string) error { return errWindowsOnly }

// Remove always fails outside Windows.
func Remove() error { return errWindowsOnly }
