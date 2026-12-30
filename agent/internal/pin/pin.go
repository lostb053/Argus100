// Package pin connects to an agent by the key of its certificate. No authority
// vouches for that certificate, since the agent made it itself.
package pin

import (
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"strings"
)

// ServerName is what phones and other agents ask for in the TLS handshake. They
// get the certificate that the agent made itself, whose key they know from the
// pairing code, also where browsers get another one.
const ServerName = "argus-agent.internal" // Android leaves out a name without a dot

// Of is the SHA-256 of the key in a certificate, in base64url. It stays the
// same when the certificate is renewed.
func Of(c *x509.Certificate) string {
	h := sha256.Sum256(c.RawSubjectPublicKeyInfo)
	return base64.RawURLEncoding.EncodeToString(h[:])
}

// To returns how to connect to the agent with that fingerprint, and to no other.
func To(fingerprint string) *tls.Config {
	return &tls.Config{
		MinVersion: tls.VersionTLS12, ServerName: ServerName,
		InsecureSkipVerify: true, //nolint:gosec // it is checked below, against the key it has to have
		VerifyConnection: func(s tls.ConnectionState) error {
			if len(s.PeerCertificates) == 0 || Of(s.PeerCertificates[0]) != fingerprint {
				return errors.New("this is not the agent with that fingerprint")
			}
			return nil
		},
	}
}

// Join puts a login and the fingerprint of its agent in one text to copy.
func Join(token, fingerprint string) string { return token + "." + fingerprint }

// Split takes that apart. A token that came by itself has no fingerprint.
func Split(s string) (token, fingerprint string) {
	i := strings.LastIndexByte(s, '.')
	if i < 0 {
		return s, ""
	}
	if b, err := base64.RawURLEncoding.DecodeString(s[i+1:]); err != nil || len(b) != sha256.Size {
		return s, ""
	}
	return s[:i], s[i+1:]
}
