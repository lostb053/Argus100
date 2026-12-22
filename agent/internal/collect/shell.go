package collect

import "strings"

// shellCommand has script run by sh, whatever the user's login shell is: zsh
// and fish read some of it differently.
func shellCommand(script string) string {
	return "exec /bin/sh -c '" + strings.ReplaceAll(script, "'", `'\''`) + "'"
}
