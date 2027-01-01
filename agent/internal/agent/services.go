package agent

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"

	"github.com/lostb053/Argus100/agent/internal/access"
	"github.com/lostb053/Argus100/agent/internal/alert"
	"github.com/lostb053/Argus100/agent/internal/api"
	"github.com/lostb053/Argus100/agent/internal/checks"
	"github.com/lostb053/Argus100/agent/internal/config"
	"github.com/lostb053/Argus100/agent/internal/drivereader"
	"github.com/lostb053/Argus100/agent/internal/fix"
	"github.com/lostb053/Argus100/agent/internal/pause"
	"github.com/lostb053/Argus100/agent/internal/services"
	"github.com/lostb053/Argus100/agent/internal/sshaccess"
	"github.com/lostb053/Argus100/agent/internal/watched"
)

// openServices opens the list of services and starts their checks.
func (a *agent) openServices() (api.Services, error) {
	svc := api.Services{Listen: a.cfg.Listen, Drives: api.DriveReader{State: drivereader.Now, Set: a.setDriveReader}, Updates: a.updates(), Setup: a.setup(), News: a.news}
	for _, h := range a.cfg.Hosts {
		if h.SSH != nil {
			svc.Logins = append(svc.Logins, services.Login{Name: h.Name, Address: h.SSH.Address, User: h.SSH.User})
		}
	}
	defer func() { a.services.Store(&svc) }()
	var err error
	if svc.Access, err = access.Open(a.db, a.cfg.Token, a.log); err != nil {
		return svc, fmt.Errorf("who may read the agent: %w", err)
	}
	broken := func(what string, err error) {
		a.log.Error(what, "err", err)
		svc.Broken = append(svc.Broken, what+": "+err.Error())
	}
	if a.db == nil {
		svc.Broken = append(svc.Broken, fmt.Sprintf("can't open its data, so it doesn't look after services, logins or backups and sends no alerts: %v", a.dbErr))
		return svc, nil
	}
	store, err := services.OpenStore(a.db)
	if err != nil {
		broken("can't read its list of services, so it doesn't look after them and sends no alerts", err)
		return svc, nil
	}
	a.loadDocker(store.Docker())
	svc.Docker = api.Docker{
		Hosts: a.dockerHosts,
		Set:   func(ctx context.Context, host string, on bool) error { return a.setDocker(ctx, store, host, on) },
	}
	svc.Backups = api.Backups{Write: a.writeBackup, Restore: a.stageRestore, Restart: a.requestRestart}
	svc.Store, svc.Monitor, svc.Missing = store, services.NewMonitor(store, a.db, a.log), a.missing
	if svc.Pauses, err = pause.New(a.db, a.places(), svc.Monitor.Now); err != nil {
		broken("can't tell what is paused", err)
	}
	if svc.Checks, err = checks.New(a.db, a.folders(), a.log); err != nil {
		broken("doesn't look after logins and backups", err)
	}
	if svc.Fixes, err = fix.New(a.db, a.startable(), svc.Monitor, a.poller.Snapshots, a.log); err != nil {
		broken("can't start anything again", err)
	} else {
		svc.Fixes.Paused = svc.Pauses.Paused
		if a.missing != nil {
			svc.Fixes.Stopped = a.missing.Stopped
		}
	}
	if svc.SSHAccess, err = sshaccess.Open(a.db, a.doors(), phones(store, svc.Access), func(id string, machines []string) {
		if err := svc.Access.SetKeyed(id, machines); err != nil && !errors.Is(err, access.ErrUnknown) {
			a.log.Error("noting which machines let a phone in", "err", err)
		}
	}, a.log); err != nil {
		broken("can't let phones in on machines over SSH", err)
	} else {
		svc.Access.Removed = func(access.Login) { svc.SSHAccess.Changed() }
	}
	seen := svc // what is looked at, which doesn't include the alerts themselves
	if svc.Alerts, err = alert.New(a.db, cmp.Or(hostname(), "this computer"), a.cfg.Interval, func() alert.Scene { return a.scene(seen) }, a.log); err != nil {
		broken("sends no alerts", err)
	}
	return svc, nil
}

// scene is what alerts are sent about.
func (a *agent) scene(svc api.Services) alert.Scene {
	s := watched.Scene{Snaps: a.poller.Snapshots()}
	svc.Look(&s)
	return alert.Scene{
		Problems: svc.AllProblems(s.Snaps), Doubtful: svc.Pauses.Doubtful(s.Snaps),
		Eyes: watched.Look(s.Snaps, s.Services, s.Checks), Machines: a.machines(),
	}
}

func hostname() string {
	name, _ := os.Hostname()
	return name
}

// places returns every machine and where it is.
func (a *agent) places() []services.Place {
	var out []services.Place
	for _, h := range a.cfg.Hosts {
		p := services.Place{Name: h.Name, Local: h.Mode == config.ModeLocal}
		if h.SSH != nil {
			p.Address, _, _ = net.SplitHostPort(h.SSH.Address)
		} else if h.Agent != nil {
			if u, err := url.Parse(h.Agent.URL); err == nil {
				p.Address = u.Hostname()
			}
		}
		out = append(out, p)
	}
	return out
}

// folders returns the machines whose folders can be looked into.
func (a *agent) folders() []checks.Machine {
	out := []checks.Machine{}
	for _, t := range a.targets {
		if f := t.Folders(); f != nil {
			out = append(out, checks.Machine{Name: t.Name, Local: t.Local(), Folders: f})
		}
	}
	return out
}

// phones returns those that may log in over SSH, each with its own key.
func phones(store *services.Store, who *access.Keeper) func() []sshaccess.Phone {
	return func() []sshaccess.Phone {
		var out []sshaccess.Phone
		if !store.Sharing() {
			return nil
		}
		for _, l := range who.List() {
			if l.Kind == access.Phone && l.Key != "" {
				out = append(out, sshaccess.Phone{ID: l.ID, Name: l.Name, Key: l.Key})
			}
		}
		return out
	}
}

// doors returns the machines that the agent logs in to over SSH.
func (a *agent) doors() []sshaccess.Machine {
	var out []sshaccess.Machine
	for _, t := range a.targets {
		if k := t.Keys(); k != nil {
			out = append(out, sshaccess.Machine{Name: t.Name, Keys: k})
		}
	}
	return out
}

// startable returns the machines where things can be started again.
func (a *agent) startable() []fix.Machine {
	var out []fix.Machine
	for _, t := range a.targets {
		s := t.Starter()
		if s == nil {
			continue
		}
		m := fix.Machine{Name: t.Name, Local: t.Local(), Starter: s, Look: func(ctx context.Context) { a.poller.PollUnits(ctx, t) }}
		for _, h := range a.cfg.Hosts {
			if h.Name == t.Name && h.SSH != nil {
				m.Address, _, _ = net.SplitHostPort(h.SSH.Address)
			}
		}
		out = append(out, m)
	}
	return out
}

// setDriveReader asks for administrator rights, then reads the drives again so
// the page shows the difference.
func (a *agent) setDriveReader(on bool) error {
	if err := drivereader.Ask(on); err != nil {
		a.log.Warn("drive reader", "on", on, "err", err)
		return err
	}
	a.log.Info("drive reader", "on", on)
	for _, t := range a.targets {
		if t.Local() {
			a.poller.PollDrives(context.Background(), t)
		}
	}
	return nil
}
