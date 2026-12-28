package collect

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

// SSHConfig says how to reach a remote Linux host.
type SSHConfig struct {
	Address        string        // host:port
	User           string        //
	KeyFile        string        // unencrypted private key
	KnownHostsFile string        // the host's key must already be listed here
	Key            []byte        // used when KeyFile is not there
	HostKey        []byte        // lines of known_hosts, used when KnownHostsFile doesn't know the host
	DialTimeout    time.Duration //
	Watch          []string      // containers and services that should always be running
	Docker         *atomic.Bool  // list containers while true
}

// SSH collects metrics from a remote Linux host over one long-lived SSH
// connection, redialling when it drops.
type SSH struct {
	cfg       SSHConfig
	clientCfg *ssh.ClientConfig

	mu     sync.Mutex
	client *ssh.Client
	conn   net.Conn // the connection under client

	connects atomic.Int64
}

// Connects returns how many SSH connections have been set up so far. More than
// one means an earlier connection was lost.
func (s *SSH) Connects() int64 { return s.connects.Load() }

// NewSSH validates the key and known_hosts files and returns a collector. It
// does not connect yet.
func NewSSH(cfg SSHConfig) (*SSH, error) {
	if cfg.DialTimeout <= 0 {
		cfg.DialTimeout = 5 * time.Second
	}
	keyBytes, err := ReadSSHKey(cfg.KeyFile, cfg.Key)
	if err != nil {
		return nil, fmt.Errorf("read key: %w", err)
	}
	signer, err := ParseSSHKey(keyBytes)
	if err != nil {
		return nil, err
	}
	hostKeys, algos, err := trustedHostKeys(cfg)
	if err != nil {
		return nil, err
	}
	return &SSH{
		cfg: cfg,
		clientCfg: &ssh.ClientConfig{
			User:              cfg.User,
			Auth:              []ssh.AuthMethod{ssh.PublicKeys(signer)},
			HostKeyCallback:   hostKeys,
			HostKeyAlgorithms: algos,
			Timeout:           cfg.DialTimeout,
		},
	}, nil
}

// ReadSSHKey reads the private key in file, or returns saved if there is no
// such file, as after moving to another computer.
func ReadSSHKey(file string, saved []byte) ([]byte, error) {
	if file == "" && len(saved) == 0 {
		return nil, errors.New("no key is set")
	}
	if file == "" {
		return saved, nil
	}
	b, err := os.ReadFile(file) //nolint:gosec // the path from the config
	if errors.Is(err, fs.ErrNotExist) && len(saved) > 0 {
		return saved, nil
	}
	return b, err
}

// ParseSSHKey reads a private key without a passphrase.
func ParseSSHKey(b []byte) (ssh.Signer, error) {
	signer, err := ssh.ParsePrivateKey(b)
	var pe *ssh.PassphraseMissingError
	if errors.As(err, &pe) {
		return nil, errors.New("key file is passphrase protected; use a dedicated key without a passphrase for the agent")
	}
	if err != nil {
		return nil, fmt.Errorf("parse key: %w", err)
	}
	return signer, nil
}

// trustedHostKeys looks for the host in known_hosts, then among the saved keys.
func trustedHostKeys(cfg SSHConfig) (ssh.HostKeyCallback, []string, error) {
	hostKeys, fileErr := knownhosts.New(cfg.KnownHostsFile)
	if fileErr == nil {
		if algos := knownAlgorithms(hostKeys, cfg.Address); len(algos) > 0 {
			return hostKeys, algos, nil
		}
	}
	if len(cfg.HostKey) > 0 {
		saved, err := parseKnownHosts(cfg.HostKey)
		if err != nil {
			return nil, nil, fmt.Errorf("saved host key: %w", err)
		}
		if algos := knownAlgorithms(saved, cfg.Address); len(algos) > 0 {
			return saved, algos, nil
		}
	}
	if fileErr != nil {
		return nil, nil, fmt.Errorf("known_hosts: %w", fileErr)
	}
	return nil, nil, fmt.Errorf("%s is not in %s; connect once with ssh to record its host key", cfg.Address, cfg.KnownHostsFile)
}

// parseKnownHosts goes through a file, since knownhosts reads nothing else.
func parseKnownHosts(lines []byte) (ssh.HostKeyCallback, error) {
	f, err := os.CreateTemp("", "argus-known-hosts-*")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.Remove(f.Name()) }()
	_, err = f.Write(lines)
	if err := errors.Join(err, f.Close()); err != nil {
		return nil, err
	}
	return knownhosts.New(f.Name())
}

// KnownHostLines returns what file says about address, one line per key.
func KnownHostLines(file, address string) []byte {
	cb, err := knownhosts.New(file)
	if err != nil {
		return nil
	}
	var out []byte
	for _, k := range knownKeys(cb, address) {
		out = append(out, knownhosts.Line([]string{knownhosts.Normalize(address)}, k)+"\n"...)
	}
	return out
}

// knownKeys returns the keys known_hosts holds for addr. It probes the callback
// with a throwaway key: a mismatch error lists the keys on file.
func knownKeys(cb ssh.HostKeyCallback, addr string) []ssh.PublicKey {
	probe, err := ssh.NewPublicKey(ed25519.PublicKey(make([]byte, ed25519.PublicKeySize)))
	if err != nil {
		return nil
	}
	tcp, _ := net.ResolveTCPAddr("tcp", addr)
	if tcp == nil {
		tcp = &net.TCPAddr{}
	}
	var keyErr *knownhosts.KeyError
	if !errors.As(cb(addr, tcp, probe), &keyErr) {
		return nil
	}
	keys := make([]ssh.PublicKey, len(keyErr.Want))
	for i, k := range keyErr.Want {
		keys[i] = k.Key
	}
	return keys
}

// knownAlgorithms returns the host key algorithms known_hosts holds for addr,
// so the server is asked for a key type we can actually verify.
func knownAlgorithms(cb ssh.HostKeyCallback, addr string) []string {
	var algos []string
	add := func(a ...string) {
		for _, x := range a {
			if !contains(algos, x) {
				algos = append(algos, x)
			}
		}
	}
	for _, k := range knownKeys(cb, addr) {
		switch t := k.Type(); t {
		case ssh.KeyAlgoRSA:
			add(ssh.KeyAlgoRSASHA512, ssh.KeyAlgoRSASHA256, ssh.KeyAlgoRSA)
		default:
			add(t)
		}
	}
	return algos
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// Source implements Collector.
func (*SSH) Source() string { return SourceSSH }

// Close implements Collector.
func (s *SSH) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.dropLocked()
}

func (s *SSH) dropLocked() error {
	if s.client == nil {
		return nil
	}
	err := s.client.Close()
	s.client, s.conn = nil, nil
	return err
}

func (s *SSH) connectLocked(ctx context.Context) (*ssh.Client, error) {
	if s.client != nil {
		return s.client, nil
	}
	d := net.Dialer{Timeout: s.cfg.DialTimeout}
	conn, err := d.DialContext(ctx, "tcp", s.cfg.Address)
	if err != nil {
		return nil, &stageError{stageDial, err}
	}
	// Bound the handshake too; the ssh package only applies Timeout to its own dial.
	_ = conn.SetDeadline(time.Now().Add(s.cfg.DialTimeout))
	c, chans, reqs, err := ssh.NewClientConn(conn, s.cfg.Address, s.clientCfg)
	if err != nil {
		_ = conn.Close()
		return nil, &stageError{stageHandshake, err}
	}
	_ = conn.SetDeadline(time.Time{})
	s.client, s.conn = ssh.NewClient(c, chans, reqs), conn
	s.connects.Add(1)
	return s.client, nil
}

// run executes a shell script and returns its stdout.
func (s *SSH) run(ctx context.Context, script string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	sess, err := s.sessionLocked(ctx)
	if err != nil {
		return "", err
	}
	defer func() { _ = sess.Close() }()

	var stdout, stderr bytes.Buffer
	sess.Stdout, sess.Stderr = &stdout, &stderr
	done := make(chan error, 1)
	go func() { done <- sess.Run(shellCommand(script)) }()
	select {
	case err := <-done:
		if err != nil {
			st := stageCommand
			var exit *ssh.ExitError
			if !errors.As(err, &exit) {
				st = stageRun
				_ = s.dropLocked() // transport problem, not the command
			}
			return stdout.String(), &stageError{st, fmt.Errorf("%w (stderr: %s)", err, bytes.TrimSpace(stderr.Bytes()))}
		}
		return stdout.String(), nil
	case <-ctx.Done():
		_ = s.dropLocked()
		return stdout.String(), ctx.Err()
	}
}

// session opens a session for something that takes longer than others can wait.
func (s *SSH) session(ctx context.Context) (*ssh.Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.sessionLocked(ctx)
}

// sessionLocked opens a session. One that cannot be opened on
// an existing connection usually means the connection died quietly (the host
// rebooted, Wi-Fi changed), so it redials once before giving up. Opening the
// session has its own time limit: on a connection whose other end vanished it
// would otherwise wait for TCP to give up, which can take many minutes.
func (s *SSH) sessionLocked(ctx context.Context) (*ssh.Session, error) {
	for attempt := 0; ; attempt++ {
		client, err := s.connectLocked(ctx)
		if err != nil {
			return nil, err
		}
		_ = s.conn.SetDeadline(time.Now().Add(s.cfg.DialTimeout))
		sess, err := client.NewSession()
		if err == nil {
			_ = s.conn.SetDeadline(time.Time{})
			return sess, nil
		}
		_ = s.dropLocked()
		if attempt > 0 {
			return nil, &stageError{stageSession, err}
		}
	}
}

// Collect implements Collector.
func (s *SSH) Collect(ctx context.Context) (*Snapshot, error) {
	out, err := s.run(ctx, linuxScript)
	if err != nil {
		return nil, err
	}
	return parseLinuxOutput(out)
}

// ReadDrives implements DriveReader.
func (s *SSH) ReadDrives(ctx context.Context) ([]Drive, error) {
	out, err := s.run(ctx, linuxSmartScript)
	if err != nil {
		return nil, err
	}
	return parseSmartOutput(out)
}

// ReadUnits implements UnitReader.
func (s *SSH) ReadUnits(ctx context.Context) ([]Unit, error) {
	out, err := s.run(ctx, linuxUnitsScript(s.cfg.Watch, s.cfg.Docker.Load()))
	if err != nil {
		return nil, err
	}
	return parseLinuxUnits(out, s.cfg.Watch)
}
