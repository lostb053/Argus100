package api

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/lostb053/Argus100/agent/internal/alert"
)

// AlertChange is a channel as somebody set it up.
type AlertChange struct {
	alert.Channel
	// NoToken removes the saved token. Otherwise an empty one keeps it.
	NoToken bool `json:"noToken,omitempty"`
}

// registerAlerts adds, only for requests from the agent's own computer:
//
//	GET    /v1/alerts              the ways to send alerts, without their tokens
//	PUT    /v1/alerts/{kind}       set one up, and switch it on or off
//	POST   /v1/alerts/{kind}/test  send a test through it as given, without saving it
func (s Services) registerAlerts(local func(string, http.HandlerFunc)) {
	if s.Alerts == nil {
		return
	}
	answer := func(w http.ResponseWriter, err error, v any) {
		switch {
		case errors.Is(err, alert.ErrUnknown):
			fail(w, http.StatusNotFound, err.Error())
		case err != nil:
			fail(w, http.StatusBadRequest, err.Error())
		default:
			writeJSON(w, http.StatusOK, v)
		}
	}
	change := func(do func(ctx context.Context, w http.ResponseWriter, kind string, c AlertChange)) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			var c AlertChange
			if !readJSON(w, r, &c) {
				return
			}
			slow(w)
			ctx, cancel := context.WithTimeout(r.Context(), slowTimeout-10*time.Second)
			defer cancel()
			do(ctx, w, r.PathValue("kind"), c)
		}
	}
	list := func() any { return map[string]any{"channels": s.Alerts.List()} }
	local("GET /v1/alerts", func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, http.StatusOK, list()) })
	local("PUT /v1/alerts/{kind}", change(func(ctx context.Context, w http.ResponseWriter, kind string, c AlertChange) {
		err := s.Alerts.Put(ctx, kind, c.Channel, c.NoToken)
		answer(w, err, list())
	}))
	local("POST /v1/alerts/{kind}/test", change(func(ctx context.Context, w http.ResponseWriter, kind string, c AlertChange) {
		chat, err := s.Alerts.Test(ctx, kind, c.Channel, c.NoToken)
		answer(w, err, map[string]string{"chat": chat})
	}))
}
