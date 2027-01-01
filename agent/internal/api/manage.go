package api

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/lostb053/Argus100/agent/internal/access"
	"github.com/lostb053/Argus100/agent/internal/alert"
	"github.com/lostb053/Argus100/agent/internal/checks"
	"github.com/lostb053/Argus100/agent/internal/fix"
	"github.com/lostb053/Argus100/agent/internal/health"
	"github.com/lostb053/Argus100/agent/internal/missing"
	"github.com/lostb053/Argus100/agent/internal/pairing"
	"github.com/lostb053/Argus100/agent/internal/pause"
	"github.com/lostb053/Argus100/agent/internal/services"
	"github.com/lostb053/Argus100/agent/internal/sshaccess"
	"github.com/lostb053/Argus100/agent/internal/watched"
)

// Services is the service list and its monitor. Both are nil when the list
// could not be opened.
type Services struct {
	Store   *services.Store
	Monitor *services.Monitor
	// Checks may be nil, for no checks of logins and backups.
	Checks *checks.Checker
	// Fixes may be nil, for none.
	Fixes *fix.Fixer
	// Alerts may be nil, for none.
	Alerts *alert.Sender
	// Pauses knows what is paused, and Missing what was there. Both may be nil.
	Pauses  *pause.Keeper
	Missing *missing.Tracker
	// Broken says what doesn't work about the agent itself, in words that follow
	// "Argus". Its own data matters most: without it, most of this is nil.
	Broken []string
	// News says which version is out that this one isn't, or nothing. It may be nil.
	News func() string
	// Access knows who may read and change all this. It is never nil.
	Access *access.Keeper
	// SSHAccess has machines let phones in over SSH. It may be nil.
	SSHAccess *sshaccess.Keeper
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
	out = append(out, s.Access.Problems()...)
	if s.Monitor != nil {
		out = append(out, s.Monitor.Problems()...)
	}
	if s.Checks != nil {
		out = append(out, s.Checks.Problems()...)
	}
	return out
}

// Look adds the services and the checks to a scene.
func (s Services) Look(to *watched.Scene) {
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

func (s Services) checks() []watched.Item {
	if s.Checks == nil {
		return nil
	}
	return s.Checks.Items()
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
//	GET    /v1/keys               shared API keys, encrypted; 403 when sharing is off
//
// and to manage:
//
//	GET    /v1/manage             service types and settings
//	PUT    /v1/services/{id}      add or change; DELETE removes. The host "machine:NAME"
//	                              is a machine that the agent reads
//	PUT    /v1/hosts/{id}         add or change; DELETE removes
//	PUT    /v1/order              the order of hosts and services, by ID
//	POST   /v1/services/discover  look for services at their usual ports
//	POST   /v1/services/import    read an Argus app backup
//	POST   /v1/keys/fetch         read API keys from the services
//	PUT    /v1/keys/sharing       switch it on or off that phones get the keys and may log in over SSH
func (s Services) register(mux *http.ServeMux, g gate) {
	add := func(wrap func(http.HandlerFunc) http.Handler, pattern string, h http.HandlerFunc) {
		if s.Store == nil {
			h = func(w http.ResponseWriter, _ *http.Request) {
				fail(w, http.StatusServiceUnavailable, "the service list could not be opened; see the agent's log")
			}
		}
		mux.Handle(pattern, wrap(h))
	}
	handle := func(pattern string, h http.HandlerFunc) { add(g.read, pattern, h) }
	local := func(pattern string, h http.HandlerFunc) { add(g.manage, pattern, h) }
	here := func(pattern string, h http.HandlerFunc) { add(g.here, pattern, h) }

	s.registerAccess(mux, g)

	handle("GET /v1/services", s.list)
	handle("GET /v1/keys", s.keys)

	s.Drives.register(mux, g)
	s.Docker.register(local)
	s.registerChecks(local)
	s.registerAlerts(local)
	s.registerCalm(local)
	s.registerFixes(handle, local, here)
	s.Updates.register(mux, g)
	s.Backups.register(local)
	s.Setup.register(mux, g)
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
		found := s.Monitor.Discover(r.Context(), s.newHosts())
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
			err := s.Store.SetSharing(in.On)
			s.SSHAccess.Changed()
			s.done(w, err)
		}
	})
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
	var machines []pause.Machine
	if who(r).manages() {
		machines = s.machines(l.Hosts)
	}
	writeJSON(w, http.StatusOK, struct {
		*services.List
		// TerminalHosts are the hosts of SSH that are not among Hosts, so the
		// page doesn't offer to edit them.
		TerminalHosts []services.Host     `json:"terminalHosts"`
		SSH           []services.Terminal `json:"ssh"`
		// Machines are those the agent reads, for whoever may add services to them.
		Machines []pause.Machine `json:"machines,omitempty"`
		// CanManage tells the page whether to offer changes.
		CanManage bool `json:"canManage"`
	}{l, hosts[len(l.Hosts):], terminals, machines, who(r).manages()})
}

// machines lists what the agent reads, with the addresses that services on it
// would be found at.
func (s Services) machines(hosts []services.Host) []pause.Machine {
	all := s.Pauses.Machines(hosts)
	for i := range all {
		if !all[i].Local {
			continue
		}
		own, _ := pairing.Addresses([]string{":0"})
		if len(own) == 0 {
			own = []pairing.Address{{Address: "localhost"}}
		}
		for n, a := range own {
			all[i].Addresses = append(all[i].Addresses, services.Address{Label: a.Label, Address: a.Address, Priority: n + 1})
		}
	}
	return all
}

func (s Services) keys(w http.ResponseWriter, r *http.Request) {
	k, err := s.Store.SharedKeys(s.Access.Secret(who(r).Login))
	switch {
	case errors.Is(err, services.ErrNotShared):
		fail(w, http.StatusForbidden, "key sharing is off in the agent")
	case errors.Is(err, services.ErrNoPhone):
		fail(w, http.StatusForbidden, err.Error())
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
	undo, err := s.settle(&in.Service)
	if err == nil {
		if err = s.Store.PutService(in.Service, in.APIKey == nil); err != nil {
			undo()
		}
	}
	s.done(w, err)
}

// newHosts are the machines that the agent reads and no service was put on yet.
func (s Services) newHosts() []services.Host {
	var out []services.Host
	for _, m := range s.machines(s.Store.Hosts()) {
		if m.Host == "" {
			out = append(out, services.Host{ID: services.MachinePrefix + m.Name, Name: m.Name, Addresses: m.Addresses})
		}
	}
	return out
}

// settle makes the host for a service on a machine that has none yet, so that
// nobody has to enter the same machine twice. undo takes it away again.
func (s Services) settle(v *services.Service) (undo func(), err error) {
	undo = func() {}
	name, ok := strings.CutPrefix(v.Host, services.MachinePrefix)
	if !ok {
		return undo, nil
	}
	all := s.machines(s.Store.Hosts())
	i := slices.IndexFunc(all, func(m pause.Machine) bool { return strings.EqualFold(m.Name, name) })
	if i < 0 {
		return undo, fmt.Errorf("there is no machine %q", name)
	}
	if v.Host = all[i].Host; v.Host != "" {
		return undo, nil
	}
	h := services.Host{ID: strings.ToLower(rand.Text()[:10]), Name: all[i].Name, Addresses: all[i].Addresses}
	if err := s.Store.PutHost(h); err != nil {
		return undo, err
	}
	v.Host = h.ID
	return func() { _ = s.Store.DeleteHost(h.ID) }, nil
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
		// Services are the IDs of those that get to see the login. Without a list it is all of them.
		Services []string
	}
	if !readJSON(w, r, &in) {
		return
	}
	slow(w)
	ctx, cancel := context.WithTimeout(r.Context(), slowTimeout-10*time.Second)
	defer cancel()
	res, err := s.Monitor.FetchKeys(ctx, in.User, in.Password, in.OnlyMissing, in.Services)
	if err != nil {
		slog.Error("saving fetched keys", "err", err)
		fail(w, http.StatusInternalServerError, "the keys could not be saved; see the agent's log")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"results": res})
}
