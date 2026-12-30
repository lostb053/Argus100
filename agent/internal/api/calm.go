package api

import (
	"errors"
	"net/http"
	"time"

	"github.com/lostb053/Argus100/agent/internal/calm"
	"github.com/lostb053/Argus100/agent/internal/collect"
	"github.com/lostb053/Argus100/agent/internal/health"
)

// AllProblems lists what is wrong with the machines, the services and the checks,
// and with the agent itself. It leaves out what is paused, and what only follows
// from a machine that is down.
func (s Services) AllProblems(snaps []collect.Snapshot) []health.Problem {
	return s.Calm.Quiet(append(health.Problems(snaps), s.Problems()...))
}

// WorthALook names what is getting full on the machines that aren't paused.
func (s Services) WorthALook(snaps []collect.Snapshot) []string {
	return health.WorthALook(s.Calm.Awake(snaps))
}

// Level is how bad things are.
func (s Services) Level(snaps []collect.Snapshot) health.Level {
	l := health.Overall(snaps)
	if awake := s.Calm.Awake(snaps); len(awake) < len(snaps) {
		l = max(health.OK, health.Overall(awake))
	}
	for _, p := range s.AllProblems(snaps) {
		l = max(l, p.Level)
	}
	return l
}

// Pausing is a request for a pause.
type Pausing struct {
	Key string `json:"key"`
	// Minutes is how long it lasts. 0 ends it.
	Minutes int `json:"minutes"`
}

// registerCalm adds, only for requests from the agent's own computer:
//
//	POST /v1/pauses   leave a service or a machine alone for a while: no alerts, and
//	                  nothing is started by itself
//	POST /v1/dismiss  forget something that is missing or stopped, by the key of its
//	                  problem
func (s Services) registerCalm(local func(string, http.HandlerFunc)) {
	if s.Calm != nil {
		local("POST /v1/pauses", func(w http.ResponseWriter, r *http.Request) {
			var in Pausing
			if !readJSON(w, r, &in) {
				return
			}
			switch err := s.Calm.Set(in.Key, time.Duration(in.Minutes)*time.Minute); {
			case errors.Is(err, calm.ErrUnknown):
				fail(w, http.StatusNotFound, err.Error())
			case err != nil:
				fail(w, http.StatusBadRequest, err.Error())
			default:
				writeJSON(w, http.StatusOK, map[string]any{"paused": s.Calm.Pauses()})
			}
		})
	}
	if s.Roll != nil {
		local("POST /v1/dismiss", func(w http.ResponseWriter, r *http.Request) {
			var in struct{ Key string }
			if !readJSON(w, r, &in) {
				return
			}
			found, err := s.Access.Dismiss(in.Key)
			if !found && err == nil && s.Roll != nil {
				found, err = s.Roll.Dismiss(in.Key)
			}
			switch {
			case err != nil:
				fail(w, http.StatusInternalServerError, "that could not be saved; see the agent's log")
			case !found:
				fail(w, http.StatusNotFound, "there is nothing to dismiss about that")
			default:
				writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
			}
		})
	}
}
