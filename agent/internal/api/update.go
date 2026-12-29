package api

import (
	"context"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/lostb053/Argus100/agent/internal/update"
)

// updateTimeout leaves time for the download on a slow line.
const updateTimeout = 5 * time.Minute

// Updates looks for a newer release and installs it.
type Updates struct {
	Check func(context.Context) (update.Release, error)
	// Changelog returns the notes of the latest releases.
	Changelog func(context.Context) (update.Changelog, error)
	// Install returns the new version, which runs after Restart.
	Install func(context.Context) (string, error)
	Restart func()
	// Daily is whether the agent looks for a new version by itself. Both may be nil.
	Daily    func() bool
	SetDaily func(on bool) error
}

// register adds, only for requests from the agent's own computer:
//
//	GET  /v1/update     the latest release, asked from GitHub
//	POST /v1/update     install it and restart
//	GET  /v1/update/daily  whether it looks for one by itself; PUT changes that
//	GET  /v1/changelog  the notes of the latest releases, asked from GitHub
func (u Updates) register(mux *http.ServeMux, token string) {
	if u.Check == nil {
		return
	}
	var installing sync.Mutex
	mux.Handle("GET /v1/update", requireToken(token, onlyLocal(fromGitHub(u.Check))))
	if u.Daily != nil {
		mux.Handle("GET /v1/update/daily", requireToken(token, onlyLocal(func(w http.ResponseWriter, _ *http.Request) {
			writeJSON(w, http.StatusOK, map[string]bool{"on": u.Daily()})
		})))
		mux.Handle("PUT /v1/update/daily", requireToken(token, onlyLocal(func(w http.ResponseWriter, r *http.Request) {
			var in struct{ On bool }
			if !readJSON(w, r, &in) {
				return
			}
			if err := u.SetDaily(in.On); err != nil {
				fail(w, http.StatusInternalServerError, "that could not be saved; see the agent's log")
				return
			}
			writeJSON(w, http.StatusOK, map[string]bool{"on": in.On})
		})))
	}
	mux.Handle("GET /v1/changelog", requireToken(token, onlyLocal(fromGitHub(u.Changelog))))
	mux.Handle("POST /v1/update", requireToken(token, onlyLocal(func(w http.ResponseWriter, r *http.Request) {
		if !installing.TryLock() {
			fail(w, http.StatusConflict, "an update is already being installed")
			return
		}
		defer installing.Unlock()
		_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(updateTimeout + 10*time.Second))
		// Closing the page does not stop it half-way.
		ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), updateTimeout)
		defer cancel()
		version, err := u.Install(ctx)
		if err != nil {
			slog.Error("update", "err", err)
			fail(w, http.StatusBadGateway, err.Error())
			return
		}
		slog.Info("updated, restarting", "version", version)
		writeJSON(w, http.StatusOK, map[string]string{"version": version})
		u.Restart() // the server finishes this answer before it stops
	})))
}

// fromGitHub answers with what ask finds out there.
func fromGitHub[T any](ask func(context.Context) (T, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		slow(w)
		found, err := ask(r.Context())
		if err != nil {
			fail(w, http.StatusBadGateway, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, found)
	}
}
