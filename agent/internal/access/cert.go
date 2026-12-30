package access

import (
	"bufio"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"fmt"
	"math/big"
	"net"
	"os"
	"sync"
	"time"

	"github.com/lostb053/Argus100/agent/internal/data"
	"github.com/lostb053/Argus100/agent/internal/pin"
)

const (
	certFor   = 10 * 365 * 24 * time.Hour
	renewWith = 60 * 24 * time.Hour
	// lookAgain is how often files are looked at for a renewed certificate.
	lookAgain = time.Minute
	// sniffFor is how long somebody may take to say anything.
	sniffFor = 10 * time.Second
	tlsHello = 0x16
)

// Files is a certificate of somebody's own, such as from mkcert.
type Files struct {
	Cert string `json:"cert,omitempty"`
	Key  string `json:"key,omitempty"`
}

type certificates struct {
	own   *tls.Certificate
	print string

	mu     sync.Mutex
	files  Files
	theirs *tls.Certificate
	err    error
	looked time.Time
	stamp  time.Time
}

func (c *certificates) open(db *data.DB) error {
	var der []byte
	if db != nil {
		var err error
		if der, err = db.Secret(db, data.SecretTLSKey); err != nil && !errors.Is(err, data.ErrNoSecret) {
			return err
		}
	}
	var key *ecdsa.PrivateKey
	if der != nil {
		k, err := x509.ParsePKCS8PrivateKey(der)
		if err != nil {
			return err
		}
		var ok bool
		if key, ok = k.(*ecdsa.PrivateKey); !ok {
			return errors.New("the agent's own key is of another kind")
		}
	} else {
		var err error
		if key, err = ecdsa.GenerateKey(elliptic.P256(), rand.Reader); err != nil {
			return err
		}
		if der, err = x509.MarshalPKCS8PrivateKey(key); err != nil {
			return err
		}
		if db != nil {
			if err := db.SetSecret(db, data.SecretTLSKey, der); err != nil {
				return err
			}
		}
	}
	// Browsers remember the certificate itself, so it stays the same as long as it can.
	var saved []byte
	if db != nil {
		if err := data.Setting(db, data.SettingCertificate, &saved); err != nil {
			return err
		}
	}
	if leaf, err := x509.ParseCertificate(saved); err != nil || time.Until(leaf.NotAfter) < renewWith || !key.PublicKey.Equal(leaf.PublicKey) {
		if saved, err = selfSigned(key); err != nil {
			return err
		}
		if db != nil {
			if err := data.SetSetting(db, data.SettingCertificate, saved); err != nil {
				return err
			}
		}
	}
	leaf, err := x509.ParseCertificate(saved)
	if err != nil {
		return err
	}
	c.own, c.print = &tls.Certificate{Certificate: [][]byte{saved}, PrivateKey: key, Leaf: leaf}, pin.Of(leaf)
	return nil
}

func selfSigned(key *ecdsa.PrivateKey) ([]byte, error) {
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 120))
	if err != nil {
		return nil, err
	}
	name, _ := os.Hostname()
	t := &x509.Certificate{
		SerialNumber: serial, Subject: pkix.Name{CommonName: "Argus Agent on " + name},
		NotBefore: time.Now().Add(-24 * time.Hour), NotAfter: time.Now().Add(certFor),
		KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true, DNSNames: []string{pin.ServerName, "localhost"},
	}
	if name != "" {
		t.DNSNames = append(t.DNSNames, name)
	}
	addrs, _ := net.InterfaceAddrs()
	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok && !n.IP.IsLinkLocalUnicast() {
			t.IPAddresses = append(t.IPAddresses, n.IP)
		}
	}
	return x509.CreateCertificate(rand.Reader, t, t, &key.PublicKey, key)
}

// Fingerprint is that of the certificate that the agent made itself.
func (k *Keeper) Fingerprint() string { return k.certs.print }

// CertificateState is the one of somebody's own.
type CertificateState struct {
	Files
	Error string    `json:"error,omitempty"`
	Until time.Time `json:"until,omitzero"`
}

// Certificate says how that is doing.
func (k *Keeper) Certificate() CertificateState {
	c := &k.certs
	c.mu.Lock()
	defer c.mu.Unlock()
	c.read(time.Now())
	st := CertificateState{Files: c.files}
	if c.err != nil {
		st.Error = c.err.Error()
	}
	if c.theirs != nil && c.theirs.Leaf != nil {
		st.Until = c.theirs.Leaf.NotAfter
	}
	return st
}

// SetCertificate has browsers get the one in these files, or the agent's own
// when they are empty.
func (k *Keeper) SetCertificate(f Files) error {
	if (f.Cert == "") != (f.Key == "") {
		return errors.New("it takes both files, the certificate and its key")
	}
	if f.Cert != "" {
		if _, err := tls.LoadX509KeyPair(f.Cert, f.Key); err != nil {
			return fmt.Errorf("that is no certificate with its key: %w", err)
		}
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	s := k.s
	s.Certificate = f
	if err := k.save(s); err != nil {
		return err
	}
	c := &k.certs
	c.mu.Lock()
	defer c.mu.Unlock()
	c.files, c.theirs, c.err, c.looked, c.stamp = f, nil, nil, time.Time{}, time.Time{}
	return nil
}

// read looks at the files again when they have changed. The caller holds the lock.
func (c *certificates) read(now time.Time) {
	if c.files.Cert == "" || now.Sub(c.looked) < lookAgain {
		return
	}
	c.looked = now
	stamp := time.Time{}
	for _, f := range []string{c.files.Cert, c.files.Key} {
		st, err := os.Stat(f)
		if err != nil {
			c.err = err
			return // the one that was read before is still good
		}
		if st.ModTime().After(stamp) {
			stamp = st.ModTime()
		}
	}
	if c.theirs != nil && stamp.Equal(c.stamp) {
		return
	}
	cert, err := tls.LoadX509KeyPair(c.files.Cert, c.files.Key)
	if c.err = err; err == nil {
		c.theirs, c.stamp = &cert, stamp
	}
}

func (c *certificates) pick(h *tls.ClientHelloInfo) (*tls.Certificate, error) {
	if h.ServerName == pin.ServerName {
		return c.own, nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.read(time.Now())
	if c.theirs != nil {
		return c.theirs, nil
	}
	return c.own, nil
}

// Listener takes connections with and without encryption on the same port.
func (k *Keeper) Listener(l net.Listener) net.Listener {
	s := &sniffer{Listener: l, tls: &tls.Config{MinVersion: tls.VersionTLS12, GetCertificate: k.certs.pick, NextProtos: []string{"http/1.1"}}, conns: make(chan net.Conn), done: make(chan struct{})}
	go s.run()
	return s
}

type sniffer struct {
	net.Listener
	tls   *tls.Config
	conns chan net.Conn
	done  chan struct{}
	err   error
}

func (s *sniffer) run() {
	defer close(s.done)
	for {
		c, err := s.Listener.Accept()
		if err != nil {
			var temporary interface{ Temporary() bool }
			if errors.As(err, &temporary) && temporary.Temporary() { // such as too many open files
				time.Sleep(100 * time.Millisecond)
				continue
			}
			s.err = err
			return
		}
		go s.sort(c)
	}
}

// sort waits for the first byte, which tells the two apart.
func (s *sniffer) sort(c net.Conn) {
	b := &peeked{Conn: c, r: bufio.NewReader(c)}
	_ = c.SetReadDeadline(time.Now().Add(sniffFor))
	first, err := b.r.Peek(1)
	if err != nil {
		_ = c.Close()
		return
	}
	_ = c.SetReadDeadline(time.Time{})
	var out net.Conn = b
	if first[0] == tlsHello {
		out = tls.Server(b, s.tls)
	}
	select {
	case s.conns <- out:
	case <-s.done:
		_ = c.Close()
	}
}

func (s *sniffer) Accept() (net.Conn, error) {
	select {
	case c := <-s.conns:
		return c, nil
	case <-s.done:
		return nil, s.err
	}
}

type peeked struct {
	net.Conn
	r *bufio.Reader
}

func (p *peeked) Read(b []byte) (int, error) { return p.r.Read(b) }
