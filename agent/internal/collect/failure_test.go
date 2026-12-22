package collect

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

// quickSSH returns a collector with a short time limit for srv, trusting hostKey.
func quickSSH(t *testing.T, k keys, addr string, hostKey ssh.PublicKey) *SSH {
	t.Helper()
	s, err := NewSSH(SSHConfig{
		Address: addr, User: "u", KeyFile: k.keyFile, DialTimeout: 500 * time.Millisecond,
		KnownHostsFile: writeKnownHosts(t, t.TempDir(), addr, hostKey),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func TestSSHFailureKinds(t *testing.T) {
	k, other := newKeys(t), newKeys(t)
	host := k.hostSigner.PublicKey()

	closed, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	refused := closed.Addr().String()
	_ = closed.Close()
	good := newTestServer(t, k.hostSigner, k.clientPub).addr
	noAuth := newTestServer(t, k.hostSigner, other.clientPub).addr
	noSessions := newTestServerWith(t, k.hostSigner, k.clientPub, func(nc ssh.NewChannel) {
		_ = nc.Reject(ssh.ResourceShortage, "no")
	}).addr

	for _, tc := range []struct {
		want, addr string
		hostKey    ssh.PublicKey
	}{
		{"", good, host},
		{FailRefused, refused, host},
		{FailHostKey, good, other.hostSigner.PublicKey()},
		{FailAuth, noAuth, host},
		{FailDropped, noSessions, host},
	} {
		t.Run("kind "+tc.want, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_, err := quickSSH(t, k, tc.addr, tc.hostKey).Collect(ctx)
			if got := FailureKind(err); got != tc.want {
				t.Errorf("kind = %q (%v), want %q", got, err, tc.want)
			}
		})
	}
}

// A connection whose other end goes silent must not outlive its time limit.
func TestSilentServerDoesNotHang(t *testing.T) {
	k := newKeys(t)
	srv := newTestServerWith(t, k.hostSigner, k.clientPub, func(ssh.NewChannel) {}) // never answers
	s := quickSSH(t, k, srv.addr, k.hostSigner.PublicKey())
	start := time.Now()
	_, err := s.Collect(context.Background())
	if FailureKind(err) != FailDropped {
		t.Errorf("err = %v", err)
	}
	if took := time.Since(start); took > 4*time.Second {
		t.Errorf("took %v", took)
	}
	if s.Connects() != 2 {
		t.Errorf("connects = %d, want 2 (one redial)", s.Connects())
	}
}

func TestOtherFailureKinds(t *testing.T) {
	for want, err := range map[string]error{
		"":              nil,
		FailTimeout:     context.DeadlineExceeded,
		FailOther:       errors.New("bad output"),
		FailCommand:     &stageError{stageCommand, errors.New("exit 1")},
		FailUnreachable: &stageError{stageDial, errors.New("no route to host")},
		FailHandshake:   &stageError{stageHandshake, errors.New("EOF")},
	} {
		if got := FailureKind(err); got != want {
			t.Errorf("FailureKind(%v) = %q, want %q", err, got, want)
		}
	}
}
