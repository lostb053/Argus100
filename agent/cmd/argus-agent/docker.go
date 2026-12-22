package main

import (
	"context"
	"slices"
	"sync/atomic"

	"github.com/lostb053/Argus100/agent/internal/api"
	"github.com/lostb053/Argus100/agent/internal/services"
)

// Containers are only listed where someone asked for it: with docker: true in
// the config, or with the switch on the page, which is kept with the services.

// dockerSwitches holds one switch for each host the agent reads itself. A host
// read only through its own agent decides there.
type dockerSwitches map[string]*atomic.Bool

// loadDocker sets the switches from what was saved.
func (a *agent) loadDocker(store *services.Store) {
	on := store.Docker()
	for name, sw := range a.docker {
		sw.Store(a.dockerFixed(name) || slices.Contains(on, name))
	}
}

func (a *agent) dockerFixed(name string) bool {
	for _, h := range a.cfg.Hosts {
		if h.Name == name {
			return h.Docker
		}
	}
	return false
}

func (a *agent) dockerHosts() []api.DockerHost {
	errs := map[string]string{}
	for _, s := range a.poller.Snapshots() {
		errs[s.Name] = s.UnitsError
	}
	hosts := make([]api.DockerHost, 0, len(a.docker))
	for _, h := range a.cfg.Hosts {
		if sw := a.docker[h.Name]; sw != nil {
			d := api.DockerHost{Name: h.Name, On: sw.Load(), Fixed: h.Docker}
			if d.On {
				d.Error = errs[h.Name]
			}
			hosts = append(hosts, d)
		}
	}
	return hosts
}

func (a *agent) setDocker(ctx context.Context, store *services.Store, host string, on bool) error {
	sw := a.docker[host]
	if sw == nil || a.dockerFixed(host) {
		return services.ErrNotFound
	}
	if err := store.SetDocker(host, on); err != nil {
		return err
	}
	sw.Store(on)
	for _, t := range a.targets {
		if t.Name == host {
			a.poller.PollUnits(ctx, t)
		}
	}
	return nil
}
