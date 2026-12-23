package services

import (
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestParseAbout(t *testing.T) {
	started := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	for body, want := range map[string]About{
		`{"appName":"Sonarr","version":"4.0.16.2944","startTime":"2026-12-20T10:00:00Z"}`: {Version: "4.0.16.2944", Started: started},
		`{"ServerName":"nuc","Version":"10.11.1"}`:                                        {Version: "10.11.1"},
		`{"dns_port":53,"version":"v0.107.71"}`:                                           {Version: "0.107.71"},
		`{"subsonic-response":{"status":"failed","serverVersion":"0.59.0 (abc)"}}`:        {Version: "0.59.0"},
		`"1.35.1"`: {Version: "1.35.1"},
		`<html>`:   {},
		`{}`:       {},
	} {
		if got := parseAbout([]byte(body)); got != want {
			t.Errorf("%s: %+v, want %+v", body, got, want)
		}
	}
}

func TestAskAbout(t *testing.T) {
	s, m, _ := openTest(t)
	now := time.Now()
	m.now = func() time.Time { return now }
	asked, version := 0, "4.0.1"
	v, _ := serve(t, s, "sonarr", "", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v3/system/status" {
			return
		}
		if asked++; r.Header.Get("X-Api-Key") != key32 {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = io.WriteString(w, `{"version":"`+version+`"}`)
	}))
	ask := func(after time.Duration, says, want string, times int) {
		t.Helper()
		now, version = now.Add(after), says
		m.CheckAll(t.Context())
		if got := m.About()["sonarr"].Version; got != want || asked != times {
			t.Errorf("it says %q, asked %d times; want %q, %d", got, asked, want, times)
		}
	}
	ask(0, "4.0.1", "", 0) // there is no key
	v.APIKey = strings.Repeat("0", 32)
	must(t, s.PutService(v, false))
	ask(0, "4.0.1", "", 1)
	ask(askEvery, "4.0.1", "", 1) // no use asking again so soon
	v.APIKey = key32
	must(t, s.PutService(v, false))
	ask(time.Second, "4.0.1", "4.0.1", 2)
	ask(time.Minute, "4.0.2", "4.0.1", 2)
	ask(askEvery, "4.0.2", "4.0.2", 3)
	ask(askEvery, "", "4.0.2", 4) // still starting
	// One that comes back may have been updated.
	m.status["sonarr"] = Status{failures: 1}
	ask(time.Second, "4.0.3", "4.0.3", 5)
}
