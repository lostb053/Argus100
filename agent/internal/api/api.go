// Package api serves the agent's HTTP endpoints.
package api

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/lostb053/Argus100/agent/internal/calm"
	"github.com/lostb053/Argus100/agent/internal/collect"
	"github.com/lostb053/Argus100/agent/internal/eyes"
	"github.com/lostb053/Argus100/agent/internal/fix"
	"github.com/lostb053/Argus100/agent/internal/guard"
	"github.com/lostb053/Argus100/agent/internal/health"
	"github.com/lostb053/Argus100/agent/internal/reliability"
	"github.com/lostb053/Argus100/agent/internal/web"
)

// SnapshotSource supplies the latest host snapshots.
type SnapshotSource interface {
	Snapshots() []collect.Snapshot
}

// ReliabilitySource supplies the reliability report.
type ReliabilitySource interface {
	Report(ctx context.Context) (*reliability.Report, error)
	History(ctx context.Context, period time.Duration) (*reliability.History, error)
}

// PastSource supplies how everything was.
type PastSource interface {
	Rewind(ctx context.Context, period time.Duration, live []eyes.Eye) (*eyes.Rewind, error)
}

// Logs are what the agent remembers. Each may be nil, for none.
type Logs struct {
	Reliability ReliabilitySource
	Past        PastSource
}

// Status is the body of GET /v1/status.
type Status struct {
	Agent AgentInfo `json:"agent"`
	Hosts []Host    `json:"hosts"`
	// Problems is everything worth attention, so clients need no rules of their own.
	Problems []health.Problem `json:"problems"`
	// Eyes is everything that is watched, for a picture of all of it at once.
	Eyes []eyes.Eye `json:"eyes"`
	// Checks are the logins and backups among them, with what was found.
	Checks []guard.Public `json:"checks"`
	// Custom are the fixes that people wrote, which can be run with POST /v1/fix.
	Custom []fix.Offer `json:"custom"`
	// Paused is what is left alone for now. Its problems are not listed.
	Paused []calm.Pause `json:"paused"`
	// Update is the version that is out and newer than this one, if the agent is
	// set to look for one.
	Update string `json:"update,omitempty"`
}

// Host is a snapshot with its verdict.
type Host struct {
	collect.Snapshot
	Level health.Level `json:"level"`
}

func newStatus(agent AgentInfo, snaps []collect.Snapshot, svc Services) Status {
	st := Status{Agent: agent, Hosts: make([]Host, len(snaps)), Problems: svc.AllProblems(snaps), Paused: svc.Calm.Pauses(), Checks: []guard.Public{}, Custom: []fix.Offer{}}
	st.Eyes = eyes.Look(snaps, svc.now(), svc.checks())
	if svc.News != nil {
		st.Update = svc.News()
	}
	if svc.Guard != nil {
		st.Checks = svc.Guard.List()
	}
	if svc.Fixes != nil {
		svc.Fixes.Mark(st.Problems, snaps)
		st.Custom = svc.Fixes.Offers()
	}
	for i, s := range snaps {
		st.Hosts[i] = Host{Snapshot: s, Level: health.HostLevel(s)}
	}
	return st
}

// AgentInfo describes the agent itself.
type AgentInfo struct {
	Version   string    `json:"version"`
	StartedAt time.Time `json:"startedAt"`
}

// Handler returns the API routes:
//
//	GET /v1/ping    no auth, for plain online checks
//	GET /v1/status  bearer token
//	GET /v1/reliability  bearer token; 503 when there is no log
//	GET /v1/history?hours=24  bearer token; CPU and memory over time, likewise
//	GET /v1/rewind?hours=24  bearer token; how everything was, likewise
//	GET /           the status page (asks for the token itself)
//
// and those of svc; see Services.
func Handler(src SnapshotSource, logs Logs, svc Services, token, version string, started time.Time) http.Handler {
	mux := http.NewServeMux()
	svc.register(mux, token)
	web.Register(mux)
	mux.HandleFunc("GET /v1/ping", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "version": version})
	})
	mux.Handle("GET /v1/status", requireToken(token, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, newStatus(AgentInfo{Version: version, StartedAt: started}, src.Snapshots(), svc))
	})))
	mux.Handle("GET /v1/reliability", requireToken(token, logHandler(logs.Reliability != nil, func(r *http.Request) (any, error) { return logs.Reliability.Report(r.Context()) })))
	mux.Handle("GET /v1/history", requireToken(token, logHandler(logs.Reliability != nil, func(r *http.Request) (any, error) { return logs.Reliability.History(r.Context(), period(r)) })))
	mux.Handle("GET /v1/rewind", requireToken(token, logHandler(logs.Past != nil, func(r *http.Request) (any, error) {
		return logs.rewind(r.Context(), period(r), newStatus(AgentInfo{}, src.Snapshots(), svc).Eyes)
	})))
	return mux
}

// Rewind is the body of GET /v1/rewind.
type Rewind struct {
	*eyes.Rewind
	// History is that of GET /v1/history for the same period.
	History *reliability.History `json:"history,omitempty"`
}

func (l Logs) rewind(ctx context.Context, period time.Duration, live []eyes.Eye) (*Rewind, error) {
	past, err := l.Past.Rewind(ctx, period, live)
	if err != nil || l.Reliability == nil {
		return &Rewind{Rewind: past}, err
	}
	h, err := l.Reliability.History(ctx, period)
	if err != nil {
		return nil, err
	}
	for _, m := range h.Hosts {
		for _, p := range m.Points {
			i := (p.At + h.StepSec/2 - past.From.Unix()) * int64(len(past.Steps)) / int64(period.Seconds())
			if i < 0 || i >= int64(len(past.Steps)) {
				continue
			}
			if s := &past.Steps[i]; s.Load == nil || *s.Load < p.CPU {
				s.Load = &p.CPU
			}
		}
	}
	return &Rewind{past, h}, nil
}

// period is how far back a request asks for: a day, unless it says otherwise.
func period(r *http.Request) time.Duration {
	hours, err := strconv.Atoi(r.URL.Query().Get("hours"))
	if err != nil {
		hours = 24
	}
	return min(time.Duration(max(hours, 1))*time.Hour, eyes.MaxPeriod)
}

// logHandler answers with what read gets from a log, if that is open.
func logHandler(open bool, read func(*http.Request) (any, error)) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !open {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "the history could not be opened; see the agent's log"})
			return
		}
		rep, err := read(r)
		if err != nil {
			slog.Error("history", "path", r.URL.Path, "err", err)
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "the history could not be read"})
			return
		}
		writeJSON(w, http.StatusOK, rep)
	})
}

func requireToken(token string, next http.Handler) http.Handler {
	want := []byte(token)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !ok || subtle.ConstantTimeCompare([]byte(got), want) != 1 {
			w.Header().Set("WWW-Authenticate", `Bearer realm="argus-agent"`)
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "missing or wrong token"})
			return
		}
		next.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}
