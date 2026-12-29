package api

import (
	"crypto/tls"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/lostb053/Argus100/agent/internal/access"
	"github.com/lostb053/Argus100/agent/internal/services"
)

func secure(h http.Handler, method, path, body, from, auth string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.RemoteAddr, r.TLS = from, &tls.ConnectionState{}
	if auth != "" {
		r.Header.Set("Authorization", "Bearer "+auth)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, r)
	return rec
}

func TestAccess(t *testing.T) {
	db, st := openStore(t)
	k := keeper(t, db)
	if err := k.SetShared(false); err != nil {
		t.Fatal(err)
	}
	if err := st.SetSharing(true); err != nil {
		t.Fatal(err)
	}
	told := []string{}
	h := opened(t, staticSource{}, Logs{}, Services{Store: st, Monitor: services.NewMonitor(st, db, slog.New(slog.DiscardHandler)), Access: k, Listen: []string{"192.0.2.7:7780"}, Entered: func(l access.Login) { told = append(told, l.Name) }}, "1", time.Unix(0, 0))
	var got struct {
		Link, Token, ID, Code string
		Secret                []byte
		Manage                bool
	}
	step := func(rec *httptest.ResponseRecorder, want int) {
		t.Helper()
		if rec.Code != want {
			t.Fatalf("got %d %s, not %d", rec.Code, rec.Body, want)
		}
		got.Token, got.Secret, got.Manage = "", nil, false
		_ = json.Unmarshal(rec.Body.Bytes(), &got)
	}
	step(call(h, "POST", "/v1/pairing", `{"addresses":["192.0.2.7"]}`, here, token), 200)
	u, err := url.Parse(got.Link)
	if err != nil || strings.Contains(got.Link, token) || u.Query().Get("fp") != k.Fingerprint() {
		t.Fatalf("link %s, %v", got.Link, err)
	}
	in := `{"kind":"phone","name":"Pixel","code":"` + u.Query().Get("code") + `"}`
	step(call(h, "POST", "/v1/enter", in, other, ""), 403)
	step(secure(h, "POST", "/v1/enter", in, other, ""), 200)
	phone := got.Token
	if len(got.Secret) == 0 || got.Manage || len(told) != 1 {
		t.Errorf("got %+v, told %v", got, told)
	}
	step(secure(h, "POST", "/v1/enter", in, other, ""), 403)
	step(secure(h, "GET", "/v1/keys", "", other, phone), 200)
	step(call(h, "GET", "/v1/keys", "", other, phone), 403)
	step(secure(h, "GET", "/v1/access", "", other, phone), 403)
	step(secure(h, "GET", "/v1/status", "", other, token), 401)

	step(call(h, "POST", "/v1/access/code", "", here, token), 200)
	step(secure(h, "POST", "/v1/enter", `{"kind":"browser","name":"Firefox","code":"`+got.Code+`"}`, other, ""), 200)
	browser := got.Token
	step(secure(h, "PUT", "/v1/hosts/pc", `{"name":"PC","addresses":[{"address":"127.0.0.1"}]}`, other, browser), 200)
	step(call(h, "PUT", "/v1/hosts/pc", `{"name":"PC","addresses":[{"address":"127.0.0.1"}]}`, other, browser), 403)
	step(secure(h, "GET", "/v1/access", "", other, browser), 200)
	step(secure(h, "DELETE", "/v1/access/"+k.List()[0].ID, "", other, browser), 200)
	step(secure(h, "DELETE", "/v1/me", "", other, browser), 401) // it removed itself, seen last
	step(secure(h, "GET", "/v1/status", "", other, phone), 200)
	step(secure(h, "DELETE", "/v1/me", "", other, phone), 200)
	step(secure(h, "GET", "/v1/status", "", other, phone), 401)
}
