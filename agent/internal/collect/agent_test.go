package collect

import (
	"context"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/lostb053/Argus100/agent/internal/pin"
)

func TestAgentCollect(t *testing.T) {
	const token = "0123456789abcdef"
	body := `{"hosts":[{"name":"other","source":"ssh","ok":true},
		{"name":"server","source":"local","ok":true,"level":"ok","host":{"hostname":"debian"},"drives":[{"device":"sda","passed":true}]}]}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+token {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()
	ctx := context.Background()

	a := NewAgent(srv.URL+"/", token)
	defer func() { _ = a.Close() }()
	if _, err := a.ReadDrives(ctx); err == nil {
		t.Error("drives before the first answer")
	}
	s, err := a.Collect(ctx)
	if err != nil || s.Host.Hostname != "debian" {
		t.Fatalf("snapshot = %+v, err %v", s, err)
	}
	if d, err := a.ReadDrives(ctx); err != nil || len(d) != 1 {
		t.Errorf("drives = %+v, err %v", d, err)
	}

	if _, err := NewAgent(srv.URL, "wrong-token-000000").Collect(ctx); FailureKind(err) != FailAuth {
		t.Errorf("wrong token: %v", err)
	}
	body = `{"hosts":[{"name":"server","source":"local","ok":false,"error":"cpu: boom"}]}`
	if _, err := a.Collect(ctx); FailureKind(err) != FailOther {
		t.Errorf("failing agent: %v", err)
	}
	body = `{"hosts":[]}`
	if _, err := a.Collect(ctx); err == nil {
		t.Error("an agent without its own machine was accepted")
	}
	srv.Close()
	if _, err := NewAgent(srv.URL, token).Collect(ctx); FailureKind(err) != FailRefused {
		t.Errorf("closed port: %v (%s)", err, FailureKind(err))
	}
}

// A redirect must not carry the token to another address.
func TestAgentIgnoresRedirects(t *testing.T) {
	followed := false
	target := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { followed = true }))
	defer target.Close()
	srv := httptest.NewServer(http.RedirectHandler(target.URL, http.StatusFound))
	defer srv.Close()
	if _, err := NewAgent(srv.URL, "0123456789abcdef").Collect(context.Background()); err == nil || followed {
		t.Errorf("err = %v, followed = %v", err, followed)
	}
}

func TestAgentOverHTTPS(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer a.token" {
			t.Errorf("got %q", r.Header.Get("Authorization"))
		}
		_, _ = w.Write([]byte(`{"hosts":[{"name":"server","source":"local","ok":true}]}`))
	}))
	defer srv.Close()
	at := "http" + strings.TrimPrefix(srv.URL, "https")
	if _, err := NewAgent(at, pin.Join("a.token", pin.Of(srv.Certificate()))).Collect(context.Background()); err != nil {
		t.Error(err)
	}
	if _, err := NewAgent(at, pin.Join("a.token", base64.RawURLEncoding.EncodeToString(make([]byte, 32)))).Collect(context.Background()); err == nil || !strings.Contains(err.Error(), "not the agent") {
		t.Errorf("another agent: %v", err)
	}
}
