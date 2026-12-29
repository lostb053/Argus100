package api

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/lostb053/Argus100/agent/internal/alert"
	"github.com/lostb053/Argus100/agent/internal/calm"
	"log/slog"
	"net"
	"net/http"
	"os"
	"slices"
	"time"

	"github.com/lostb053/Argus100/agent/internal/eyes"
	"github.com/lostb053/Argus100/agent/internal/fix"
	"github.com/lostb053/Argus100/agent/internal/guard"
	"github.com/lostb053/Argus100/agent/internal/health"
	"github.com/lostb053/Argus100/agent/internal/pairing"
	"github.com/lostb053/Argus100/agent/internal/roll"
	"github.com/lostb053/Argus100/agent/internal/services"
)

// Services is the service list and its monitor. Both are nil when the list
// could not be opened.
type Services struct {
	Store   *services.Store
	Monitor *services.Monitor
	// Guard may be nil, for no checks of logins and backups.
	Guard *guard.Watch
	// Fixes may be nil, for none.
	Fixes *fix.Fixer
	// Alerts may be nil, for none.
	Alerts *alert.Sender
	// Calm knows what is paused, and Roll what was there. Both may be nil.
	Calm *calm.Keeper
	Roll *roll.Book
	// Broken says what doesn't work about the agent itself, in words that follow
	// "Argus". Its own data matters most: without it, most of this is nil.
	Broken []string
	// News says which version is out that this one isn't, or nothing. It may be nil.
	News func() string
	// Listen is where the agent listens, for the pairing code.
	Listen []string
	// Logins are the SSH logins offered to the app as terminals.
	Logins []services.Login
	// Drives may be empty, for no such setting.
	Drives DriveReader
	Docker Docker
	// Updates may be empty, for no updating.
	Updates Updates
	// Setup may be empty, for a config that is only edited by hand.
	Setup Setup
	// Backups may be empty, for none.
	Backups Backups
}

// Problems lists what is wrong with the services and the checks.
func (s Services) Problems() []health.Problem {
	var out []health.Problem
	for _, b := range s.Broken {
		out = append(out, health.Problem{Key: fmt.Sprintf("agent:%d", len(out)), Level: health.Crit, Text: "Argus " + b})
	}
	if s.Fixes != nil {
		if err := s.Fixes.Broken(); err != nil {
			out = append(out, health.Problem{Key: "agent:fixes", Level: health.Warn, Text: "Argus lost part of its settings: " + err.Error()})
		}
	}
	if s.Monitor != nil {
		out = append(out, s.Monitor.Problems()...)
	}
	if s.Guard != nil {
		out = append(out, s.Guard.Problems()...)
	}
	return out
}

// Look adds the services and the checks to a scene.
func (s Services) Look(to *eyes.Scene) {
	to.Services, to.Checks = s.now(), s.checks()
	if s.Monitor != nil {
		to.About = s.Monitor.About()
	}
}

func (s Services) now() *services.List {
	if s.Monitor == nil {
		return nil
	}
	return s.Monitor.Now()
}

func (s Services) checks() []eyes.Eye {
	if s.Guard == nil {
		return nil
	}
	return s.Guard.Eyes()
}

const (
	maxBody = 8 << 20
	// slowTimeout is for requests that wait on many services. It replaces the
	// server's own write timeout.
	slowTimeout = 90 * time.Second
)

// register adds the routes for services:
//
//	GET    /v1/services           the list with state and uptime, without API keys,
//	                              and the SSH logins without their keys
//	GET    /v1/keys               shared API and SSH keys, encrypted; 403 when sharing is off
//
// and, only for requests from the agent's own computer:
//
//	GET    /v1/manage             service types and settings
//	PUT    /v1/services/{id}      add or change; DELETE removes
//	PUT    /v1/hosts/{id}         add or change; DELETE removes
//	PUT    /v1/order              the order of hosts and services, by ID
//	POST   /v1/services/discover  look for services at their usual ports
//	POST   /v1/services/import    read an Argus app backup
//	POST   /v1/keys/fetch         read API keys from the services
//	PUT    /v1/keys/sharing       switch sharing on or off
//	GET    /v1/pairing            addresses to choose from
//	POST   /v1/pairing            the pairing code
//	DELETE /v1/pairing            a new secret: apps paired before lose the keys
func (s Services) register(mux *http.ServeMux, token string) {
	handle := func(pattern string, h http.HandlerFunc) {
		if s.Store == nil {
			h = func(w http.ResponseWriter, _ *http.Request) {
				fail(w, http.StatusServiceUnavailable, "the service list could not be opened; see the agent's log")
			}
		}
		mux.Handle(pattern, requireToken(token, h))
	}
	local := func(pattern string, h http.HandlerFunc) { handle(pattern, onlyLocal(h)) }

	handle("GET /v1/services", s.list)
	handle("GET /v1/keys", s.keys)

	s.Drives.register(mux, token)
	s.Docker.register(local)
	s.registerChecks(local)
	s.registerAlerts(local)
	s.registerCalm(local)
	s.registerFixes(handle, local)
	s.Updates.register(mux, token)
	s.Backups.register(local)
	s.Setup.register(mux, token)
	local("GET /v1/manage", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"types": services.Types})
	})
	local("PUT /v1/services/{id}", s.putService)
	local("DELETE /v1/services/{id}", func(w http.ResponseWriter, r *http.Request) { s.done(w, s.Store.DeleteService(r.PathValue("id"))) })
	local("PUT /v1/hosts/{id}", s.putHost)
	local("DELETE /v1/hosts/{id}", func(w http.ResponseWriter, r *http.Request) { s.done(w, s.Store.DeleteHost(r.PathValue("id"))) })
	local("PUT /v1/order", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Hosts, Services []string }
		if readJSON(w, r, &in) {
			s.done(w, s.Store.Arrange(in.Hosts, in.Services))
		}
	})
	local("POST /v1/services/discover", func(w http.ResponseWriter, r *http.Request) {
		slow(w)
		found := s.Monitor.Discover(r.Context())
		if found == nil {
			found = []services.Service{}
		}
		writeJSON(w, http.StatusOK, map[string]any{"services": found})
	})
	local("POST /v1/services/import", s.importBackup)
	local("POST /v1/keys/fetch", s.fetchKeys)
	local("PUT /v1/keys/sharing", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ On bool }
		if readJSON(w, r, &in) {
			s.done(w, s.Store.SetSharing(in.On))
		}
	})
	local("GET /v1/pairing", func(w http.ResponseWriter, _ *http.Request) {
		addrs, _ := pairing.Addresses(s.Listen)
		if addrs == nil {
			addrs = []pairing.Address{}
		}
		writeJSON(w, http.StatusOK, map[string]any{"addresses": addrs})
	})
	local("POST /v1/pairing", func(w http.ResponseWriter, r *http.Request) { s.pair(w, r, token) })
	local("DELETE /v1/pairing", func(w http.ResponseWriter, _ *http.Request) { s.done(w, s.Store.ResetSecret()) })
}

// onlyLocal refuses requests from other machines. The connection is not
// encrypted, so a token overheard on the network must not be enough to change
// anything, or to get the pairing secret that opens the shared API keys.
func onlyLocal(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !fromThisMachine(r) {
			fail(w, http.StatusForbidden, "only possible on the agent's own computer")
			return
		}
		next(w, r)
	}
}

// forwarding are the headers that proxies and tunnels add to what they pass on.
var forwarding = []string{
	"Forwarded", "Via", "X-Forwarded-For", "X-Forwarded-Host", "X-Forwarded-Proto", "X-Forwarded-Server", "X-Original-Forwarded-For",
	"X-Real-Ip", "X-Client-Ip", "X-Cluster-Client-Ip", "True-Client-Ip", "Cf-Connecting-Ip", "Cf-Ray", "Fly-Client-Ip", "Tailscale-User-Login",
}

func fromThisMachine(r *http.Request) bool {
	// Behind a proxy on this computer, every visitor would look local.
	if slices.ContainsFunc(forwarding, func(name string) bool { return len(r.Header.Values(name)) > 0 }) {
		return false
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	ip := net.ParseIP(host)
	if err != nil || ip == nil {
		return false
	}
	if ip.IsLoopback() {
		return true
	}
	// Opened by its LAN address on the same computer: both ends are that address.
	here, ok := r.Context().Value(http.LocalAddrContextKey).(*net.TCPAddr)
	return ok && here.IP.Equal(ip)
}

func slow(w http.ResponseWriter) {
	// Not supported by test recorders, and only a longer deadline anyway.
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(slowTimeout))
}

func fail(w http.ResponseWriter, code int, message string) {
	writeJSON(w, code, map[string]string{"error": message})
}

func readJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody)).Decode(v); err != nil {
		fail(w, http.StatusBadRequest, "the request is not valid JSON")
		return false
	}
	return true
}

// done answers a change, and has the services checked again if it worked.
func (s Services) done(w http.ResponseWriter, err error) {
	if err != nil {
		failChange(w, err)
		return
	}
	s.Monitor.Refresh()
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func failChange(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, services.ErrNotFound):
		fail(w, http.StatusNotFound, "not found")
	case errors.Is(err, os.ErrPermission):
		slog.Error("saving services", "err", err)
		fail(w, http.StatusInternalServerError, "the service list could not be saved; see the agent's log")
	default:
		fail(w, http.StatusBadRequest, err.Error())
	}
}

func (s Services) list(w http.ResponseWriter, r *http.Request) {
	l, err := s.Monitor.List(r.Context())
	if err != nil {
		slog.Error("uptime report", "err", err)
		fail(w, http.StatusInternalServerError, "the uptime history could not be read")
		return
	}
	hosts, terminals := services.Terminals(l.Hosts, s.Logins)
	writeJSON(w, http.StatusOK, struct {
		*services.List
		// TerminalHosts are the hosts of SSH that are not among Hosts, so the
		// page doesn't offer to edit them.
		TerminalHosts []services.Host     `json:"terminalHosts"`
		SSH           []services.Terminal `json:"ssh"`
		// CanManage tells the page whether to offer changes.
		CanManage bool `json:"canManage"`
	}{l, hosts[len(l.Hosts):], terminals, fromThisMachine(r)})
}

func (s Services) keys(w http.ResponseWriter, _ *http.Request) {
	k, err := s.Store.SharedKeys(s.Logins)
	switch {
	case errors.Is(err, services.ErrNotShared):
		fail(w, http.StatusForbidden, "key sharing is off in the agent")
	case err != nil:
		slog.Error("sharing keys", "err", err)
		fail(w, http.StatusInternalServerError, "the keys could not be encrypted")
	default:
		writeJSON(w, http.StatusOK, k)
	}
}

func (s Services) putService(w http.ResponseWriter, r *http.Request) {
	// A missing apiKey keeps the saved one: the page never gets to see it.
	var in struct {
		services.Service
		APIKey *string `json:"apiKey"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	in.ID = r.PathValue("id")
	if in.APIKey != nil {
		in.Service.APIKey = *in.APIKey
	}
	s.done(w, s.Store.PutService(in.Service, in.APIKey == nil))
}

func (s Services) putHost(w http.ResponseWriter, r *http.Request) {
	var h services.Host
	if !readJSON(w, r, &h) {
		return
	}
	h.ID = r.PathValue("id")
	s.done(w, s.Store.PutHost(h))
}

func (s Services) importBackup(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Backup   json.RawMessage
		Password string
	}
	if !readJSON(w, r, &in) {
		return
	}
	hosts, list, err := services.ParseBackup(in.Backup, in.Password)
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := s.Store.Import(hosts, list); err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	s.Monitor.Refresh()
	writeJSON(w, http.StatusOK, map[string]int{"hosts": len(hosts), "services": len(list)})
}

func (s Services) fetchKeys(w http.ResponseWriter, r *http.Request) {
	var in struct {
		User, Password string
		OnlyMissing    bool
	}
	if !readJSON(w, r, &in) {
		return
	}
	slow(w)
	ctx, cancel := context.WithTimeout(r.Context(), slowTimeout-10*time.Second)
	defer cancel()
	res, err := s.Monitor.FetchKeys(ctx, in.User, in.Password, in.OnlyMissing)
	if err != nil {
		slog.Error("saving fetched keys", "err", err)
		fail(w, http.StatusInternalServerError, "the keys could not be saved; see the agent's log")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"results": res})
}

func (s Services) pair(w http.ResponseWriter, r *http.Request, token string) {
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
	name, _ := os.Hostname()
	offer := pairing.Offer{Name: name, Port: port, Addresses: chosen, Token: token, Secret: s.Store.PairingSecret()}
	png, err := offer.PNG()
	if err != nil {
		slog.Error("pairing code", "err", err)
		fail(w, http.StatusInternalServerError, "the code could not be drawn")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{
		"image": "data:image/png;base64," + base64.StdEncoding.EncodeToString(png),
		"link":  offer.Link(),
	})
}
