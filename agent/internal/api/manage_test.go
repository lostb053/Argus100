package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime/multipart"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/lostb053/Argus100/agent/internal/checks"
	"github.com/lostb053/Argus100/agent/internal/collect"
	"github.com/lostb053/Argus100/agent/internal/data"
	"github.com/lostb053/Argus100/agent/internal/pause"
	"github.com/lostb053/Argus100/agent/internal/services"
)

func openStore(t *testing.T) (*data.DB, *services.Store) {
	t.Helper()
	db, err := data.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	st, err := services.OpenStore(db)
	if err != nil {
		t.Fatal(err)
	}
	return db, st
}

func managed(t *testing.T) http.Handler {
	t.Helper()
	db, st := openStore(t)
	m := services.NewMonitor(st, db, slog.New(slog.DiscardHandler))
	g, err := checks.New(db, []checks.Machine{{Name: "pc", Local: true, Folders: collect.NewLocal(nil, nil)}}, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	pauses, err := pause.New(db, []services.Place{{Name: "pc", Local: true}, {Name: "server", Address: "192.0.2.9"}}, m.Now)
	if err != nil {
		t.Fatal(err)
	}
	return opened(t, staticSource{}, Logs{}, Services{Store: st, Pauses: pauses, Access: keeper(t, db), Monitor: m, Checks: g, Listen: []string{"192.0.2.7:7780"}, Logins: []services.Login{{Name: "server", Address: "192.0.2.9:22", User: "me"}}}, "1", time.Unix(0, 0))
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
		{"GET", "/v1/pairing"}, {"POST", "/v1/pairing"}, {"GET", "/v1/access"}, {"DELETE", "/v1/access/x"}, {"PUT", "/v1/access/plain"}, {"PUT", "/v1/access/shared"}, {"PUT", "/v1/access/certificate"}, {"POST", "/v1/access/code"}, {"POST", "/v1/access/agent"},
		{"GET", "/v1/checks"}, {"PUT", "/v1/checks/a"}, {"DELETE", "/v1/checks/a"}, {"POST", "/v1/checks/a/look"},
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
	step("GET", "/v1/keys", "", 403, "paired phone")
	step("POST", "/v1/pairing", `{"addresses":["203.0.113.1"]}`, 400, "choose")
	step("POST", "/v1/pairing", `{"addresses":["192.0.2.7"]}`, 200, "data:image/png")

	rec := call(h, "GET", "/v1/services", "", other, token)
	if b := rec.Body.String(); strings.Contains(b, "secretkey") || !strings.Contains(b, `"canManage":false`) || !strings.Contains(b, `"TV"`) {
		t.Errorf("list for another machine = %s", b)
	}
}

// Somebody who adds a service to a machine that the agent reads has entered that
// machine before, and shouldn't have to do it again.
func TestServiceOnAMachineTheAgentReads(t *testing.T) {
	h := managed(t)
	put := func(id, body string, want int) {
		t.Helper()
		if rec := call(h, "PUT", "/v1/services/"+id, body, here, token); rec.Code != want {
			t.Fatalf("%s = %d %s", body, rec.Code, rec.Body)
		}
	}
	type answer struct {
		Hosts    []services.Host
		Services []services.Public
		Machines []pause.Machine
	}
	list := func(from string) (l answer) {
		t.Helper()
		if err := json.Unmarshal(call(h, "GET", "/v1/services", "", from, token).Body.Bytes(), &l); err != nil {
			t.Fatal(err)
		}
		return l
	}
	if l := list(here); len(l.Hosts) != 0 || len(l.Machines) != 2 || l.Machines[1].Host != "" || len(l.Machines[0].Addresses) == 0 {
		t.Fatalf("before: %+v", l)
	}
	if l := list(other); len(l.Machines) != 0 {
		t.Errorf("another machine learns the addresses: %+v", l.Machines)
	}
	put("x", `{"name":"X","type":"generic","host":"machine:nowhere","port":1}`, 400)
	put("x", `{"name":"X","type":"generic","host":"machine:server","port":0}`, 400)
	if l := list(here); len(l.Hosts) != 0 {
		t.Errorf("a refused service left a host behind: %+v", l.Hosts)
	}
	put("a", `{"name":"A","type":"generic","host":"machine:server","port":1}`, 200)
	put("b", `{"name":"B","type":"generic","host":"machine:server","port":2}`, 200)
	l := list(here)
	if len(l.Hosts) != 1 || l.Hosts[0].Name != "server" || l.Hosts[0].Addresses[0].Address != "192.0.2.9" || l.Machines[1].Host != l.Hosts[0].ID {
		t.Fatalf("after: %+v", l)
	}
	for _, s := range l.Services {
		if s.Host != l.Hosts[0].ID {
			t.Errorf("%s is on %s", s.Name, s.Host)
		}
	}
}

func TestServicesUnavailable(t *testing.T) {
	h := opened(t, staticSource{}, Logs{}, Services{}, "1", time.Unix(0, 0))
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

func TestBackupAndRestore(t *testing.T) {
	db, st := openStore(t)
	restarts, got := 0, ""
	h := opened(t, staticSource{}, Logs{}, Services{Store: st, Access: keeper(t, db), Backups: Backups{
		Write: func(w io.Writer, password string) error {
			if password == "" {
				return errors.New("no password")
			}
			_, err := io.WriteString(w, "zipped")
			return err
		},
		Restore: func(r io.ReaderAt, size int64, password string) error {
			b, err := io.ReadAll(io.NewSectionReader(r, 0, size))
			got = string(b) + "/" + password
			return err
		},
		Restart: func() { restarts++ },
	}}, "1", time.Unix(0, 0))
	if c := call(h, "POST", "/v1/backup", `{"password":"p"}`, other, token).Code; c != http.StatusForbidden {
		t.Errorf("from another machine = %d", c)
	}
	if r := call(h, "POST", "/v1/backup", `{}`, here, token); r.Code != http.StatusBadRequest || !strings.Contains(r.Body.String(), "no password") {
		t.Errorf("without a password = %d %s", r.Code, r.Body)
	}
	if r := call(h, "POST", "/v1/backup", `{"password":"p"}`, here, token); r.Code != http.StatusOK || r.Body.String() != "zipped" || r.Header().Get("Content-Type") != "application/zip" {
		t.Errorf("backup = %d %s", r.Code, r.Body)
	}
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	_ = form.WriteField("password", "pä ss")
	f, _ := form.CreateFormFile("file", "b.zip")
	_, _ = f.Write([]byte("zipped"))
	_ = form.Close()
	req := httptest.NewRequest("POST", "/v1/restore", &body)
	req.RemoteAddr = here
	req.Header.Set("Content-Type", form.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || got != "zipped/pä ss" || restarts != 1 {
		t.Errorf("restore = %d %s, got %q, %d restarts", rec.Code, rec.Body, got, restarts)
	}
}
