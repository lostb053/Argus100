package collect

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"
)

// Scripter runs scripts that people wrote: with PowerShell on Windows, and with the
// shell elsewhere. It returns the end of what was printed. The error is ErrScript
// if the script itself says that it failed.
type Scripter interface {
	Script(ctx context.Context, script string) (string, error)
}

// scriptGrace is how long to wait for the output of what a script has started and
// left running, once the script itself is over.
const scriptGrace = 2 * time.Second

// tailWriter keeps the end of what is written to it.
type tailWriter struct {
	max  int
	text []byte
}

func (t *tailWriter) Write(p []byte) (int, error) {
	t.text = append(t.text, p...)
	if over := len(t.text) - t.max; over > t.max { // not for every line
		t.text = append([]byte(nil), t.text[over:]...)
	}
	return len(p), nil
}

func (t *tailWriter) String() string { return readable(string(t.text)) }

// ErrScript means that a script ran and said that it failed.
var ErrScript = errors.New("the script failed")

// LastLine is the last line of an output that says something.
func LastLine(out string) string {
	out = strings.TrimSpace(out)
	return strings.TrimSpace(out[strings.LastIndexByte(out, '\n')+1:])
}

func scriptDone(ctx context.Context, out *tailWriter, err error) (string, error) {
	var exit *exec.ExitError
	switch {
	case ctx.Err() != nil:
		err = ctx.Err()
	case errors.Is(err, exec.ErrWaitDelay):
		err = nil // it is over, and what it started goes on
	case errors.As(err, &exit):
		err = fmt.Errorf("%w with code %d", ErrScript, exit.ExitCode())
	}
	return out.String(), err
}

// Script implements Scripter. Others can use the connection meanwhile: a script may
// take minutes.
func (s *SSH) Script(ctx context.Context, script string) (string, error) {
	sess, err := s.session(ctx)
	if err != nil {
		return "", err
	}
	defer func() { _ = sess.Close() }()
	out := &tailWriter{max: logBytes}
	// Both at once would write to it at the same time, so the shell joins them.
	sess.Stdout, sess.Stderr = out, &bytes.Buffer{}
	done := make(chan error, 1)
	go func() { done <- sess.Run(shellCommand("exec 2>&1\n" + script)) }()
	select {
	case err = <-done:
	case <-ctx.Done():
		_ = sess.Signal(ssh.SIGKILL)
		_ = sess.Close()
		return "", ctx.Err() // it may still be writing
	}
	var exit *ssh.ExitError
	if errors.As(err, &exit) {
		err = fmt.Errorf("%w with code %d", ErrScript, exit.ExitStatus())
	}
	return out.String(), err
}
