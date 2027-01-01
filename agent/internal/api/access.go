package api

import (
	"context"
	"encoding/base64"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/lostb053/Argus100/agent/internal/access"
	"github.com/lostb053/Argus100/agent/internal/pairing"
	"github.com/lostb053/Argus100/agent/internal/pin"
	"github.com/lostb053/Argus100/agent/internal/sshaccess"
)

// gate lets requests in by who sends them.
type gate struct{ keeper *access.Keeper }

type visitorKey struct{}

// visitor is who sent a request that passed the gate.
type visitor struct {
	access.Login
	access.Visit
}

// manages reports whether it may change things.
func (v visitor) manages() bool { return v.Manage && v.Safe }

func who(r *http.Request) visitor {
	v, _ := r.Context().Value(visitorKey{}).(visitor)
	return v
}

// read lets in everyone with a login.
func (g gate) read(next http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		visit := g.keeper.Visit(r)
		login, err := g.keeper.Who(r, visit)
		if err != nil {
			refuse(w, err)
			return
		}
		next(w, r.WithContext(context.WithValue(r.Context(), visitorKey{}, visitor{login, visit})))
	})
}

func refuse(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, access.ErrToken):
		w.Header().Set("WWW-Authenticate", `Bearer realm="argus-agent"`)
		fail(w, http.StatusUnauthorized, err.Error())
	case errors.Is(err, access.ErrMany):
		w.Header().Set("Retry-After", "600")
		fail(w, http.StatusTooManyRequests, err.Error())
	case errors.Is(err, access.ErrPlain):
		writeJSON(w, http.StatusForbidden, map[string]any{"error": err.Error(), "https": true})
	case errors.Is(err, access.ErrCode):
		fail(w, http.StatusForbidden, err.Error())
	default:
		slog.Error("access", "err", err)
		fail(w, http.StatusInternalServerError, err.Error())
	}
}

// manage lets in the agent's own computer and the browsers that were confirmed
// there, if nobody on the way can read along or change anything.
func (g gate) manage(next http.HandlerFunc) http.Handler {
	return g.read(func(w http.ResponseWriter, r *http.Request) {
		if !who(r).manages() {
			fail(w, http.StatusForbidden, "only possible on the agent's own computer, or in a browser that was confirmed there")
			return
		}
		next(w, r)
	})
}

// here lets in only the agent's own computer, for what its screen has to ask.
func (g gate) here(next http.HandlerFunc) http.Handler {
	return g.read(func(w http.ResponseWriter, r *http.Request) {
		if v := who(r); !v.Here || !v.manages() {
			fail(w, http.StatusForbidden, "only possible on the agent's own computer, because it has to ask there")
			return
		}
		next(w, r)
	})
}

// Access is the body of GET /v1/access.
type Access struct {
	Logins []access.Public    `json:"logins"`
	Shared access.SharedState `json:"shared"`
	// Plain are the addresses that may connect without encryption.
	Plain       []string                `json:"plain"`
	Fingerprint string                  `json:"fingerprint"`
	Certificate access.CertificateState `json:"certificate"`
	// Doors are machines that don't let a phone in with its SSH key, and why.
	Doors []sshaccess.Trouble `json:"doors"`
	// Me is the login that asked.
	Me string `json:"me,omitempty"`
}

// registerAccess adds, for everyone:
//
//	POST   /v1/enter    a login for whoever has a code, or the token for a browser
//	PUT    /v1/me/key   the public SSH key of a phone, which the machines will let in
//	GET    /v1/me       which login this is; DELETE takes it away
//
// and to manage:
//
//	GET    /v1/access              all logins
//	PUT    /v1/access/{id}         another name; DELETE removes it
//	PUT    /v1/access/shared       whether what was paired up to version 1.6 still gets in
//	PUT    /v1/access/plain        which addresses may connect without encryption
//	PUT    /v1/access/certificate  the files of one's own certificate, for browsers
//	POST   /v1/access/code         a code to sign in another browser with
//	POST   /v1/access/agent        a login for another agent or a script
func (s Services) registerAccess(mux *http.ServeMux, g gate) {
	k := s.Access
	mux.HandleFunc("POST /v1/enter", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Kind            access.Kind
			Name, Code, Key string
		}
		if !readJSON(w, r, &in) {
			return
		}
		if in.Key = strings.TrimSpace(in.Key); in.Key != "" {
			key, err := sshaccess.Clean(in.Key)
			if err != nil {
				fail(w, http.StatusBadRequest, err.Error())
				return
			}
			in.Key = key
		}
		visit := k.Visit(r)
		if in.Kind == access.Browser && !visit.Safe {
			refuse(w, access.ErrPlain)
			return
		}
		e, _, err := k.Enter(visit, in.Kind, in.Name, strings.TrimSpace(in.Code), in.Key)
		if err != nil {
			refuse(w, err)
			return
		}
		s.SSHAccess.Changed()
		name, _ := os.Hostname()
		writeJSON(w, http.StatusOK, struct {
			access.Entry
			Agent string `json:"agent"`
		}{e, name})
	})
	mux.Handle("GET /v1/me", g.read(func(w http.ResponseWriter, r *http.Request) {
		v := who(r)
		writeJSON(w, http.StatusOK, map[string]any{"id": v.ID, "name": v.Name, "kind": v.Kind, "manage": v.manages(), "here": v.Here})
	}))
	mux.Handle("DELETE /v1/me", g.read(func(w http.ResponseWriter, r *http.Request) {
		if v := who(r); v.ID != string(access.Shared) && v.ID != "" {
			if err := k.Remove(v.ID); err != nil {
				refuse(w, err)
				return
			}
		}
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	}))

	mux.Handle("PUT /v1/me/key", g.read(func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Key string }
		if !readJSON(w, r, &in) {
			return
		}
		key, err := sshaccess.Clean(in.Key)
		if err != nil {
			fail(w, http.StatusBadRequest, err.Error())
			return
		}
		if v := who(r); v.Kind != access.Phone {
			fail(w, http.StatusForbidden, "only a paired phone has a key of its own")
			return
		} else if err := k.SetKey(v.ID, key); err != nil {
			refuse(w, err)
			return
		}
		s.SSHAccess.Changed()
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	}))

	list := func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, Access{Logins: k.List(), Shared: k.Shared(), Plain: k.Plain(), Fingerprint: k.Fingerprint(), Certificate: k.Certificate(), Doors: s.SSHAccess.Trouble(), Me: who(r).ID})
	}
	done := func(w http.ResponseWriter, r *http.Request, err error) {
		switch {
		case errors.Is(err, access.ErrUnknown):
			fail(w, http.StatusNotFound, err.Error())
		case err != nil:
			fail(w, http.StatusBadRequest, err.Error())
		default:
			list(w, r)
		}
	}
	manage := func(pattern string, h http.HandlerFunc) { mux.Handle(pattern, g.manage(h)) }
	manage("GET /v1/access", list)
	manage("PUT /v1/access/{id}", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Name string }
		if readJSON(w, r, &in) {
			done(w, r, k.Rename(r.PathValue("id"), in.Name))
		}
	})
	manage("DELETE /v1/access/{id}", func(w http.ResponseWriter, r *http.Request) { done(w, r, k.Remove(r.PathValue("id"))) })
	manage("PUT /v1/access/shared", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ On bool }
		if readJSON(w, r, &in) {
			done(w, r, k.SetShared(in.On))
		}
	})
	manage("PUT /v1/access/plain", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Addresses []string }
		if readJSON(w, r, &in) {
			done(w, r, k.SetPlain(in.Addresses))
		}
	})
	manage("PUT /v1/access/certificate", func(w http.ResponseWriter, r *http.Request) {
		var in access.Files
		if readJSON(w, r, &in) {
			done(w, r, k.SetCertificate(in))
		}
	})
	manage("POST /v1/access/code", func(w http.ResponseWriter, _ *http.Request) {
		code, until, err := k.Code(access.Browser, true)
		if err != nil {
			refuse(w, err)
			return
		}
		addrs, port := pairing.Addresses(s.Listen)
		writeJSON(w, http.StatusOK, map[string]any{"code": code, "until": until, "pages": pages(addrs, port)})
	})
	manage("POST /v1/access/agent", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Name string }
		if !readJSON(w, r, &in) {
			return
		}
		e, err := k.ForAgent(in.Name)
		if err != nil {
			refuse(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"id": e.ID, "token": pin.Join(e.Token, k.Fingerprint())})
	})

	manage("GET /v1/pairing", func(w http.ResponseWriter, _ *http.Request) {
		addrs, _ := pairing.Addresses(s.Listen)
		if addrs == nil {
			addrs = []pairing.Address{}
		}
		writeJSON(w, http.StatusOK, map[string]any{"addresses": addrs})
	})
	manage("POST /v1/pairing", s.pair)
}

func (s Services) pair(w http.ResponseWriter, r *http.Request) {
	var in struct{ Addresses []string }
	if !readJSON(w, r, &in) {
		return
	}
	known, port := pairing.Addresses(s.Listen)
	chosen := slices.DeleteFunc(known, func(a pairing.Address) bool { return !slices.Contains(in.Addresses, a.Address) })
	if len(chosen) == 0 {
		fail(w, http.StatusBadRequest, "choose at least one address")
		return
	}
	code, until, err := s.Access.Code(access.Phone, false)
	if err != nil {
		refuse(w, err)
		return
	}
	name, _ := os.Hostname()
	offer := pairing.Offer{Name: name, Port: port, Addresses: chosen, Code: code, Fingerprint: s.Access.Fingerprint()}
	png, err := offer.PNG()
	if err != nil {
		slog.Error("pairing code", "err", err)
		fail(w, http.StatusInternalServerError, "the code could not be drawn")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"image": "data:image/png;base64," + base64.StdEncoding.EncodeToString(png),
		"link":  offer.Link(),
		"until": until.Format(time.RFC3339),
	})
}

// pages are the addresses of the page for other computers.
func pages(addrs []pairing.Address, port int) []string {
	out := make([]string, len(addrs))
	for i, a := range addrs {
		out[i] = "https://" + net.JoinHostPort(a.Address, strconv.Itoa(port))
	}
	return out
}
