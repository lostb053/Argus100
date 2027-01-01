package api

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/lostb053/Argus100/agent/internal/access"
	"github.com/lostb053/Argus100/agent/internal/collect"
	"github.com/lostb053/Argus100/agent/internal/data"
	"github.com/lostb053/Argus100/agent/internal/health"
	"github.com/lostb053/Argus100/agent/internal/reliability"
	"github.com/lostb053/Argus100/agent/internal/watched"
)

type staticSource []collect.Snapshot

func (s staticSource) Snapshots() []collect.Snapshot { return s }

const token = "0123456789abcdef"

// keeper lets in the token from anywhere, as it was up to version 1.6.
func keeper(t *testing.T, db *data.DB) *access.Keeper {
	t.Helper()
	if db == nil {
		var err error
		if db, err = data.Open(t.TempDir()); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = db.Close() })
	}
	k, err := access.Open(db, token, slog.New(slog.DiscardHandler))
	if err == nil {
		err = k.SetShared(true)
	}
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func opened(t *testing.T, src SnapshotSource, logs Logs, svc Services, version string, started time.Time) http.Handler {
	t.Helper()
	if svc.Access == nil {
		svc.Access = keeper(t, nil)
	}
	return Handler(src, logs, svc, version, started)
}

func TestEndpoints(t *testing.T) {
	h := opened(t, staticSource{{Name: "server", OK: true}}, Logs{}, Services{}, "1.2.3", time.Unix(0, 0))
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
		{"past script", "GET", "/past.js", "", http.StatusOK},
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
	h := opened(t, staticSource{{Name: "server", Source: "ssh", OK: true, Drives: []collect.Drive{{Device: "sda", Passed: new(true), WearPercent: new(93)}},
		Memory: &collect.Memory{UsedPercent: 84}}}, Logs{}, Services{}, "1.2.3", time.Unix(0, 0))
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
	if d := st.Hosts[0].Drives; len(d) != 1 || d[0].Device != "sda" || d[0].Level != health.Warn {
		t.Errorf("drives = %+v, want one that is worn", d)
	}
	if len(st.Worth) != 1 || st.Worth[0] != "server memory: 84% full" {
		t.Errorf("worth = %q", st.Worth)
	}
}

type pastFunc func(period time.Duration, live []watched.Item) *watched.Rewind

func (f pastFunc) Rewind(_ context.Context, period time.Duration, live []watched.Item) (*watched.Rewind, error) {
	return f(period, live), nil
}

type fakeLog struct{ history reliability.History }

func (*fakeLog) Report(context.Context) (*reliability.Report, error) {
	return &reliability.Report{}, nil
}

func (l *fakeLog) History(context.Context, time.Duration) (*reliability.History, error) {
	return &l.history, nil
}

func TestRewind(t *testing.T) {
	var asked time.Duration
	from := time.Unix(1000, 0)
	logs := Logs{
		Past: pastFunc(func(period time.Duration, live []watched.Item) *watched.Rewind {
			asked = period
			return &watched.Rewind{From: from, Eyes: []watched.Past{{Key: live[0].Key}}, Steps: make([]watched.Step, 4)}
		}),
		Reliability: &fakeLog{reliability.History{From: from, StepSec: 60, Hosts: []reliability.HostHistory{
			{Name: "a", Points: []reliability.Point{{At: 1000, CPU: 10}, {At: 1960, CPU: 20}}},
			{Name: "b", Points: []reliability.Point{{At: 1000, CPU: 5}, {At: 1900, CPU: 40}, {At: 9000, CPU: 99}}},
		}}},
	}
	get := func(query string) (r Rewind) {
		t.Helper()
		req := httptest.NewRequest("GET", "/v1/rewind"+query, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		opened(t, staticSource{{Name: "server"}}, logs, Services{}, "1", time.Unix(0, 0)).ServeHTTP(rec, req)
		if err := json.Unmarshal(rec.Body.Bytes(), &r); err != nil {
			t.Fatalf("%v in %s", err, rec.Body)
		}
		return r
	}
	for query, want := range map[string]time.Duration{"": 24 * time.Hour, "?hours=168": 168 * time.Hour, "?hours=0": time.Hour, "?hours=99999": watched.MaxPeriod} {
		if r := get(query); asked != want || r.Eyes[0].Key != "server:machine" {
			t.Errorf("%q asked for %v, want %v: %+v", query, asked, want, r)
		}
	}
	// The busiest machine counts, in steps of 15 minutes.
	r := get("?hours=1")
	if r.Steps[0].Load == nil || *r.Steps[0].Load != 10 || *r.Steps[1].Load != 40 || r.Steps[2].Load != nil || len(r.History.Hosts) != 2 {
		t.Errorf("steps %+v", r.Steps)
	}
}

func TestPageHeaders(t *testing.T) {
	h := opened(t, staticSource{}, Logs{}, Services{}, "1", time.Unix(0, 0))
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
