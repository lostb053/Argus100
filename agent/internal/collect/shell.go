package collect

import "strings"

// shellCommand has script run by sh, whatever the user's login shell is: zsh
// and fish read some of it differently.
func shellCommand(script string) string { return "exec /bin/sh -c " + quote(script) }

// quote makes any text one word for a shell.
func quote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }
