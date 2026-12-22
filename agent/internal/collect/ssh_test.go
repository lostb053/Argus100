package collect

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/binary"
	"encoding/pem"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

// testServer is a minimal SSH server that answers every exec request with
// sampleOutput. It accepts one client key.
type testServer struct {
	addr  string
	l     net.Listener
	execs atomic.Int32
	// onSession, if set, answers session requests instead.
	onSession func(ssh.NewChannel)
}

func newTestServer(t *testing.T, hostKey ssh.Signer, clientKey ssh.PublicKey) *testServer {
	t.Helper()
	return newTestServerWith(t, hostKey, clientKey, nil)
}

func newTestServerWith(t *testing.T, hostKey ssh.Signer, clientKey ssh.PublicKey, onSession func(ssh.NewChannel)) *testServer {
	t.Helper()
	cfg := &ssh.ServerConfig{
		PublicKeyCallback: func(_ ssh.ConnMetadata, k ssh.PublicKey) (*ssh.Permissions, error) {
			if string(k.Marshal()) == string(clientKey.Marshal()) {
				return nil, nil
			}
			return nil, os.ErrPermission
		},
	}
	cfg.AddHostKey(hostKey)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := &testServer{addr: l.Addr().String(), l: l, onSession: onSession}
	t.Cleanup(func() { _ = l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			go s.serve(c, cfg)
		}
	}()
	return s
}

func (s *testServer) serve(c net.Conn, cfg *ssh.ServerConfig) {
	_, chans, reqs, err := ssh.NewServerConn(c, cfg)
	if err != nil {
		return
	}
	go ssh.DiscardRequests(reqs)
	for nc := range chans {
		if s.onSession != nil {
			s.onSession(nc)
			continue
		}
		ch, creqs, err := nc.Accept()
		if err != nil {
			continue
		}
		go func() {
			defer func() { _ = ch.Close() }()
			for r := range creqs {
				if r.Type != "exec" {
					_ = r.Reply(false, nil)
					continue
				}
				_ = r.Reply(true, nil)
				s.execs.Add(1)
				_, _ = ch.Write([]byte(sampleOutput))
				status := make([]byte, 4)
				binary.BigEndian.PutUint32(status, 0)
				_, _ = ch.SendRequest("exit-status", false, status)
				return
			}
		}()
	}
}

type keys struct {
	hostSigner ssh.Signer
	clientPub  ssh.PublicKey
	keyFile    string
	dir        string
}

func newKeys(t *testing.T) keys {
	t.Helper()
	dir := t.TempDir()
	_, hostPriv, _ := ed25519.GenerateKey(rand.Reader)
	hostSigner, err := ssh.NewSignerFromKey(hostPriv)
	if err != nil {
		t.Fatal(err)
	}
	clientPubRaw, clientPriv, _ := ed25519.GenerateKey(rand.Reader)
	block, err := ssh.MarshalPrivateKey(clientPriv, "")
	if err != nil {
		t.Fatal(err)
	}
	keyFile := filepath.Join(dir, "id_ed25519")
	if err := os.WriteFile(keyFile, pem.EncodeToMemory(block), 0o600); err != nil {
		t.Fatal(err)
	}
	clientPub, _ := ssh.NewPublicKey(clientPubRaw)
	return keys{hostSigner, clientPub, keyFile, dir}
}

func writeKnownHosts(t *testing.T, dir, addr string, key ssh.PublicKey) string {
	t.Helper()
	path := filepath.Join(dir, "known_hosts")
	line := knownhosts.Line([]string{knownhosts.Normalize(addr)}, key)
	if err := os.WriteFile(path, []byte(line+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestSSHCollect(t *testing.T) {
	k := newKeys(t)
	srv := newTestServer(t, k.hostSigner, k.clientPub)
	kh := writeKnownHosts(t, k.dir, srv.addr, k.hostSigner.PublicKey())

	c, err := NewSSH(SSHConfig{Address: srv.addr, User: "u", KeyFile: k.keyFile, KnownHostsFile: kh})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	for i := 0; i < 2; i++ { // second call reuses the connection
		s, err := c.Collect(ctx)
		if err != nil {
			t.Fatalf("collect %d: %v", i, err)
		}
		if s.Host.Hostname != "debian" || s.Source != SourceSSH {
			t.Fatalf("snapshot = %+v", s)
		}
	}
	if n := srv.execs.Load(); n != 2 {
		t.Errorf("execs = %d", n)
	}
}

func TestSSHRefusesChangedHostKey(t *testing.T) {
	k := newKeys(t)
	srv := newTestServer(t, k.hostSigner, k.clientPub)
	// known_hosts holds a different key for this address.
	_, otherPriv, _ := ed25519.GenerateKey(rand.Reader)
	other, _ := ssh.NewSignerFromKey(otherPriv)
	kh := writeKnownHosts(t, k.dir, srv.addr, other.PublicKey())

	c, err := NewSSH(SSHConfig{Address: srv.addr, User: "u", KeyFile: k.keyFile, KnownHostsFile: kh})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	_, err = c.Collect(context.Background())
	if err == nil || !strings.Contains(err.Error(), "handshake") {
		t.Fatalf("err = %v, want a handshake failure", err)
	}
	if srv.execs.Load() != 0 {
		t.Error("command ran despite a changed host key")
	}
}

func TestSSHUnknownHost(t *testing.T) {
	k := newKeys(t)
	kh := writeKnownHosts(t, k.dir, "10.9.9.9:22", k.hostSigner.PublicKey())
	_, err := NewSSH(SSHConfig{Address: "127.0.0.1:2222", User: "u", KeyFile: k.keyFile, KnownHostsFile: kh})
	if err == nil || !strings.Contains(err.Error(), "not in") {
		t.Fatalf("err = %v, want not-in-known_hosts", err)
	}
}

func TestSSHRedialsAfterDrop(t *testing.T) {
	k := newKeys(t)
	srv := newTestServer(t, k.hostSigner, k.clientPub)
	kh := writeKnownHosts(t, k.dir, srv.addr, k.hostSigner.PublicKey())
	c, err := NewSSH(SSHConfig{Address: srv.addr, User: "u", KeyFile: k.keyFile, KnownHostsFile: kh})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	ctx := context.Background()
	if _, err := c.Collect(ctx); err != nil {
		t.Fatal(err)
	}
	// Kill the transport underneath the collector, as a server reboot would.
	c.mu.Lock()
	_ = c.client.Close()
	c.mu.Unlock()
	if _, err := c.Collect(ctx); err != nil {
		t.Fatalf("collect after drop: %v", err)
	}
}
