//go:build !windows

// Package autostart is Windows only; elsewhere the agent is a service.
package autostart

import "errors"

// On is always false outside Windows.
func On() (bool, error) { return false, nil }

// Set always fails outside Windows.
func Set(bool, string) error { return errors.New("only on Windows") }
