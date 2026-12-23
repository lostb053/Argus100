package api

import (
	"context"
	"errors"
	"net/http"
	"os"
	"time"

	"github.com/lostb053/Argus100/agent/internal/guard"
)

// registerChecks adds, only for requests from the agent's own computer:
//
//	GET    /v1/checks            the checks of logins and backups, and the machines
//	                             whose folders can be looked into
//	PUT    /v1/checks/{id}       add or change one, unless it can't work
//	DELETE /v1/checks/{id}       remove one
//	POST   /v1/checks/{id}/look  look now
//
// Each answers with the list as it is then.
func (s Services) registerChecks(local func(string, http.HandlerFunc)) {
	if s.Guard == nil {
		return
	}
	do := func(change func(ctx context.Context, w http.ResponseWriter, r *http.Request) error) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			slow(w)
			ctx, cancel := context.WithTimeout(r.Context(), slowTimeout-10*time.Second)
			defer cancel()
			switch err := change(ctx, w, r); {
			case errors.Is(err, errAnswered):
			case errors.Is(err, guard.ErrNotFound):
				fail(w, http.StatusNotFound, err.Error())
			case errors.Is(err, os.ErrPermission):
				failChange(w, err)
			case err != nil:
				fail(w, http.StatusBadRequest, err.Error())
			default:
				writeJSON(w, http.StatusOK, map[string]any{"checks": s.Guard.List(), "machines": s.Guard.Machines()})
			}
		}
	}
	local("GET /v1/checks", do(func(context.Context, http.ResponseWriter, *http.Request) error { return nil }))
	local("PUT /v1/checks/{id}", do(func(ctx context.Context, w http.ResponseWriter, r *http.Request) error {
		var c guard.Check
		if !readJSON(w, r, &c) {
			return errAnswered
		}
		c.ID = r.PathValue("id")
		return s.Guard.Put(ctx, c)
	}))
	local("DELETE /v1/checks/{id}", do(func(_ context.Context, _ http.ResponseWriter, r *http.Request) error {
		return s.Guard.Delete(r.PathValue("id"))
	}))
	local("POST /v1/checks/{id}/look", do(func(ctx context.Context, _ http.ResponseWriter, r *http.Request) error {
		return s.Guard.Look(ctx, r.PathValue("id"))
	}))
}

// errAnswered means that the answer is on its way already.
var errAnswered = errors.New("answered")
