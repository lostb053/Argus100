// Package agent puts the parts of the program together: it reads the config,
// starts what looks after the machines and the services, and serves the API. It
// also holds the ways to run it, as a service, in the tray or in a terminal.
//
// The config and its changes are in setup.go, the parts that are started in
// services.go, and the server in serve.go.
package agent

import (
	"errors"
	"fmt"
	"log/slog"
	"sync/atomic"

	"github.com/lostb053/Argus100/agent/internal/api"
	"github.com/lostb053/Argus100/agent/internal/backup"
	"github.com/lostb053/Argus100/agent/internal/collect"
	"github.com/lostb053/Argus100/agent/internal/config"
	"github.com/lostb053/Argus100/agent/internal/data"
	"github.com/lostb053/Argus100/agent/internal/forecast"
	"github.com/lostb053/Argus100/agent/internal/missing"
	"github.com/lostb053/Argus100/agent/internal/poller"
)

// BuildInfo is what was set when this program was built.
type BuildInfo struct {
	Version string
	// Asset is the file name in a release, for updating.
	Asset string
	// Made is when a build that is no release was made, in seconds since 1970.
	Made string
	// Tray means that it starts in the tray without being asked to.
	Tray bool
}

// Build is this program. The main function sets it before anything else.
var Build = BuildInfo{Version: "dev", Made: "0"}

// agent is a loaded config with its poller and HTTP server, not yet running.
type agent struct {
	cfg     *config.Config
	cfgPath string
	// db is nil when it could not be opened.
	db      *data.DB
	targets []poller.Target
	poller  *poller.Poller
	dataDir string
	log     *slog.Logger
	// services is empty until serve opens them.
	services atomic.Pointer[api.Services]
	docker   dockerSwitches
	// missing may be nil.
	missing *missing.Tracker
	// latest is a version that is out and newer, and lookNow asks for a look.
	latest  atomic.Pointer[string]
	lookNow chan struct{}
	// dbErr is why db is nil.
	dbErr error
	// canAutostart is set for the tray app.
	canAutostart bool
	// restart gets a value when the agent should start again.
	restart chan struct{}
}

// purpose is what an agent is loaded for.
type purpose int

const (
	serving  purpose = iota
	once             // to read every host once, beside a running agent
	checking         // to see whether the config works; any host that doesn't is an error
)

func newAgent(cfgPath string, log *slog.Logger, use purpose) (*agent, error) {
	cfg, err := config.Load(cfgPath)
	if err != nil {
		return nil, err
	}
	a := &agent{cfg: cfg, cfgPath: cfgPath, dataDir: cfg.Folder(cfgPath), log: log, docker: dockerSwitches{}, restart: make(chan struct{}, 1), lookNow: make(chan struct{}, 1)}
	if err := a.open(use); err != nil {
		return nil, err
	}
	if a.targets, err = a.buildTargets(use == checking); err != nil {
		a.close()
		return nil, err
	}
	a.poller = poller.New(a.targets, cfg.Interval, cfg.Timeout, log)
	if use == serving && a.db != nil {
		ahead := forecast.New(a.db, log)
		if a.missing, err = missing.Open(a.db, log); err != nil {
			log.Error("what the machines had before is not known", "err", err)
			a.missing = nil
		}
		a.poller.OnRead(func(snaps []collect.Snapshot) {
			ahead.Look(snaps)
			if a.missing != nil {
				a.missing.Look(snaps)
			}
		})
	}
	return a, nil
}

// open opens the database. Host health matters more than its history, so if
// that fails the agent runs without it.
func (a *agent) open(use purpose) error {
	if use != serving {
		var err error
		a.db, err = data.OpenExisting(a.dataDir)
		if err != nil {
			a.log.Warn("no saved data", "err", err)
		}
		return nil
	}
	done, configKept, err := backup.Apply(a.dataDir, a.cfgPath)
	if err != nil {
		return fmt.Errorf("restoring the backup: %w", err)
	}
	if done {
		a.log.Info("backup restored", "configKept", configKept)
		if a.cfg, err = config.Load(a.cfgPath); err != nil {
			return err
		}
	}
	if a.db, err = data.Open(a.dataDir); err != nil {
		a.log.Error("no services and no history", "folder", a.dataDir, "err", err)
		a.dbErr = err
		return nil
	}
	if err := a.db.ApplyRenames(a.machineNames()); err != nil {
		a.log.Error("a renamed machine has lost its history", "err", err)
	}
	return nil
}

// machineNames returns those in the config.
func (a *agent) machineNames() []string {
	names := make([]string, len(a.cfg.Hosts))
	for i, h := range a.cfg.Hosts {
		names[i] = h.Name
	}
	return names
}

func (a *agent) close() {
	for _, t := range a.targets {
		t.Close()
	}
	if a.db != nil {
		_ = a.db.Close()
	}
}

// saved returns a secret from the database, or nil.
func (a *agent) saved(name string) []byte {
	if a.db == nil {
		return nil
	}
	b, err := a.db.Secret(a.db, name)
	if err != nil && !errors.Is(err, data.ErrNoSecret) {
		a.log.Warn("a saved key can't be used", "err", err)
	}
	return b
}

// buildTargets also adds a switch to a.docker for each host it can list. A host
// that can't be set up is shown as not reporting, unless strict.
func (a *agent) buildTargets(strict bool) ([]poller.Target, error) {
	var targets []poller.Target
	for _, h := range a.cfg.Hosts {
		var routes []collect.Collector
		sw := &atomic.Bool{}
		sw.Store(h.Docker)
		if h.Mode == config.ModeLocal || h.UsesSSH() {
			a.docker[h.Name] = sw
		}
		if h.Mode == config.ModeLocal {
			routes = append(routes, collect.NewLocal(h.Watch, sw))
		}
		if h.UsesSSH() {
			s, err := collect.NewSSH(collect.SSHConfig{
				Address:        h.SSH.Address,
				User:           h.SSH.User,
				KeyFile:        h.SSH.Key,
				KnownHostsFile: h.SSH.KnownHosts,
				Key:            a.saved(data.SecretMachineKey + h.Name),
				HostKey:        a.saved(data.SecretHostKey + h.Name),
				Watch:          h.Watch,
				Docker:         sw,
			})
			switch {
			case err == nil:
				routes = append(routes, s)
			case strict:
				return nil, fmt.Errorf("host %s: %w", h.Name, err)
			default:
				a.log.Error("host can't be read", "host", h.Name, "err", err)
				routes = append(routes, collect.Broken{Route: collect.SourceSSH, Err: err})
			}
		}
		if h.UsesAgent() {
			routes = append(routes, collect.NewAgent(h.Agent.URL, h.Agent.Token))
		}
		t := poller.Target{Name: h.Name, Collector: routes[0]}
		if len(routes) > 1 {
			t.Second = routes[1]
		}
		targets = append(targets, t)
	}
	return targets, nil
}
