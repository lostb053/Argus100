// Package drivereader sets up the small part of the agent that reads external
// drives with administrator rights on Windows, so the agent itself needs none.
//
// It is a copy of this program in Program Files, where a normal user can't
// change it, started by a scheduled task as "-read-drives". It takes no input
// and leaves its report in the same folder.
package drivereader

import "github.com/lostb053/Argus100/agent/internal/elevated"

// State says whether the drive reader can be, needs to be and is set up.
type State struct {
	// Useful is false off Windows, and when the agent has the rights itself.
	Useful bool `json:"useful"`
	On     bool `json:"on"`
}

// ErrDeclined means the Windows prompt was answered with No.
var ErrDeclined = elevated.ErrDeclined
