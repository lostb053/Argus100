package tray

import "errors"

// ErrRestart is returned by Run when Restart was chosen, and by Serve to ask for one. By then the agent has
// stopped and released its ports, so the caller can start a new copy.
var ErrRestart = errors.New("restart requested")
