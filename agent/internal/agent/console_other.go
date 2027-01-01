//go:build !windows

package agent

// AttachConsole is only needed on Windows.
func AttachConsole() {}

func leaveConsole() {}
