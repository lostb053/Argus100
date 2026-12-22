package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/lostb053/Argus100/agent/internal/collect"
)

type staticSource []collect.Snapshot

func (s staticSource) Snapshots() []collect.Snapshot { return s }

const token = "0123456789abcdef"

func TestEndpoints(t *testing.T) {
	h := Handler(staticSource{{Name: "server", OK: true}}, nil, Services{}, token, "1.2.3", time.Unix(0, 0))
	cases := []struct {
		name, method, path, auth string
		want                     int
	}{
		{"ping is open", "GET", "/v1/ping", "", http.StatusOK},
		{"status needs a token", "GET", "/v1/status", "", http.StatusUnauthorized},
		{"wrong token", "GET", "/v1/status", "Bearer nope", http.StatusUnauthorized},
		{"wrong scheme", "GET", "/v1/status", "Basic " + token, http.StatusUnauthorized},
		{"right token", "GET", "/v1/status", "Bearer " + token, http.StatusOK},
		{"reliability needs a token", "GET", "/v1/reliability", "", http.StatusUnauthorized},
		{"reliability without a log", "GET", "/v1/reliability", "Bearer " + token, http.StatusServiceUnavailable},
		{"no POST", "POST", "/v1/status", "Bearer " + token, http.StatusMethodNotAllowed},
		{"unknown path", "GET", "/v2/status", "Bearer " + token, http.StatusNotFound},
		{"status page is open", "GET", "/", "", http.StatusOK},
		{"page script", "GET", "/app.js", "", http.StatusOK},
		{"page style", "GET", "/style.css", "", http.StatusOK},
		{"services script", "GET", "/services.js", "", http.StatusOK},
		{"no directory listing", "GET", "/static/", "", http.StatusNotFound},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, tc.path, nil)
			if tc.auth != "" {
				req.Header.Set("Authorization", tc.auth)
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != tc.want {
				t.Fatalf("code = %d, want %d", rec.Code, tc.want)
			}
		})
	}
}

func TestStatusBody(t *testing.T) {
	h := Handler(staticSource{{Name: "server", Source: "ssh", OK: true}}, nil, Services{}, token, "1.2.3", time.Unix(0, 0))
	req := httptest.NewRequest("GET", "/v1/status", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	var st Status
	if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil {
		t.Fatal(err)
	}
	if st.Agent.Version != "1.2.3" || len(st.Hosts) != 1 || st.Hosts[0].Source != "ssh" {
		t.Fatalf("status = %+v", st)
	}
}

func TestPageHeaders(t *testing.T) {
	h := Handler(staticSource{}, nil, Services{}, token, "1", time.Unix(0, 0))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
	if ct := rec.Header().Get("Content-Type"); ct != "text/html; charset=utf-8" {
		t.Errorf("content type = %q", ct)
	}
	if csp := rec.Header().Get("Content-Security-Policy"); csp == "" || !strings.Contains(csp, "frame-ancestors 'none'") {
		t.Errorf("csp = %q", csp)
	}
	if !strings.Contains(rec.Body.String(), "Argus Agent") {
		t.Error("page body missing")
	}
}
