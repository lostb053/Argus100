//go:build !windows

package drivereader

import (
	"context"
	"errors"
)

var errWindowsOnly = errors.New("only on Windows; on Linux add the sudoers rule from the README")

// Now returns a State that is never useful outside Windows.
func Now() State { return State{} }

// Ask always fails outside Windows.
func Ask(bool) error { return errWindowsOnly }

// Install always fails outside Windows.
func Install() error { return errWindowsOnly }

// Remove always fails outside Windows.
func Remove() error { return errWindowsOnly }

// Read always fails outside Windows.
func Read(context.Context) error { return errWindowsOnly }
