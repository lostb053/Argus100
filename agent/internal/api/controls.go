package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/lostb053/Argus100/agent/internal/collect"
	"github.com/lostb053/Argus100/agent/internal/fix"
	"github.com/lostb053/Argus100/agent/internal/services"
)

// controlled is what can be done with a service, with what it does itself.
type controlled struct {
	fix.Control
	// Actions are done through POST /v1/services/{id}/do.
	Actions []services.Action `json:"actions"`
	// NeedsKey means that they take a key that isn't there.
	NeedsKey bool `json:"needsKey"`
}

// registerControls adds the routes for a single service:
//
//	GET  /v1/controls/{id}             how it runs, what can be done, and its logs
//	POST /v1/log                       one of the logs for a phone, encrypted
//
// and, only for requests from the agent's own computer:
//
//	PUT  /v1/controls/{id}             set how it runs, and where its logs are
//	PUT  /v1/controls/{id}/fixes/{fix} write one of its own fixes; DELETE removes it
//	GET  /v1/controls/{id}/options     what to choose from for that
//	GET  /v1/controls/{id}/logs/{log}  one of the logs
//	POST /v1/services/{id}/do          have it do something itself, such as a search
//	GET  /v1/compose                   the Compose files that are known
//	POST /v1/compose                   what one of them says about the services
//	PUT  /v1/compose                   take that over
func (s Services) registerControls(handle, local func(string, http.HandlerFunc), asked *challenges) {
	handle("GET /v1/controls/{id}", s.control)
	local("PUT /v1/controls/{id}", func(w http.ResponseWriter, r *http.Request) {
		var c fix.Choice
		if !readJSON(w, r, &c) {
			return
		}
		waiting(w, r, func(ctx context.Context) error { return s.Fixes.Choose(ctx, r.PathValue("id"), c) }, func() { s.control(w, r) })
	})
	local("PUT /v1/controls/{id}/fixes/{fix}", func(w http.ResponseWriter, r *http.Request) {
		var o fix.Own
		if readJSON(w, r, &o) {
			o.ID = r.PathValue("fix")
			waiting(w, r, func(context.Context) error { return s.Fixes.PutOwn(r.PathValue("id"), o) }, func() { s.control(w, r) })
		}
	})
	local("DELETE /v1/controls/{id}/fixes/{fix}", func(w http.ResponseWriter, r *http.Request) {
		waiting(w, r, func(context.Context) error { return s.Fixes.DeleteOwn(r.PathValue("id"), r.PathValue("fix")) }, func() { s.control(w, r) })
	})
	local("GET /v1/controls/{id}/options", func(w http.ResponseWriter, r *http.Request) {
		answer(w, r, func(ctx context.Context) (*collect.Options, error) { return s.Fixes.Options(ctx, r.PathValue("id")) })
	})
	local("GET /v1/controls/{id}/logs/{log}", func(w http.ResponseWriter, r *http.Request) {
		answer(w, r, func(ctx context.Context) (map[string]string, error) {
			text, err := s.Fixes.Log(ctx, r.PathValue("id"), r.PathValue("log"))
			return map[string]string{"text": text}, err
		})
	})
	local("POST /v1/services/{id}/do", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Action string }
		if readJSON(w, r, &in) {
			answer(w, r, func(ctx context.Context) (map[string]string, error) {
				text, err := s.Monitor.Do(ctx, r.PathValue("id"), in.Action)
				return map[string]string{"text": text}, err
			})
		}
	})
	local("GET /v1/compose", func(w http.ResponseWriter, r *http.Request) {
		answer(w, r, func(ctx context.Context) (fix.Composes, error) { return s.Fixes.Composes(ctx), nil })
	})
	local("POST /v1/compose", func(w http.ResponseWriter, r *http.Request) {
		var in fix.ComposeFile
		if readJSON(w, r, &in) {
			answer(w, r, func(ctx context.Context) (*fix.Composed, error) { return s.Fixes.ReadCompose(ctx, in) })
		}
	})
	local("PUT /v1/compose", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			fix.ComposeFile
			Matches []fix.ComposeMatch
		}
		if !readJSON(w, r, &in) {
			return
		}
		waiting(w, r, func(ctx context.Context) error { return s.Fixes.UseCompose(ctx, in.ComposeFile, in.Matches) },
			func() { writeJSON(w, http.StatusOK, map[string]bool{"ok": true}) })
	})
	handle("POST /v1/log", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Service, Log, Challenge string
			Proof                   []byte
		}
		if !readJSON(w, r, &in) {
			return
		}
		secret := s.Access.Secret(who(r).Login)
		if !proven(in.Proof, secret, in.Challenge, asking("service:"+in.Service, "log:"+in.Log)) || !asked.use(in.Challenge) {
			fail(w, http.StatusForbidden, "only a phone that was paired with the agent's code may read that; pair it again")
			return
		}
		answer(w, r, func(ctx context.Context) (*services.SealedKeys, error) {
			text, err := s.Fixes.Log(ctx, in.Service, in.Log)
			if err != nil {
				return nil, err
			}
			return services.SealLog(secret, text)
		})
	})
}

func (s Services) control(w http.ResponseWriter, r *http.Request) {
	answer(w, r, func(ctx context.Context) (*controlled, error) {
		id := r.PathValue("id")
		c, err := s.Fixes.Control(ctx, id)
		if err != nil {
			return nil, err
		}
		out := &controlled{Control: c, Actions: []services.Action{}}
		if !who(r).manages() {
			out.Control = c.ForPhones()
			return out, nil // a phone asks the service itself
		}
		for _, v := range s.Monitor.Now().Services {
			if v.ID == id {
				out.Actions, out.NeedsKey = services.Actions(v.Type), services.NeedsKey(v.Type) && !v.HasKey
			}
		}
		return out, nil
	})
}

// asking is what a proof is about: a key, and what to do with it.
func asking(key, what string) string {
	if what == "" {
		return key
	}
	return key + "\x00" + what
}

// do does what POST /v1/fix asks for.
func (s Services) do(ctx context.Context, key, what, from string) (string, error) {
	id, service := strings.CutPrefix(key, "service:")
	text := ""
	switch {
	case what == fix.AutoOn:
		text = "It is started again when it stops"
	case what == fix.AutoOff:
		text = "It is left alone when it stops"
	case strings.HasPrefix(what, fix.AutoFix):
		text = "Its fix is run once when it is down"
	default:
		text, err := s.Fixes.Do(ctx, key, what, from)
		if err == nil && service {
			s.Monitor.Refresh()
		}
		return text, err
	}
	if !service {
		return "", fix.ErrUnknown
	}
	err := s.Fixes.Set(id, what)
	if errors.Is(err, services.ErrNotFound) {
		err = fix.ErrUnknown
	}
	return text, err
}

// waiting does something that may take a while, such as asking another machine.
func waiting(w http.ResponseWriter, r *http.Request, do func(context.Context) error, then func()) {
	slow(w)
	ctx, cancel := context.WithTimeout(r.Context(), slowTimeout-10*time.Second)
	defer cancel()
	switch err := do(ctx); {
	case errors.Is(err, services.ErrNotFound):
		fail(w, http.StatusNotFound, "not found")
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		fail(w, http.StatusGatewayTimeout, "that took too long")
	case err != nil:
		slog.Debug("controls", "path", r.URL.Path, "err", err)
		fail(w, http.StatusBadRequest, err.Error())
	default:
		then()
	}
}

// answer is waiting for something to send.
func answer[T any](w http.ResponseWriter, r *http.Request, get func(context.Context) (T, error)) {
	var v T
	waiting(w, r, func(ctx context.Context) (err error) { v, err = get(ctx); return err }, func() { writeJSON(w, http.StatusOK, v) })
}
