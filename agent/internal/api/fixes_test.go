package api

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/lostb053/Argus100/agent/internal/collect"
	"github.com/lostb053/Argus100/agent/internal/fix"
	"github.com/lostb053/Argus100/agent/internal/services"
)

// shop is a program that can be started again.
type shop struct {
	t       *testing.T
	address string
	server  *httptest.Server
	denied  bool
}

func (s *shop) open() {
	s.t.Helper()
	l, err := net.Listen("tcp", s.address)
	if err != nil {
		s.t.Fatal(err)
	}
	s.address = l.Addr().String()
	s.server = httptest.NewUnstartedServer(http.NotFoundHandler())
	_ = s.server.Listener.Close()
	s.server.Listener = l
	s.server.Start()
}

func (s *shop) Ways(_ context.Context, ports []collect.Served, _ []string) (map[int]collect.Way, map[string]collect.Way, error) {
	out := map[int]collect.Way{}
	for _, p := range ports {
		out[p.Port] = collect.Way{Kind: collect.WayProgram, Name: "shop", Path: "/opt/shop", Line: "shop --password=1234", Denied: s.denied}
	}
	return out, nil, nil
}
func (s *shop) Start(context.Context, collect.Way) error      { s.open(); return nil }
func (*shop) Allow(context.Context, []string) (string, error) { return "", nil }

// Script prints what is asked of it, and fails when that is "fail".
func (*shop) Script(_ context.Context, script string) (string, error) {
	if script == "fail" {
		return "hunter2", fmt.Errorf("%w with code 3", collect.ErrScript)
	}
	return script, nil
}

func TestFixes(t *testing.T) {
	s := &shop{t: t, address: "127.0.0.1:0"}
	s.open()
	t.Cleanup(func() { s.server.Close() })
	_, port, _ := net.SplitHostPort(s.address)

	db, st := openStore(t)
	log := slog.New(slog.DiscardHandler)
	m := services.NewMonitor(st, db, log)
	f, err := fix.New(db, []fix.Machine{{Name: "pc", Local: true, Starter: s, Look: func(context.Context) {}}}, m, func() []collect.Snapshot { return nil }, log)
	if err != nil {
		t.Fatal(err)
	}
	h := opened(t, staticSource{}, Logs{}, Services{Store: st, Access: keeper(t, db), Monitor: m, Fixes: f}, "1", time.Unix(0, 0))
	step := func(method, path, body, from string, want int, contains string) string {
		t.Helper()
		rec := call(h, method, path, body, from, token)
		if rec.Code != want || !strings.Contains(rec.Body.String(), contains) {
			t.Fatalf("%s %s %s = %d %s", method, path, body, rec.Code, rec.Body)
		}
		return rec.Body.String()
	}
	step("PUT", "/v1/hosts/pc", `{"name":"PC","addresses":[{"address":"127.0.0.1"}]}`, here, 200, "")
	step("PUT", "/v1/services/shop", `{"name":"Shop","type":"generic","host":"pc","port":`+port+`}`, here, 200, "")
	m.CheckAll(t.Context())

	const key = "service:shop"
	step("GET", "/v1/fixes", "", other, 403, "own computer")
	step("PUT", "/v1/fixes", `{"on":true}`, other, 403, "own computer")
	step("POST", "/v1/fixes/find", "", other, 403, "own computer")
	step("GET", "/v1/fixes", "", here, 200, `{"on":false,"fixes":[],"allow":[],"custom":[],"machines":["pc"]}`)
	step("POST", "/v1/fix", `{"key":"`+key+`"}`, here, 403, "switched off")
	if got := step("PUT", "/v1/fixes", `{"on":true}`, here, 200, `"does":`+strconv.Quote(filepath.FromSlash("/opt/shop"))); strings.Contains(got, "1234") {
		t.Errorf("the password is shown: %s", got)
	}
	step("POST", "/v1/fix", `{"key":"`+key+`"}`, here, 200, "fine again already")
	step("POST", "/v1/fix", `{"key":"pc:down"}`, here, 404, "doesn't know")

	s.server.Close()
	step("POST", "/v1/fix", `{"key":"`+key+`"}`, here, 200, "Shop answers again after")

	// A phone needs to know the pairing secret, for each time anew.
	s.server.Close()
	ask := func(secret []byte, signed, wanted string) string {
		var in struct{ Challenge string }
		if err := json.Unmarshal([]byte(step("POST", "/v1/fix/challenge", "", other, 200, "")), &in); err != nil {
			t.Fatal(err)
		}
		return fmt.Sprintf(`{"key":%q,"challenge":%q,"proof":%q}`, wanted, in.Challenge, base64.StdEncoding.EncodeToString(fixProof(secret, in.Challenge, signed)))
	}
	good := ask(st.PairingSecret(), key, key)
	for what, body := range map[string]string{
		"only the token": `{"key":"` + key + `"}`, "another secret": ask([]byte("guess"), key, key), "signed for something else": ask(st.PairingSecret(), "service:other", key),
		"no secret": ask(nil, key, key), "an invented challenge": strings.Replace(good, `"challenge":"`, `"challenge":"X`, 1),
	} {
		if rec := call(h, "POST", "/v1/fix", body, other, token); rec.Code != http.StatusForbidden {
			t.Errorf("%s: %d %s", what, rec.Code, rec.Body)
		}
	}
	step("POST", "/v1/fix", good, other, 200, "Shop answers again after")
	step("POST", "/v1/fix", good, other, 403, "pair")

	s.denied = true
	step("POST", "/v1/fixes/find", "", here, 200, `"denied":true`)
	step("POST", "/v1/fix", `{"key":"`+key+`"}`, here, 409, "may not start")
	step("PUT", "/v1/fixes", `{"on":false}`, here, 200, `{"on":false,"fixes":[],"allow":[],"custom":[],"machines":["pc"]}`)
}

func TestCustomFixes(t *testing.T) {
	db, st := openStore(t)
	log := slog.New(slog.DiscardHandler)
	m := services.NewMonitor(st, db, log)
	f, err := fix.New(db, []fix.Machine{{Name: "pc", Local: true, Starter: &shop{t: t}, Look: func(context.Context) {}}}, m, func() []collect.Snapshot { return nil }, log)
	if err != nil {
		t.Fatal(err)
	}
	h := opened(t, staticSource{}, Logs{}, Services{Store: st, Access: keeper(t, db), Monitor: m, Fixes: f}, "1", time.Unix(0, 0))
	step := func(method, path, body, from string, want int, contains string) string {
		t.Helper()
		rec := call(h, method, path, body, from, token)
		if rec.Code != want || !strings.Contains(rec.Body.String(), contains) {
			t.Fatalf("%s %s %s = %d %s", method, path, body, rec.Code, rec.Body)
		}
		return rec.Body.String()
	}
	const one, body = "/v1/fixes/custom/one", `{"name":"Clear the cache","script":"echo hunter2"}`
	step("PUT", one, body, other, 403, "own computer")
	step("PUT", one, `{"name":"","script":"x"}`, here, 400, "name")
	step("PUT", one, `{"name":"x","host":"nas","script":"x"}`, here, 400, "nas")
	step("PUT", one, body, here, 200, `"script":"echo hunter2"`)
	step("DELETE", one, "", other, 403, "own computer")
	step("DELETE", "/v1/fixes/custom/two", "", here, 404, "no such fix")

	// While fixes are off, nothing is offered or run.
	step("GET", "/v1/status", "", other, 200, `"custom":[]`)
	step("POST", "/v1/fix", `{"key":"custom:one"}`, here, 403, "switched off")
	step("PUT", "/v1/fixes", `{"on":true}`, here, 200, `"key":"custom:one"`)

	// A phone sees its name, and neither the script nor what it prints.
	secret := func(text string) {
		t.Helper()
		if strings.Contains(text, "hunter2") {
			t.Errorf("a phone gets to see it: %s", text)
		}
	}
	secret(step("GET", "/v1/status", "", other, 200, `"custom":[{"key":"custom:one","name":"Clear the cache","host":"pc"}]`))
	step("POST", "/v1/fix", `{"key":"custom:one"}`, here, 200, "hunter2")
	step("POST", "/v1/fix", `{"key":"custom:one"}`, other, 403, "pair")
	signed := func() string {
		var in struct{ Challenge string }
		if err := json.Unmarshal([]byte(step("POST", "/v1/fix/challenge", "", other, 200, "")), &in); err != nil {
			t.Fatal(err)
		}
		return fmt.Sprintf(`{"key":"custom:one","challenge":%q,"proof":%q}`, in.Challenge, base64.StdEncoding.EncodeToString(fixProof(st.PairingSecret(), in.Challenge, "custom:one")))
	}
	secret(step("POST", "/v1/fix", signed(), other, 200, "Clear the cache is done"))
	step("PUT", one, `{"name":"Clear the cache","script":"fail"}`, here, 200, "")
	secret(step("POST", "/v1/fix", signed(), other, 409, "agent's window"))
	step("GET", "/v1/fixes", "", here, 200, `"well":false,"output":"hunter2"`)
	step("DELETE", one, "", here, 200, `"custom":[]`)
	step("POST", "/v1/fix", `{"key":"custom:one"}`, here, 404, "")
}

// The Argus app has the same numbers in its own test (FixesTest.kt).
func TestFixProof(t *testing.T) {
	secret := make([]byte, 32)
	for i := range secret {
		secret[i] = byte(i)
	}
	if got := base64.StdEncoding.EncodeToString(fixProof(secret, "CHALLENGE", "service:shop")); got != "0ARYmhpevbJwmy2I+ZXqr8Z10Dx6/PwJ0Mmtu5Hx/ro=" {
		t.Errorf("got %s", got)
	}
	if got := base64.StdEncoding.EncodeToString(fixProof(secret, "CHALLENGE", "service:shop\x00restart")); got != "7oMUX8HUDVyQbM8ri3XBoT4lKHLrdtFnrVUzcnaML64=" {
		t.Errorf("proof of more = %s", got)
	}
}

func TestChallenges(t *testing.T) {
	now := time.Unix(0, 0)
	c := newChallenges(func() time.Time { return now })
	old := c.next()
	now = now.Add(2 * time.Minute)
	if c.use(old) || c.use("") {
		t.Error("an old one, or none, was accepted")
	}
	mine := c.next()
	for range 1000 {
		c.next()
	}
	if !c.use(mine) || c.use(mine) {
		t.Error("one that was given out counts, once, however many others were asked for")
	}
	if c.use("9"+c.next()) || c.use(newChallenges(c.now).next()) {
		t.Error("one with another time, or of another agent, was accepted")
	}
	now = now.Add(2 * time.Minute)
	if c.use(mine) || !c.use(c.next()) || len(c.used) != 1 {
		t.Errorf("%d are remembered", len(c.used))
	}
}
