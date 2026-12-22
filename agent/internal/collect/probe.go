package collect

import (
	"context"
	"net"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

// Probe is what a first look at an SSH host gives.
type Probe struct {
	// HostKey is its line for known_hosts, and Fingerprint what to compare with
	// the one the host itself shows.
	HostKey     string `json:"hostKey"`
	Fingerprint string `json:"fingerprint"`
	// LoggedIn is whether it accepted the user and key.
	LoggedIn bool   `json:"loggedIn"`
	Error    string `json:"error,omitempty"`
}

// ProbeSSH asks a host for its key and tries to log in, before anything is
// trusted or saved. It sends no command.
func ProbeSSH(ctx context.Context, address, user string, signer ssh.Signer) (Probe, error) {
	const timeout = 8 * time.Second
	var p Probe
	d := net.Dialer{Timeout: timeout}
	conn, err := d.DialContext(ctx, "tcp", address)
	if err != nil {
		return p, err
	}
	defer func() { _ = conn.Close() }()
	_ = conn.SetDeadline(time.Now().Add(timeout))
	c, chans, reqs, err := ssh.NewClientConn(conn, address, &ssh.ClientConfig{
		User: user,
		Auth: []ssh.AuthMethod{ssh.PublicKeys(signer)},
		HostKeyCallback: func(_ string, _ net.Addr, key ssh.PublicKey) error {
			p.HostKey = knownhosts.Line([]string{knownhosts.Normalize(address)}, key)
			p.Fingerprint = ssh.FingerprintSHA256(key)
			return nil // a person decides, by the fingerprint
		},
	})
	if err != nil {
		if p.HostKey == "" {
			return p, err
		}
		p.Error = err.Error()
		return p, nil
	}
	p.LoggedIn = true
	return p, ssh.NewClient(c, chans, reqs).Close()
}
