package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/lostb053/Argus100/agent/internal/collect"
	"github.com/lostb053/Argus100/agent/internal/eyes"
	"github.com/lostb053/Argus100/agent/internal/health"
)

type staticSource []collect.Snapshot

func (s staticSource) Snapshots() []collect.Snapshot { return s }

const token = "0123456789abcdef"

func TestEndpoints(t *testing.T) {
	h := Handler(staticSource{{Name: "server", OK: true}}, Logs{}, Services{}, token, "1.2.3", time.Unix(0, 0))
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
		{"rewind needs a token", "GET", "/v1/rewind", "", http.StatusUnauthorized},
		{"rewind without a log", "GET", "/v1/rewind", "Bearer " + token, http.StatusServiceUnavailable},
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
	h := Handler(staticSource{{Name: "server", Source: "ssh", OK: true}}, Logs{}, Services{}, token, "1.2.3", time.Unix(0, 0))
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

type pastFunc func(period time.Duration, live []eyes.Eye) *eyes.Rewind

func (f pastFunc) Rewind(_ context.Context, period time.Duration, live []eyes.Eye) (*eyes.Rewind, error) {
	return f(period, live), nil
}

func TestRewind(t *testing.T) {
	var asked time.Duration
	past := pastFunc(func(period time.Duration, live []eyes.Eye) *eyes.Rewind {
		asked = period
		return &eyes.Rewind{Eyes: []eyes.Past{{Key: live[0].Key, Was: []eyes.Was{{At: 1, Level: health.Down}, {At: 2, Gone: true}}}}}
	})
	h := Handler(staticSource{{Name: "server"}}, Logs{Past: past}, Services{}, token, "1", time.Unix(0, 0))
	for query, want := range map[string]time.Duration{"": 24 * time.Hour, "?hours=168": 168 * time.Hour, "?hours=0": time.Hour, "?hours=99999": eyes.MaxPeriod} {
		req := httptest.NewRequest("GET", "/v1/rewind"+query, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if asked != want || !strings.Contains(rec.Body.String(), `"key":"server:machine"`) || !strings.Contains(rec.Body.String(), `{"at":1,"level":"down"},{"at":2,"level":"unknown","gone":true}`) {
			t.Errorf("%q asked for %v, want %v: %s", query, asked, want, rec.Body)
		}
	}
}

func TestPageHeaders(t *testing.T) {
	h := Handler(staticSource{}, Logs{}, Services{}, token, "1", time.Unix(0, 0))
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
