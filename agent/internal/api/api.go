// Package api serves the agent's HTTP endpoints.
package api

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	"github.com/lostb053/Argus100/agent/internal/checks"
	"github.com/lostb053/Argus100/agent/internal/collect"
	"github.com/lostb053/Argus100/agent/internal/fix"
	"github.com/lostb053/Argus100/agent/internal/health"
	"github.com/lostb053/Argus100/agent/internal/pause"
	"github.com/lostb053/Argus100/agent/internal/reliability"
	"github.com/lostb053/Argus100/agent/internal/watched"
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
	Rewind(ctx context.Context, period time.Duration, live []watched.Item) (*watched.Rewind, error)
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
	// Worth names what is getting full but is no problem yet.
	Worth []string `json:"worth"`
	// Eyes is everything that is watched, for a picture of all of it at once.
	Eyes []watched.Item `json:"eyes"`
	// Checks are the logins and backups among them, with what was found.
	Checks []checks.Public `json:"checks"`
	// Custom are the fixes that people wrote, which can be run with POST /v1/fix.
	Custom []fix.Offer `json:"custom"`
	// Paused is what is left alone for now. Its problems are not listed.
	Paused []pause.Pause `json:"paused"`
	// Update is the version that is out and newer than this one, if the agent is
	// set to look for one.
	Update string `json:"update,omitempty"`
}

// Host is a snapshot with its verdict.
type Host struct {
	collect.Snapshot
	Level health.Level `json:"level"`
	// Drives are those of the snapshot, each with its verdict.
	Drives []Drive `json:"drives,omitempty"`
}

// Drive is a drive with its verdict.
type Drive struct {
	collect.Drive
	Level health.Level `json:"level"`
}

func newHost(s collect.Snapshot) Host {
	h := Host{Snapshot: s, Level: health.HostLevel(s)}
	for _, d := range s.Drives {
		l, _ := health.DriveLevel(d)
		h.Drives = append(h.Drives, Drive{d, l})
	}
	return h
}

func newStatus(agent AgentInfo, snaps []collect.Snapshot, svc Services) Status {
	st := Status{Agent: agent, Hosts: make([]Host, len(snaps)), Problems: svc.AllProblems(snaps), Worth: svc.WorthALook(snaps), Paused: svc.Pauses.Pauses(), Checks: []checks.Public{}, Custom: []fix.Offer{}}
	st.Eyes = watched.Look(snaps, svc.now(), svc.checks())
	if svc.News != nil {
		st.Update = svc.News()
	}
	if svc.Checks != nil {
		st.Checks = svc.Checks.List()
	}
	if svc.Fixes != nil {
		svc.Fixes.Mark(st.Problems, snaps)
		st.Custom = svc.Fixes.Offers()
	}
	for i, s := range snaps {
		st.Hosts[i] = newHost(s)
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
//	GET /v1/status  a login, as a bearer token
//	GET /v1/reliability  bearer token; 503 when there is no log
//	GET /v1/history?hours=24  bearer token; CPU and memory over time, likewise
//	GET /v1/rewind?hours=24  bearer token; how everything was, likewise
//	GET /           the status page (asks for the token itself)
//
// and those of svc; see Services.
func Handler(src SnapshotSource, logs Logs, svc Services, version string, started time.Time) http.Handler {
	mux := http.NewServeMux()
	g := gate{svc.Access}
	svc.register(mux, g)
	web.Register(mux, svc.Access.Plainly)
	mux.HandleFunc("GET /v1/ping", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "version": version})
	})
	mux.Handle("GET /v1/status", g.read(func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, newStatus(AgentInfo{Version: version, StartedAt: started}, src.Snapshots(), svc))
	}))
	mux.Handle("GET /v1/reliability", g.read(logHandler(logs.Reliability != nil, func(r *http.Request) (any, error) { return logs.Reliability.Report(r.Context()) })))
	mux.Handle("GET /v1/history", g.read(logHandler(logs.Reliability != nil, func(r *http.Request) (any, error) { return logs.Reliability.History(r.Context(), period(r)) })))
	mux.Handle("GET /v1/rewind", g.read(logHandler(logs.Past != nil, func(r *http.Request) (any, error) {
		return logs.rewind(r.Context(), period(r), newStatus(AgentInfo{}, src.Snapshots(), svc).Eyes)
	})))
	return mux
}

// Rewind is the body of GET /v1/rewind.
type Rewind struct {
	*watched.Rewind
	// History is that of GET /v1/history for the same period.
	History *reliability.History `json:"history,omitempty"`
}

func (l Logs) rewind(ctx context.Context, period time.Duration, live []watched.Item) (*Rewind, error) {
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
	return min(time.Duration(max(hours, 1))*time.Hour, watched.MaxPeriod)
}

// logHandler answers with what read gets from a log, if that is open.
func logHandler(open bool, read func(*http.Request) (any, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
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
	}
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}
