package access

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lostb053/Argus100/agent/internal/data"
	"github.com/lostb053/Argus100/agent/internal/pin"
)

const token = "0123456789abcdef"

type house struct {
	*Keeper
	t   *testing.T
	db  *data.DB
	now time.Time
}

func open(t *testing.T, before bool) *house {
	t.Helper()
	db, err := data.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if before {
		if err := db.SetSecret(db, data.SecretPairing, []byte("shared secret")); err != nil {
			t.Fatal(err)
		}
	}
	h := &house{t: t, db: db, now: time.Unix(1_800_000_000, 0)}
	h.again()
	return h
}

func (h *house) again() {
	k, err := Open(h.db, token, slog.New(slog.DiscardHandler))
	if err != nil {
		h.t.Fatal(err)
	}
	k.now = func() time.Time { return h.now }
	h.Keeper = k
}

func request(from, auth string, encrypted bool, headers ...string) *http.Request {
	r := httptest.NewRequest("GET", "/", nil)
	r.RemoteAddr = net.JoinHostPort(from, "4000")
	r = r.WithContext(context.WithValue(r.Context(), http.LocalAddrContextKey, &net.TCPAddr{IP: net.ParseIP("192.0.2.7"), Port: 7780}))
	if auth != "" {
		r.Header.Set("Authorization", "Bearer "+auth)
	}
	if encrypted {
		r.TLS = &tls.ConnectionState{}
	}
	for i := 0; i < len(headers); i += 2 {
		r.Header.Set(headers[i], headers[i+1])
	}
	return r
}

func (h *house) ask(r *http.Request) (Login, Visit, error) {
	v := h.Visit(r)
	l, err := h.Who(r, v)
	return l, v, err
}

func (h *house) phone(name string) Entry {
	h.t.Helper()
	c, _, err := h.Code(Phone, false)
	if err != nil {
		h.t.Fatal(err)
	}
	e, _, err := h.Enter(h.Visit(request("192.0.2.50", "", true)), Phone, name, c, "")
	if err != nil {
		h.t.Fatal(err)
	}
	return e
}

func TestPhones(t *testing.T) {
	h := open(t, false)
	c, until, err := h.Code(Phone, false)
	if err != nil || until.Sub(h.now) != 10*time.Minute {
		t.Fatal(c, until, err)
	}
	far := h.Visit(request("192.0.2.50", "", true))
	if _, _, err := h.Enter(h.Visit(request("192.0.2.50", "", false)), Phone, "x", c, ""); !errors.Is(err, ErrPlain) {
		t.Errorf("without encryption: %v", err)
	}
	if _, _, err := h.Enter(far, Browser, "x", c, ""); !errors.Is(err, ErrCode) {
		t.Errorf("for another kind: %v", err)
	}
	e, _, err := h.Enter(far, Phone, " Pixel\n8 ", c, "")
	if err != nil || len(e.Secret) != 32 || e.Manage {
		t.Fatalf("got %+v, %v", e, err)
	}
	if _, _, err := h.Enter(far, Phone, "again", c, ""); !errors.Is(err, ErrCode) {
		t.Errorf("a second time: %v", err)
	}
	late, _, _ := h.Code(Phone, false)
	h.now = h.now.Add(11 * time.Minute)
	if _, _, err := h.Enter(far, Phone, "late", late, ""); !errors.Is(err, ErrCode) {
		t.Errorf("too late: %v", err)
	}

	l, v, err := h.ask(request("192.0.2.51", e.Token, true))
	if err != nil || l.Name != "Pixel 8" || l.Kind != Phone || !v.Private || string(h.Secret(l)) != string(e.Secret) {
		t.Errorf("got %+v, %+v, %v", l, v, err)
	}
	if _, _, err := h.ask(request("192.0.2.51", e.Token, false)); !errors.Is(err, ErrPlain) {
		t.Errorf("plain: %v", err)
	}
	other := h.phone("Pixel 8")
	h.Flush()
	h.again()
	if l := h.List(); len(l) != 2 || l[1].Name != "Pixel 8 (2)" || !l[0].Now || l[0].Hash != nil {
		t.Errorf("got %+v", l)
	}
	gone := ""
	h.Removed = func(l Login) { gone = l.Name }
	if err := h.Remove(e.ID); err != nil || gone != "Pixel 8" {
		t.Error(err, gone)
	}
	if _, _, err := h.ask(request("192.0.2.51", e.Token, true)); !errors.Is(err, ErrToken) {
		t.Errorf("removed: %v", err)
	}
	if _, _, err := h.ask(request("192.0.2.51", other.Token, true)); err != nil {
		t.Errorf("the other one: %v", err)
	}
	if _, err := h.db.Secret(h.db, "login:"+e.ID); !errors.Is(err, data.ErrNoSecret) {
		t.Errorf("its secret: %v", err)
	}
}

func TestTheTokenOfTheConfig(t *testing.T) {
	h := open(t, false)
	if l, _, err := h.ask(request("127.0.0.1", token, false)); err != nil || l.Kind != Owner || !l.Manage {
		t.Errorf("here: %+v, %v", l, err)
	}
	if l, _, err := h.ask(request("192.0.2.7", token, false)); err != nil || l.Kind != Owner {
		t.Errorf("here by its address: %+v, %v", l, err)
	}
	for _, r := range []*http.Request{request("192.0.2.8", token, true), request("127.0.0.1", token, false, "X-Forwarded-For", "192.0.2.8")} {
		if _, _, err := h.ask(r); !errors.Is(err, ErrToken) {
			t.Errorf("a new agent takes it from elsewhere: %v", err)
		}
	}
	old := open(t, true)
	l, _, err := old.ask(request("192.0.2.8", token, false))
	if err != nil || l.Kind != Shared || l.Manage || string(old.Secret(l)) != "shared secret" {
		t.Errorf("paired before: %+v, %v", l, err)
	}
	if s := old.Shared(); !s.On || !s.Now || s.From != "192.0.2.8" {
		t.Errorf("got %+v", s)
	}
	if err := old.SetShared(false); err != nil {
		t.Fatal(err)
	}
	old.again()
	if _, _, err := old.ask(request("192.0.2.8", token, true)); !errors.Is(err, ErrToken) {
		t.Errorf("switched off: %v", err)
	}
}

func TestBrowsers(t *testing.T) {
	h := open(t, false)
	far := h.Visit(request("192.0.2.8", "", true))
	e, _, err := h.Enter(far, Browser, "Firefox", token, "")
	if err != nil || e.Manage || e.Secret != nil {
		t.Errorf("with the token: %+v, %v", e, err)
	}
	c, _, _ := h.Code(Browser, true)
	if e, _, err = h.Enter(far, Browser, "Chrome", " "+strings.ToLower(c), ""); err != nil || !e.Manage {
		t.Fatalf("with a code: %+v, %v", e, err)
	}
	for _, x := range []struct {
		r    *http.Request
		safe bool
	}{
		{request("192.0.2.8", e.Token, true), true},
		{request("127.0.0.1", e.Token, false, "X-Forwarded-For", "192.0.2.8", "X-Forwarded-Proto", "https"), true},
		{request("127.0.0.1", e.Token, false, "X-Forwarded-For", "192.0.2.8", "X-Forwarded-Proto", "http"), false},
		{request("192.0.2.9", e.Token, true, "X-Forwarded-For", "192.0.2.8", "X-Forwarded-Proto", "https"), false}, // anybody could say so
	} {
		if l, v, err := h.ask(x.r); err != nil || !l.Manage || v.Safe != x.safe || v.Here {
			t.Errorf("%v: %+v, %+v, %v", x.r.Header, l, v, err)
		}
	}
	// A short code can't be guessed at for long, from however many addresses.
	c, _, _ = h.Code(Browser, true)
	for i := range typedTries {
		v := h.Visit(request("198.51.100."+string(rune('1'+i%9))+string(rune('0'+i/9)), "", true))
		if _, _, err := h.Enter(v, Browser, "x", "WRONG", ""); err == nil {
			t.Fatal("let in")
		}
	}
	if _, _, err := h.Enter(far, Browser, "x", c, ""); !errors.Is(err, ErrCode) {
		t.Errorf("after many guesses: %v", err)
	}
}

func TestPlainAddresses(t *testing.T) {
	h := open(t, false)
	e := h.phone("Pixel")
	if err := h.SetPlain([]string{" 192.0.2.50 ", "10.0.0.5-7", "10.1.0.0/16", "fd00::1-fd00::9", ""}); err != nil {
		t.Fatal(err)
	}
	h.again()
	for from, want := range map[string]bool{
		"192.0.2.50": true, "192.0.2.51": false, "10.0.0.5": true, "10.0.0.7": true, "10.0.0.8": false, "10.1.255.255": true, "10.2.0.0": false,
		"fd00::3": true, "fd00::a": false, "::ffff:192.0.2.50": true,
	} {
		if _, _, err := h.ask(request(from, e.Token, false)); (err == nil) != want {
			t.Errorf("%s: %v", from, err)
		}
	}
	for _, bad := range []string{"nas", "10.0.0.7-5", "10.0.0.1-fd00::1", "0.0.0.0/0", "10.0.0", "10.0.0.1-999"} {
		if err := h.SetPlain([]string{bad}); err == nil {
			t.Errorf("took %q", bad)
		}
	}
	if len(h.Plain()) != 4 {
		t.Errorf("got %v", h.Plain())
	}
}

func problems(h *house) string {
	out := make([]string, 0, 2)
	for _, p := range h.Problems() {
		out = append(out, p.Text)
	}
	return strings.Join(out, "; ")
}

func TestWarnings(t *testing.T) {
	h := open(t, false)
	e := h.phone("Pixel")
	if got := problems(h); got != "A new phone was paired: Pixel, from 192.0.2.50" {
		t.Errorf("got %q", got)
	}
	if found, err := h.Dismiss("access:new:" + e.ID); !found || err != nil {
		t.Error(found, err)
	}
	ask := func(from string) {
		h.now = h.now.Add(20 * time.Second)
		if _, _, err := h.ask(request(from, e.Token, true)); err != nil {
			t.Fatal(err)
		}
	}
	for _, from := range []string{"192.0.2.50", "203.0.113.5", "192.0.2.50", "198.51.100.7"} { // out of the Wi-Fi, back, and out again
		ask(from)
	}
	if got := problems(h); got != "" {
		t.Errorf("one phone on its way: %q", got)
	}
	for range 3 {
		ask("192.0.2.50")
		ask("198.51.100.7")
	}
	if got := problems(h); !strings.Contains(got, "two addresses at once, 198.51.100.7 and 192.0.2.50") {
		t.Errorf("got %q", got)
	}
	h.now = h.now.Add(time.Hour)
	if got := problems(h); got != "" {
		t.Errorf("an hour later: %q", got)
	}

	for range guesses {
		if _, _, err := h.ask(request("203.0.113.9", "guess", true)); !errors.Is(err, ErrToken) {
			t.Fatal(err)
		}
	}
	if _, _, err := h.ask(request("203.0.113.9", "guess", true)); !errors.Is(err, ErrMany) {
		t.Errorf("after many guesses: %v", err)
	}
	if _, _, err := h.ask(request("203.0.113.9", e.Token, true)); err != nil {
		t.Errorf("a good login from there: %v", err)
	}
	if got := problems(h); got != "203.0.113.9 tried 10 wrong tokens" {
		t.Errorf("got %q", got)
	}
	if found, _ := h.Dismiss("access:wrong:203.0.113.9"); !found || problems(h) != "" {
		t.Error("not dismissed")
	}
	h.now = h.now.Add(11 * time.Minute)
	if _, _, err := h.ask(request("203.0.113.9", "guess", true)); !errors.Is(err, ErrToken) {
		t.Errorf("later: %v", err)
	}

	// A phone that was removed goes on asking for a while. That isn't guessing.
	if err := h.Remove(e.ID); err != nil {
		t.Fatal(err)
	}
	for range 3 * guesses {
		if _, _, err := h.ask(request("192.0.2.50", e.Token, true)); !errors.Is(err, ErrToken) {
			t.Fatal(err)
		}
	}
	if got := problems(h); got != "" {
		t.Errorf("got %q", got)
	}
}

func TestBothOnOnePort(t *testing.T) {
	h := open(t, false)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{ReadHeaderTimeout: time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.TLS != nil {
			_, _ = io.WriteString(w, "encrypted")
		} else {
			_, _ = io.WriteString(w, "plain")
		}
	})}
	silent, err := net.Dial("tcp", l.Addr().String()) // holds up nobody else
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = silent.Close() }()
	go func() { _ = srv.Serve(h.Listener(l)) }()
	defer func() { _ = srv.Close() }()
	get := func(url string, c *tls.Config) (string, error) {
		client := &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{TLSClientConfig: c, DisableKeepAlives: true}}
		res, err := client.Get(url)
		if err != nil {
			return "", err
		}
		defer func() { _ = res.Body.Close() }()
		b, err := io.ReadAll(res.Body)
		return string(b), err
	}
	at := l.Addr().String()
	if got, err := get("http://"+at, nil); got != "plain" || err != nil {
		t.Error(got, err)
	}
	if got, err := get("https://"+at, pin.To(h.Fingerprint())); got != "encrypted" || err != nil {
		t.Error(got, err)
	}
	other := open(t, false)
	if _, err := get("https://"+at, pin.To(other.Fingerprint())); err == nil {
		t.Error("took another agent for this one")
	}

	// One of somebody's own goes to browsers only.
	dir := t.TempDir()
	f := Files{Cert: filepath.Join(dir, "c.pem"), Key: filepath.Join(dir, "k.pem")}
	if err := h.SetCertificate(f); err == nil {
		t.Error("took files that aren't there")
	}
	writePEM(t, f, other.certs.own)
	if err := h.SetCertificate(f); err != nil {
		t.Fatal(err)
	}
	seen := func(name string) string {
		c, err := tls.Dial("tcp", at, &tls.Config{ServerName: name, InsecureSkipVerify: true}) //nolint:gosec // a test
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = c.Close() }()
		return pin.Of(c.ConnectionState().PeerCertificates[0])
	}
	if seen("nas.example") != other.Fingerprint() || seen(pin.ServerName) != h.Fingerprint() {
		t.Error("the certificates are mixed up")
	}
	if err := os.Remove(f.Key); err != nil {
		t.Fatal(err)
	}
	h.certs.looked = time.Time{}
	if st := h.Certificate(); st.Error == "" || seen("nas.example") != other.Fingerprint() {
		t.Errorf("got %+v", st)
	}
	was := h.Fingerprint()
	h.again()
	if h.Fingerprint() != was {
		t.Error("a new certificate after a restart")
	}
}

func TestPlainly(t *testing.T) {
	h := open(t, false)
	page := h.Plainly(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "page") }))
	for _, x := range []struct {
		r    *http.Request
		code int
	}{
		{request("127.0.0.1", "", false, "Accept", "text/html"), 200},
		{request("192.0.2.8", "", true, "Accept", "text/html"), 200},
		{request("192.0.2.8", "", false), 200},
		{request("192.0.2.8", "", false, "Accept", "text/html"), 307},
		{request("192.0.2.8", "", false, "Accept", "text/html", "X-Forwarded-For", "192.0.2.9"), 403},
	} {
		rec := httptest.NewRecorder()
		page.ServeHTTP(rec, x.r)
		if rec.Code != x.code {
			t.Errorf("%s %v = %d", x.r.RemoteAddr, x.r.Header, rec.Code)
		}
	}
}
