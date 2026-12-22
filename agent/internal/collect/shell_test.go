package collect

import "testing"

func TestShellCommandQuotes(t *testing.T) {
	if got, want := shellCommand("echo 'a b'"), `exec /bin/sh -c 'echo '\''a b'\'''`; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}
