package api

import (
	"context"
	"encoding/json"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lostb053/Argus100/agent/internal/services"
)

func managed(t *testing.T) http.Handler {
	t.Helper()
	dir := t.TempDir()
	st, err := services.OpenStore(filepath.Join(dir, "services.json"))
	if err != nil {
		t.Fatal(err)
	}
	m, err := services.NewMonitor(st, filepath.Join(dir, "uptime.db"), slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.Close() })
	return Handler(staticSource{}, nil, Services{Store: st, Monitor: m, Listen: []string{"192.0.2.7:7780"}, Logins: []services.Login{{Name: "server", Address: "192.0.2.9:22", User: "me"}}}, token, "1", time.Unix(0, 0))
}

func call(h http.Handler, method, path, body, from, auth string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.RemoteAddr = from
	req = req.WithContext(context.WithValue(req.Context(), http.LocalAddrContextKey, &net.TCPAddr{IP: net.ParseIP("192.0.2.7"), Port: 7780}))
	if auth != "" {
		req.Header.Set("Authorization", "Bearer "+auth)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

const (
	here  = "127.0.0.1:5000"
	own   = "192.0.2.7:5000"
	other = "192.0.2.8:5000"
)

func TestOnlyThisComputerManages(t *testing.T) {
	h := managed(t)
	routes := [][2]string{
		{"GET", "/v1/manage"}, {"PUT", "/v1/services/a"}, {"DELETE", "/v1/services/a"}, {"PUT", "/v1/hosts/a"}, {"DELETE", "/v1/hosts/a"},
		{"PUT", "/v1/order"}, {"POST", "/v1/services/discover"}, {"POST", "/v1/services/import"}, {"POST", "/v1/keys/fetch"}, {"PUT", "/v1/keys/sharing"},
		{"GET", "/v1/pairing"}, {"POST", "/v1/pairing"}, {"DELETE", "/v1/pairing"},
	}
	for _, r := range routes {
		if c := call(h, r[0], r[1], "{}", other, token).Code; c != http.StatusForbidden {
			t.Errorf("%s %s from another machine = %d", r[0], r[1], c)
		}
		if c := call(h, r[0], r[1], "{}", here, "").Code; c != http.StatusUnauthorized {
			t.Errorf("%s %s without a token = %d", r[0], r[1], c)
		}
	}
	for _, from := range []string{here, own, "[::1]:5000"} {
		if c := call(h, "GET", "/v1/manage", "", from, token).Code; c != http.StatusOK {
			t.Errorf("from %s = %d", from, c)
		}
	}
}

func TestManageServices(t *testing.T) {
	h := managed(t)
	step := func(method, path, body string, want int, contains string) {
		t.Helper()
		rec := call(h, method, path, body, here, token)
		if rec.Code != want || !strings.Contains(rec.Body.String(), contains) {
			t.Fatalf("%s %s = %d %s", method, path, rec.Code, rec.Body)
		}
	}
	step("PUT", "/v1/hosts/pc", `{"name":"PC","addresses":[{"address":"127.0.0.1"}]}`, 200, "")
	step("PUT", "/v1/services/s", `{"name":"Sonarr","type":"sonarr","host":"pc","port":1,"apiKey":"secretkey"}`, 200, "")
	step("PUT", "/v1/services/s", `{"name":"TV","type":"sonarr","host":"pc","port":1}`, 200, "")
	step("GET", "/v1/services", "", 200, `"hasKey":true`)
	step("PUT", "/v1/services/s", `{"name":"TV","type":"sonarr","host":"pc","port":0}`, 400, "port")
	step("PUT", "/v1/services/s", `{`, 400, "JSON")
	step("DELETE", "/v1/services/nope", "", 404, "")
	step("GET", "/v1/keys", "", 403, "off")
	step("PUT", "/v1/keys/sharing", `{"on":true}`, 200, "")
	step("GET", "/v1/keys", "", 200, `"salt"`)
	step("POST", "/v1/pairing", `{"addresses":["203.0.113.1"]}`, 400, "choose")
	step("POST", "/v1/pairing", `{"addresses":["192.0.2.7"]}`, 200, "data:image/png")

	rec := call(h, "GET", "/v1/services", "", other, token)
	if b := rec.Body.String(); strings.Contains(b, "secretkey") || !strings.Contains(b, `"canManage":false`) || !strings.Contains(b, `"TV"`) {
		t.Errorf("list for another machine = %s", b)
	}
}

func TestServicesUnavailable(t *testing.T) {
	h := Handler(staticSource{}, nil, Services{}, token, "1", time.Unix(0, 0))
	if c := call(h, "GET", "/v1/services", "", here, token).Code; c != http.StatusServiceUnavailable {
		t.Errorf("code = %d", c)
	}
}

func TestListOffersTerminals(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/v1/services", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	managed(t).ServeHTTP(rec, req)
	var got struct {
		Hosts, TerminalHosts []services.Host
		SSH                  []services.Terminal
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Hosts) != 0 || len(got.TerminalHosts) != 1 || len(got.SSH) != 1 {
		t.Fatalf("got %s", rec.Body)
	}
	if s := got.SSH[0]; s.Host != got.TerminalHosts[0].ID || s.Port != 22 || s.Username != "me" {
		t.Errorf("terminal %+v", s)
	}
}
