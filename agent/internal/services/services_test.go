package services

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/pbkdf2"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/lostb053/Argus100/agent/internal/data"
)

func openDB(t *testing.T, dir string) *data.DB {
	t.Helper()
	db, err := data.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func openTest(t *testing.T) (*Store, *Monitor, string) {
	t.Helper()
	dir := t.TempDir()
	db := openDB(t, dir)
	s, err := OpenStore(db)
	if err != nil {
		t.Fatal(err)
	}
	return s, NewMonitor(s, db, slog.New(slog.DiscardHandler)), dir
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// serve starts a web server and returns it as a service on host "pc".
func serve(t *testing.T, s *Store, kind, path string, h http.Handler) (Service, *httptest.Server) {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	_, port, _ := net.SplitHostPort(srv.Listener.Addr().String())
	n, _ := strconv.Atoi(port)
	must(t, s.PutHost(Host{ID: "pc", Name: "PC", Addresses: []Address{{Label: "LAN", Address: "127.0.0.1"}}}))
	v := Service{ID: kind, Name: kind, Type: kind, Host: "pc", Port: n, Path: path}
	must(t, s.PutService(v, false))
	return v, srv
}

const key32 = "0123456789abcdef0123456789abcdef"

func TestStoreRoundTrip(t *testing.T) {
	s, _, dir := openTest(t)
	must(t, s.PutHost(Host{ID: "pc", Name: " PC ", Addresses: []Address{{Address: "10.0.0.4", Priority: 2}, {Address: ""}, {Address: "192.168.1.10", Priority: 1}}}))
	must(t, s.PutService(Service{ID: "sonarr", Name: "Sonarr", Type: "sonarr", Host: "pc", Port: 8989, Path: "sonarr/", APIKey: key32}, false))
	secret := s.PairingSecret()

	for _, end := range []string{"", "-wal"} {
		raw, err := os.ReadFile(filepath.Join(dir, data.File+end))
		must(t, err)
		if bytes.Contains(raw, []byte(key32)) || bytes.Contains(raw, secret) {
			t.Error("a secret is in the file in plain text")
		}
	}
	again, err := OpenStore(openDB(t, dir))
	must(t, err)
	d := again.snapshot()
	if d.Services[0].APIKey != key32 || d.Services[0].Path != "/sonarr" || !bytes.Equal(d.Secret, secret) {
		t.Errorf("read back %+v", d.Services[0])
	}
	if a := d.Hosts[0].Addresses; len(a) != 2 || a[0].Address != "192.168.1.10" || d.Hosts[0].Name != "PC" {
		t.Errorf("host = %+v", d.Hosts[0])
	}
	// The old key stays unless one is given.
	v := d.Services[0]
	v.APIKey, v.Name = "", "TV"
	must(t, again.PutService(v, true))
	if got := again.snapshot().Services[0]; got.APIKey != key32 || got.Name != "TV" {
		t.Errorf("after edit %+v", got)
	}
	must(t, again.PutService(v, false))
	if again.snapshot().Services[0].APIKey != "" {
		t.Error("key not removed")
	}
	if err := again.DeleteHost("pc"); err == nil {
		t.Error("deleted a host in use")
	}
	must(t, again.DeleteService("sonarr"))
	must(t, again.DeleteHost("pc"))
	if err := again.DeleteHost("pc"); !errors.Is(err, ErrNotFound) {
		t.Errorf("err = %v", err)
	}
}

func TestStoreRefusesBadInput(t *testing.T) {
	s, _, _ := openTest(t)
	must(t, s.PutHost(Host{ID: "pc", Name: "PC", Addresses: []Address{{Address: "10.0.0.4"}}}))
	good := Service{ID: "a", Name: "A", Type: "generic", Host: "pc", Port: 80}
	for name, f := range map[string]func(*Service){
		"id":     func(v *Service) { v.ID = "../x" },
		"name":   func(v *Service) { v.Name = " " },
		"type":   func(v *Service) { v.Type = "agent" },
		"host":   func(v *Service) { v.Host = "server" },
		"scheme": func(v *Service) { v.Scheme = "file" },
		"port":   func(v *Service) { v.Port = 70000 },
		"path":   func(v *Service) { v.Path = "/a?b" },
	} {
		v := good
		f(&v)
		if err := s.PutService(v, false); err == nil {
			t.Errorf("bad %s accepted", name)
		}
	}
	if err := s.PutHost(Host{ID: "x", Name: "X", Addresses: []Address{{Address: "a/b@c"}}}); err == nil {
		t.Error("bad address accepted")
	}
	// An import is all or nothing.
	if err := s.Import([]Host{{ID: "n", Name: "N", Addresses: []Address{{Address: "1.2.3.4"}}}}, []Service{{ID: "b", Name: "B", Type: "nope", Host: "n", Port: 1}}); err == nil {
		t.Error("bad import accepted")
	}
	if d := s.snapshot(); len(d.Hosts) != 1 || len(d.Services) != 0 {
		t.Errorf("import left %+v", d)
	}
}

func TestMonitorDownAndUptime(t *testing.T) {
	s, m, _ := openTest(t)
	v, srv := serve(t, s, "generic", "", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusUnauthorized) }))
	now := time.Now().Add(-3 * time.Hour)
	m.now = func() time.Time { return now }
	ctx := context.Background()
	m.CheckAll(ctx)
	st := m.status[v.ID]
	if !st.Online || st.HTTPCode != 401 || st.Via != "LAN" { // any answer is online
		t.Fatalf("status = %+v", st)
	}
	srv.Close()
	now = now.Add(time.Minute)
	m.CheckAll(ctx)
	if len(m.Problems()) != 0 {
		t.Error("down after one failure")
	}
	now = now.Add(time.Second)
	m.CheckAll(ctx)
	if len(m.Problems()) != 0 {
		t.Error("down after two checks in a second")
	}
	now = now.Add(time.Minute)
	m.CheckAll(ctx)
	if p := m.Problems(); len(p) != 1 || p[0].Key != "service:generic" || p[0].Host != "PC" {
		t.Errorf("problems = %+v", p)
	}
	l, err := m.List(ctx)
	must(t, err)
	u := l.Services[0].Uptime
	if u == nil || *u.Day != 0.25 || *u.Week != 0.25 || *u.Month != 0.25 || len(u.Buckets) != buckets {
		t.Fatalf("uptime = %+v", u)
	}
	// All of it is in the newest hour, the last bucket.
	if b := u.Buckets[buckets-1]; b == nil || *b != 0.25 || u.Buckets[0] != nil {
		t.Errorf("buckets = %v", u.Buckets)
	}
	// Two days later only the longer windows know about it.
	now = now.Add(48 * time.Hour)
	l, err = m.List(ctx)
	must(t, err)
	if u := l.Services[0].Uptime; u.Day != nil || u.Week == nil {
		t.Errorf("two days later: %+v", u)
	}
}

func TestServerErrorsAreDown(t *testing.T) {
	s, m, _ := openTest(t)
	code := http.StatusBadGateway
	v, _ := serve(t, s, "generic", "", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(code) }))
	now := time.Now()
	m.now = func() time.Time { return now }
	look := func() Status {
		now = now.Add(time.Minute)
		m.CheckAll(context.Background())
		return m.status[v.ID]
	}
	if st := look(); st.Online || st.Down || st.Error != "error 502 Bad Gateway" {
		t.Errorf("after one = %+v", st)
	}
	if st := look(); !st.Down {
		t.Errorf("after two = %+v", st)
	}
	if m.Check(context.Background(), v.ID) {
		t.Error("counts as well after a fix")
	}
	v.AnyAnswer = true
	must(t, s.PutService(v, true))
	if st := look(); !st.Online || st.HTTPCode != code {
		t.Errorf("when any answer will do = %+v", st)
	}
	if d, err := load(s.db); err != nil || !d.Services[0].AnyAnswer {
		t.Errorf("not saved: %+v, %v", d.Services, err)
	}
	v.AnyAnswer, code = false, http.StatusForbidden
	must(t, s.PutService(v, true))
	if st := look(); !st.Online {
		t.Errorf("asking for a login = %+v", st)
	}
}

func TestMonitorTellsChanges(t *testing.T) {
	s, m, _ := openTest(t)
	var broken atomic.Bool
	v, _ := serve(t, s, "generic", "", http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		if broken.Load() {
			panic(http.ErrAbortHandler) // no answer
		}
	}))
	now := time.Now()
	m.now = func() time.Time { return now }
	told := func() bool {
		select {
		case <-m.Changed():
			return true
		default:
			return false
		}
	}
	check := func(want bool) {
		t.Helper()
		now = now.Add(time.Minute)
		if m.CheckAll(t.Context()); told() != want {
			t.Errorf("told of a change: %v, want %v; %+v", !want, want, m.status[v.ID])
		}
	}
	check(false)
	broken.Store(true)
	check(false) // one failure may be a lost packet
	first := now
	check(true)
	check(false)
	if st := m.status[v.ID]; !st.Down || !st.FailedAt.Equal(first) {
		t.Errorf("down since %v, want %v: %+v", st.FailedAt, first, st)
	}
	if m.Check(t.Context(), v.ID); told() {
		t.Error("it is still down")
	}
	broken.Store(false)
	check(true)
	broken.Store(true)
	check(false)
	check(true)
	broken.Store(false)
	if m.Check(t.Context(), v.ID); !told() { // started again
		t.Error("its return was not told")
	}
	check(false)
}

func TestListHidesKeys(t *testing.T) {
	s, m, _ := openTest(t)
	must(t, s.PutHost(Host{ID: "pc", Name: "PC", Addresses: []Address{{Address: "127.0.0.1"}}}))
	must(t, s.PutService(Service{ID: "a", Name: "A", Type: "sonarr", Host: "pc", Port: 1, APIKey: key32}, false))
	l, err := m.List(context.Background())
	must(t, err)
	b, _ := json.Marshal(l)
	if bytes.Contains(b, []byte(key32)) || !l.Services[0].HasKey {
		t.Errorf("list = %s", b)
	}
}

func TestSharedKeys(t *testing.T) {
	s, _, _ := openTest(t)
	must(t, s.PutHost(Host{ID: "pc", Name: "PC", Addresses: []Address{{Address: "127.0.0.1"}}}))
	must(t, s.PutService(Service{ID: "a", Name: "A", Type: "sonarr", Host: "pc", Port: 1, APIKey: key32}, false))
	must(t, s.PutService(Service{ID: "b", Name: "B", Type: "radarr", Host: "pc", Port: 2, APIKey: key32, KeepKey: true}, false))
	if _, err := s.SharedKeys([]byte("secret")); !errors.Is(err, ErrNotShared) {
		t.Fatalf("shared by default: %v", err)
	}
	must(t, s.SetSharing(true))
	k, err := s.SharedKeys([]byte("secret"))
	must(t, err)
	open := func(secret string) (string, error) {
		gcm, err := sealCipher([]byte(secret), k.Salt, keysInfo)
		must(t, err)
		b, err := gcm.Open(nil, k.Nonce, k.Data, []byte(keysInfo))
		return string(b), err
	}
	if got, err := open("secret"); err != nil || got != `{"a":"`+key32+`"}` {
		t.Errorf("keys = %s, %v", got, err)
	}
	if _, err := open("another"); err == nil {
		t.Error("it opens with another secret")
	}
	if _, err := s.SharedKeys(nil); !errors.Is(err, ErrNoPhone) {
		t.Errorf("without a secret: %v", err)
	}
}

// The same numbers are in the Argus app's AgentKeysTest, so both sides are
// known to derive the same key.
func TestKeysVector(t *testing.T) {
	secret, salt := bytes.Repeat([]byte{1}, 32), bytes.Repeat([]byte{2}, 16)
	for _, c := range []struct{ info, plain, want string }{
		{keysInfo, `{"sonarr":"abc"}`, "vFVvm2Qyfen4gc+nhxbv/CbN4eegyfuPahbcLILMAAI="},
		{logInfo, "Listening on 8989", "FgLed2LhbbuQjJ16Bxv+LSjayUYXa9liNvPPJu3kPEP8"},
	} {
		gcm, err := sealCipher(secret, salt, c.info)
		must(t, err)
		if got := base64.StdEncoding.EncodeToString(gcm.Seal(nil, bytes.Repeat([]byte{3}, 12), []byte(c.plain), []byte(c.info))); got != c.want {
			t.Errorf("sealed for %s = %s", c.info, got)
		}
	}
}

func TestFetchKeys(t *testing.T) {
	arr := func(w http.ResponseWriter, r *http.Request) {
		c, _ := r.Cookie("sid")
		switch {
		case r.URL.Path == "/login" && r.PostFormValue("username") == "me" && r.PostFormValue("password") == "pw":
			http.SetCookie(w, &http.Cookie{Name: "sid", Value: "1", Path: "/"})
		case r.URL.Path == "/initialize.json" && c != nil:
			_, _ = io.WriteString(w, `{"apiKey": "`+key32+`"}`)
		default:
			w.WriteHeader(http.StatusUnauthorized)
		}
	}
	basic := func(w http.ResponseWriter, r *http.Request) {
		if u, p, _ := r.BasicAuth(); u != "me" || p != "pw" {
			w.WriteHeader(http.StatusForbidden)
		}
	}
	sab := func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/sabnzbd/config/general/" {
			_, _ = io.WriteString(w, `<input id="apikey_display" type="text" value="`+key32+`">`)
		}
	}
	s, m, _ := openTest(t)
	serve(t, s, "sonarr", "", http.HandlerFunc(arr))
	serve(t, s, "adguard", "", http.HandlerFunc(basic))
	serve(t, s, "sabnzbd", "/sabnzbd", http.HandlerFunc(sab))
	keys := func() map[string]string {
		out := map[string]string{}
		for _, v := range s.snapshot().Services {
			out[v.ID] = v.APIKey
		}
		return out
	}
	ctx := context.Background()
	res, err := m.FetchKeys(ctx, "", "", true, nil)
	must(t, err)
	if k := keys(); k["sabnzbd"] != key32 || k["sonarr"] != "" || k["adguard"] != "" {
		t.Errorf("without a login: %v %+v", k, res)
	}
	_, err = m.FetchKeys(ctx, "me", "wrong", true, nil)
	must(t, err)
	if k := keys(); k["sonarr"] != "" || k["adguard"] != "" {
		t.Errorf("wrong login: %v", k)
	}
	res, err = m.FetchKeys(ctx, "me", "pw", true, []string{"sabnzbd"})
	must(t, err)
	if len(res) != 0 || keys()["sonarr"] != "" || keys()["adguard"] != "" {
		t.Errorf("only sabnzbd was asked for, which has a key: %+v", res)
	}
	res, err = m.FetchKeys(ctx, "me", "pw", true, nil)
	must(t, err)
	if k := keys(); k["sonarr"] != key32 || k["adguard"] != "me:pw" || len(res) != 2 {
		t.Errorf("right login: %v %+v", k, res)
	}
}

func TestProwlarrFillsIn(t *testing.T) {
	s, m, _ := openTest(t)
	v, _ := serve(t, s, "sonarr", "/tv", http.NotFoundHandler())
	serve(t, s, "prowlarr", "", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/initialize.json":
			_, _ = io.WriteString(w, `{"apiKey": "`+key32+`"}`)
		case r.URL.Path == "/api/v1/applications" && r.Header.Get("X-Api-Key") == key32:
			_, _ = io.WriteString(w, `[{"fields":[{"name":"baseUrl","value":"http://sonarr:`+strconv.Itoa(v.Port)+`/tv/"},{"name":"apiKey","value":"fromprowlarr"},{"name":"n","value":[1]}]}]`)
		}
	}))
	_, err := m.FetchKeys(context.Background(), "", "", true, nil)
	must(t, err)
	if k := s.snapshot().Services[0].APIKey; k != "fromprowlarr" {
		t.Errorf("key = %q", k)
	}
}

func TestLocalConfigFile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.xml")
	must(t, os.WriteFile(p, []byte("<Config><Port>8989</Port><ApiKey>"+key32+"</ApiKey></Config>"), 0o600))
	c := configFile{paths: []string{"relative/config.xml", p}, port: arrPort, key: arrFileKey}
	if got := c.read(8989); got != key32 {
		t.Errorf("key = %q", got)
	}
	if got := c.read(8990); got != "" {
		t.Errorf("another instance's key: %q", got)
	}
}

func TestShortErrorHidesLogin(t *testing.T) {
	resp, err := http.Get("http://127.0.0.1:1/?p=hunter2")
	if err == nil {
		_ = resp.Body.Close()
	}
	if err == nil || strings.Contains(shortError(err), "hunter2") {
		t.Errorf("err = %v", err)
	}
}

func TestDiscoverGivesEachItsOwnID(t *testing.T) {
	s, m, _ := openTest(t)
	v, _ := serve(t, s, "generic", "", http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	must(t, s.PutHost(Host{ID: "server", Name: "Server", Addresses: []Address{{Address: "127.0.0.1"}}}))
	must(t, s.DeleteService(v.ID))
	old := Types
	t.Cleanup(func() { Types = old })
	Types = []Type{{ID: "generic", Label: "G", Port: v.Port}}
	found := m.Discover(context.Background(), nil)
	if len(found) != 2 || found[0].ID == found[1].ID {
		t.Errorf("found %+v", found)
	}
}

func TestDiscoverTellsAppsOnOnePortApart(t *testing.T) {
	for page, want := range map[string]string{
		"<title>FileBrowser Quantum</title>": "filebrowser", "<title>SABnzbd - Login</title>": "sabnzbd", "<title>My blog</title>": "generic",
	} {
		s, m, _ := openTest(t)
		v, _ := serve(t, s, "generic", "", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(page)) }))
		must(t, s.DeleteService(v.ID))
		old := Types
		Types = []Type{{ID: "sabnzbd", Label: "SABnzbd", Port: v.Port}, {ID: "filebrowser", Label: "File Browser", Port: v.Port}}
		found := m.Discover(context.Background(), nil)
		Types = old
		if len(found) != 1 || found[0].Type != want || want == "generic" && found[0].Name != "My blog" {
			t.Errorf("%s: found %+v, want %s", page, found, want)
		}
	}
}

func TestArrange(t *testing.T) {
	s, _, _ := openTest(t)
	must(t, s.PutHost(Host{ID: "h2", Name: "Second", Addresses: []Address{{Address: "127.0.0.1"}}}))
	for _, id := range []string{"a", "b", "c"} {
		must(t, s.PutService(Service{ID: id, Name: id, Type: "generic", Host: "h2", Port: 1}, false))
	}
	must(t, s.Arrange([]string{"h2"}, []string{"c", "gone", "a"}))
	d := s.snapshot()
	var got string
	for _, v := range d.Services {
		got += v.ID
	}
	if got != "cab" || d.Hosts[0].ID != "h2" {
		t.Errorf("order = %s, first host %s", got, d.Hosts[0].ID)
	}
}

func TestParseBackup(t *testing.T) {
	// The format of Backup.kt in the Argus app.
	plain := `{"hosts":[{"id":"pc","name":"PC","addresses":[{"label":"LAN","address":"10.0.0.4","priority":1,"ssid":""}]},{"id":"old","name":"Old","addresses":[]}],
		"services":[{"id":"s","name":"S","type":"sonarr","host":"pc","scheme":"http","port":8989,"path":"/sonarr","apiKey":"k"},{"id":"a","name":"Agent","type":"agent","host":"pc","scheme":"http","port":7780,"path":"","apiKey":"t"}],
		"ssh":[{"password":"x"}]}`
	salt, iv := bytes.Repeat([]byte{4}, 16), bytes.Repeat([]byte{5}, 12)
	key, err := pbkdf2.Key(sha256.New, "hunter22", salt, 1000, 32)
	must(t, err)
	block, err := aes.NewCipher(key)
	must(t, err)
	gcm, err := cipher.NewGCM(block)
	must(t, err)
	raw, err := json.Marshal(map[string]any{
		"format": "argus-backup", "version": 1, "encrypted": true, "iterations": 1000,
		"salt": salt, "iv": iv, "data": gcm.Seal(nil, iv, []byte(plain), nil),
	})
	must(t, err)
	if _, _, err := ParseBackup(raw, "wrong"); err == nil {
		t.Error("wrong password accepted")
	}
	hosts, list, err := ParseBackup(raw, "hunter22")
	must(t, err)
	if len(hosts) != 1 || len(list) != 1 || list[0].APIKey != "k" {
		t.Fatalf("got %+v %+v", hosts, list)
	}
	s, _, _ := openTest(t)
	must(t, s.Import(hosts, list))
}

// A login or key stays with the computer it is meant for.
func TestKeysDoNotFollowRedirects(t *testing.T) {
	var got []string
	elsewhere := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { got = append(got, r.Header.Get("X-Api-Key")) }))
	t.Cleanup(elsewhere.Close)
	_, port, _ := net.SplitHostPort(elsewhere.Listener.Addr().String())
	target := "http://localhost:" + port // the service is 127.0.0.1
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target, http.StatusTemporaryRedirect)
	}))
	t.Cleanup(srv.Close)

	f := &fetcher{ctx: t.Context(), base: srv.URL, client: keyClient(nil)}
	if _, _, err := f.do(http.MethodGet, "/", nil, map[string]string{"X-Api-Key": key32}); !errors.Is(err, errElsewhere) || len(got) != 0 {
		t.Errorf("to another address: %v, sent %q", err, got)
	}
	target = elsewhere.URL
	if _, _, err := f.do(http.MethodGet, "/", nil, map[string]string{"X-Api-Key": key32}); err != nil || len(got) != 1 {
		t.Errorf("on the same computer: %v, sent %q", err, got)
	}
}

func TestBadCertificateIsNotDown(t *testing.T) {
	s, m, _ := openTest(t)
	keys := 0
	srv := httptest.NewTLSServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Api-Key") != "" {
			keys++
		}
	}))
	t.Cleanup(srv.Close)
	srv.Config.ErrorLog = slog.NewLogLogger(slog.DiscardHandler, slog.LevelError)
	_, port, _ := net.SplitHostPort(srv.Listener.Addr().String())
	n, _ := strconv.Atoi(port)
	must(t, s.PutHost(Host{ID: "pc", Name: "PC", Addresses: []Address{{Label: "LAN", Address: "127.0.0.1"}}}))
	must(t, s.PutService(Service{ID: "a", Name: "a", Type: "sonarr", Scheme: "https", Host: "pc", Port: n, APIKey: key32}, false))
	m.CheckAll(t.Context())
	if st := m.status["a"]; !st.Online || st.Certificate != "can't be trusted" {
		t.Errorf("got %+v", st)
	}
	if keys > 0 {
		t.Error("a key went to a server that can't be trusted")
	}
}
