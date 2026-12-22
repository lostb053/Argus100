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
	// Install returns the new version, which runs after Restart.
	Install func(context.Context) (string, error)
	Restart func()
}

// register adds, only for requests from the agent's own computer:
//
//	GET  /v1/update  the latest release, asked from GitHub
//	POST /v1/update  install it and restart
func (u Updates) register(mux *http.ServeMux, token string) {
	if u.Check == nil {
		return
	}
	var installing sync.Mutex
	mux.Handle("GET /v1/update", requireToken(token, onlyLocal(func(w http.ResponseWriter, r *http.Request) {
		slow(w)
		rel, err := u.Check(r.Context())
		if err != nil {
			fail(w, http.StatusBadGateway, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, rel)
	})))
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
