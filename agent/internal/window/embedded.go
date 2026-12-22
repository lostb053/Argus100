//go:build window

package window

import _ "embed"

// CI builds desktop/ and puts it here before it builds the agent.
//
//go:embed window.zip
var embedded []byte
