// Package licences holds the licences of the libraries built into the agent.
package licences

import _ "embed" // for the text

//go:generate go run ./gen

// Text lists every library with its licence. Regenerate it with "go generate
// ./internal/licences" after changing go.mod; CI checks that it is current.
//
//go:embed licences.txt
var Text string
