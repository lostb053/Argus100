package guard

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"regexp"
	"strings"
	"time"
)

const (
	maxHops = 10
	maxPage = 512 << 10
)

var (
	errBots  = errors.New("a check against bots is in the way")
	errLoops = errors.New("it leads from one address to the next")
)

// loginWord is what addresses and titles of login pages have in common.
var loginWord = regexp.MustCompile(`(?i)(?:^|[^a-z])(?:(?:log|sign)[-_ ]?(?:in|on)|sso|saml2?|oidc|openid|oauth2?|auth|authelia|authentik|authenticate|authentication|authorize|keycloak)(?:[^a-z]|$)`)

var (
	passwordField = regexp.MustCompile(`(?i)<input[^>]+type\s*=\s*["']?password`)
	pageTitle     = regexp.MustCompile(`(?i)<title[^>]*>[^<]*`)
)

// reply is what a stranger gets at an address.
type reply struct {
	by   string            // the host that asks for a login, or "" when nobody does
	code int               // of the last answer
	cert *x509.Certificate // of the address itself; nil without HTTPS
}

// knock asks for an address the way a stranger's browser would, and stops at
// the first thing that asks for a login. It never logs in.
func knock(ctx context.Context, address string) (reply, error) {
	var r reply
	at, err := url.Parse(address)
	if err != nil {
		return r, err
	}
	jar, _ := cookiejar.New(nil) // never fails without options
	client := &http.Client{
		Jar:           jar,
		Timeout:       15 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Transport:     &http.Transport{DialContext: (&net.Dialer{Timeout: 10 * time.Second}).DialContext},
	}
	defer client.CloseIdleConnections()
	for hop := range maxHops {
		s, err := get(ctx, client, at)
		if err != nil {
			return r, err
		}
		if r.code = s.code; hop == 0 {
			r.cert = s.cert
		}
		switch {
		case s.stopsBots():
			return r, errBots
		case s.code == http.StatusUnauthorized || s.code == http.StatusForbidden:
			r.by = at.Hostname()
		case s.next != nil && leadsToLogin(at, s.next):
			r.by = s.next.Hostname()
		case s.next != nil:
			at = s.next
			continue
		case passwordField.MatchString(s.page) || loginWord.MatchString(pageTitle.FindString(s.page)):
			r.by = at.Hostname()
		}
		return r, nil
	}
	return r, errLoops
}

// stop is one answer on the way.
type stop struct {
	code   int
	header http.Header
	page   string
	next   *url.URL // where it leads, or nil
	cert   *x509.Certificate
}

func get(ctx context.Context, c *http.Client, at *url.URL) (*stop, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, at.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "text/html,application/xhtml+xml,*/*;q=0.8")
	req.Header.Set("Accept-Language", "en")
	req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; argus-agent)")
	resp, err := c.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxPage))
	if err != nil {
		return nil, err
	}
	s := &stop{code: resp.StatusCode, header: resp.Header, page: string(b)}
	if next, err := resp.Location(); err == nil && s.code/100 == 3 {
		s.next = next
	}
	if resp.TLS != nil {
		s.cert = resp.TLS.PeerCertificates[0]
	}
	return s, nil
}

// leadsToLogin reports whether a redirect goes to a login page. One that only
// goes from HTTP to HTTPS at auth.example.com does not.
func leadsToLogin(from, to *url.URL) bool {
	what := to.Path + "#" + to.Fragment
	if to.Hostname() != from.Hostname() {
		what = to.Hostname() + what
	} else if to.Path == from.Path && to.Fragment == from.Fragment {
		return false
	}
	return loginWord.MatchString(what)
}

// stopsBots recognizes the answers with which Cloudflare holds off programs,
// which say nothing about what a person would see.
func (s *stop) stopsBots() bool {
	return s.header.Get("Cf-Mitigated") != "" ||
		s.code == http.StatusForbidden && s.header.Get("Server") == "cloudflare" && strings.Contains(s.page, "error code: 10")
}

// short says in a few words why there was no answer.
func short(err error) string {
	var cert *tls.CertificateVerificationError
	var dns *net.DNSError
	var timeout net.Error
	var op *net.OpError
	var ue *url.Error
	switch {
	case errors.As(err, &cert):
		return "its certificate " + distrust(cert) + " (" + cert.Err.Error() + ")"
	case errors.As(err, &dns):
		return "its name can't be looked up"
	case errors.As(err, &timeout) && timeout.Timeout():
		return "no answer in time"
	case errors.As(err, &op) && op.Op == "dial":
		return "no connection"
	case errors.As(err, &ue):
		return ue.Err.Error()
	}
	return err.Error()
}

func distrust(err *tls.CertificateVerificationError) string {
	var invalid x509.CertificateInvalidError
	if errors.As(err, &invalid) && invalid.Reason == x509.Expired {
		return "ran out"
	}
	return "can't be trusted"
}
