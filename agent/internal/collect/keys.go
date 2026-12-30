package collect

import (
	"context"
	"errors"
	"strings"
)

// KeyWriter changes which SSH keys a machine lets in as the user that the agent
// logs in as.
type KeyWriter interface {
	// WriteKeys takes out every line of authorized_keys that has one of these
	// marks, and then adds the lines.
	WriteKeys(ctx context.Context, marks, lines []string) error
}

const keysWritten = "argus-keys-written"

// keysScript never leaves half a file behind: that would lock everybody out.
func keysScript(marks, lines []string) string {
	var b strings.Builder
	b.WriteString(`set -e
umask 077
f="$HOME/.ssh/authorized_keys"
mkdir -p "$HOME/.ssh"
if [ -L "$f" ]; then f=$(readlink -f "$f"); fi
[ -e "$f" ] || : > "$f"
t=$(mktemp "$(dirname "$f")/.argus.XXXXXX")
trap 'rm -f "$t"' EXIT
`)
	if len(marks) == 0 {
		b.WriteString(`cat "$f" > "$t"` + "\n")
	} else {
		b.WriteString("grep -vF")
		for _, m := range marks {
			b.WriteString(" -e " + quote(m))
		}
		b.WriteString(` "$f" > "$t" || [ $? -eq 1 ]` + "\n")
	}
	b.WriteString(`if [ -n "$(tail -c 1 "$t")" ]; then echo >> "$t"; fi` + "\n")
	for _, l := range lines {
		b.WriteString("printf '%s\\n' " + quote(l) + ` >> "$t"` + "\n")
	}
	b.WriteString(`mv -f "$t" "$f"` + "\necho " + keysWritten + "\n")
	return b.String()
}

// WriteKeys implements KeyWriter.
func (s *SSH) WriteKeys(ctx context.Context, marks, lines []string) error {
	out, err := s.run(ctx, keysScript(marks, lines))
	if err != nil {
		return err
	}
	if !strings.Contains(out, keysWritten) { // such as a login that may only run one command
		return errors.New("the login there doesn't allow that")
	}
	return nil
}
