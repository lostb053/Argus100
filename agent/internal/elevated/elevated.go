// Package elevated runs this program once more with an administrator's rights,
// for something that somebody at this computer has just asked for. Windows shows
// its own prompt each time, so the agent itself needs none of those rights.
package elevated

import "errors"

// ErrDeclined means the Windows prompt was answered with No.
var ErrDeclined = errors.New("not allowed: the Windows prompt was declined")
