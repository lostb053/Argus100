package collect

import (
	"context"
	"errors"
	"strings"
	"syscall"

	"golang.org/x/crypto/ssh/knownhosts"
)

// Failure kinds, as reported by FailureKind.
const (
	FailUnreachable = "unreachable" // no TCP connection: the host or the network is down
	FailRefused     = "refused"     // the host answered, but nothing listens on the SSH port
	FailHostKey     = "hostkey"     // the host key is not the one in known_hosts
	FailAuth        = "auth"        // the key or token was not accepted
	FailHandshake   = "handshake"   // connected, but SSH could not be set up
	FailDropped     = "dropped"     // an established connection broke
	FailTimeout     = "timeout"     // connected, but no complete answer in time
	FailCommand     = "command"     // the remote script failed
	FailOther       = "other"       // anything else, such as an unreadable answer
)

// stage says which step of the SSH route an error came from.
type stage string

const (
	stageDial      stage = "dial"
	stageHandshake stage = "handshake"
	stageSession   stage = "session"
	stageRun       stage = "run"
	stageCommand   stage = "command"
	stageAuth      stage = "auth"
)

// stageError adds the step to an SSH route error.
type stageError struct {
	stage stage
	err   error
}

func (e *stageError) Error() string { return string(e.stage) + ": " + e.err.Error() }
func (e *stageError) Unwrap() error { return e.err }

// wsaConnRefused is what Windows returns; syscall.ECONNREFUSED does not match it.
const wsaConnRefused = syscall.Errno(10061)

// FailureKind sorts a collection error into one of the Fail constants, or
// returns "" for nil.
func FailureKind(err error) string {
	if err == nil {
		return ""
	}
	var se *stageError
	if !errors.As(err, &se) {
		if errors.Is(err, context.DeadlineExceeded) {
			return FailTimeout
		}
		return FailOther
	}
	switch se.stage {
	case stageDial:
		if errors.Is(err, syscall.ECONNREFUSED) || errors.Is(err, wsaConnRefused) {
			return FailRefused
		}
		return FailUnreachable
	case stageHandshake:
		var keyErr *knownhosts.KeyError
		switch {
		case errors.As(err, &keyErr):
			return FailHostKey
		case strings.Contains(err.Error(), "unable to authenticate"): // x/crypto/ssh has no typed error for it
			return FailAuth
		}
		return FailHandshake
	case stageSession, stageRun:
		return FailDropped
	case stageCommand:
		return FailCommand
	case stageAuth:
		return FailAuth
	}
	return FailOther
}
