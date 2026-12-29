package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/lostb053/Argus100/agent/internal/collect"
	"github.com/lostb053/Argus100/agent/internal/config"
	"github.com/lostb053/Argus100/agent/internal/pairing"
)

// Machine is a host of the config, without its secrets.
type Machine struct {
	Name     string   `json:"name"`
	Mode     string   `json:"mode"`
	Address  string   `json:"address,omitempty"`
	User     string   `json:"user,omitempty"`
	KeyFile  string   `json:"keyFile,omitempty"` // empty when the key is saved in the database
	AgentURL string   `json:"agentUrl,omitempty"`
	Watch    []string `json:"watch,omitempty"`
}

// MachineChange is a Machine with what is needed to log in.
type MachineChange struct {
	Machine
	// Key is an SSH private key. Empty keeps the saved one.
	Key string `json:"key"`
	// HostKey is the line of known_hosts that a person agreed to.
	HostKey string `json:"hostKey"`
	// AgentToken is the token of the agent there. Empty keeps the saved one.
	AgentToken string `json:"agentToken"`
	// Rename is another name for it, which keeps its history. Empty keeps the name.
	Rename string `json:"rename,omitempty"`
}

// State is what the config says about this agent.
type State struct {
	Machines []Machine `json:"machines"`
	Listen   []string  `json:"listen"`
	// Networks are the addresses of this computer, and which it listens on.
	Networks []Network `json:"networks"`
	// Network is whether other devices can reach the agent.
	Network bool `json:"network"`
	// Writable is false when the agent may not change its config, as on Linux.
	Writable  bool   `json:"writable"`
	Config    string `json:"config"`
	Data      string `json:"data"`
	Autostart *bool  `json:"autostart"` // null where the agent has no say in it
}

// Network is an address of this computer.
type Network struct {
	pairing.Address
	On bool `json:"on"`
}

// Setup changes the config. Every change restarts the agent.
type Setup struct {
	State  func() (State, error)
	Put    func(MachineChange) error
	Delete func(name string) error
	Probe  func(ctx context.Context, m MachineChange) (collect.Probe, error)
	// SetNetwork takes the addresses to listen on, or none for all of them.
	SetNetwork   func(on bool, addresses []string) error
	SetAutostart func(on bool) error
	Restart      func()
}

// register adds, only for requests from the agent's own computer:
//
//	GET    /v1/setup            what the config says
//	PUT    /v1/setup/network    let other devices reach the agent, or not
//	PUT    /v1/setup/autostart  start when this user signs in, or not
//	PUT    /v1/machines/{name}  add or change; DELETE removes
//	POST   /v1/machines/probe   the host key of an SSH host, and whether the login works
func (s Setup) register(mux *http.ServeMux, g gate) {
	if s.State == nil {
		return
	}
	local := func(pattern string, h http.HandlerFunc) { mux.Handle(pattern, g.manage(h)) }
	restart := func(w http.ResponseWriter, err error) {
		if err != nil {
			s.fail(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
		s.Restart() // the server finishes this answer before it stops
	}
	local("GET /v1/setup", func(w http.ResponseWriter, _ *http.Request) {
		st, err := s.State()
		if err != nil {
			s.fail(w, err)
			return
		}
		writeJSON(w, http.StatusOK, st)
	})
	local("PUT /v1/setup/network", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			On        bool
			Addresses []string
		}
		if readJSON(w, r, &in) {
			restart(w, s.SetNetwork(in.On, in.Addresses))
		}
	})
	local("PUT /v1/setup/autostart", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ On bool }
		if !readJSON(w, r, &in) {
			return
		}
		if err := s.SetAutostart(in.On); err != nil {
			s.fail(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	})
	local("POST /v1/machines/probe", func(w http.ResponseWriter, r *http.Request) {
		var in MachineChange
		if !readJSON(w, r, &in) {
			return
		}
		slow(w)
		p, err := s.Probe(r.Context(), in)
		if err != nil {
			s.fail(w, err)
			return
		}
		writeJSON(w, http.StatusOK, p)
	})
	local("PUT /v1/machines/{name}", func(w http.ResponseWriter, r *http.Request) {
		var in MachineChange
		if readJSON(w, r, &in) {
			in.Name = r.PathValue("name")
			restart(w, s.Put(in))
		}
	})
	local("DELETE /v1/machines/{name}", func(w http.ResponseWriter, r *http.Request) { restart(w, s.Delete(r.PathValue("name"))) })
}

func (Setup) fail(w http.ResponseWriter, err error) {
	code := http.StatusBadRequest
	if errors.Is(err, config.ErrNoHost) {
		code = http.StatusNotFound
	}
	slog.Warn("setup", "err", err)
	fail(w, code, err.Error())
}
