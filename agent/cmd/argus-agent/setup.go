package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/lostb053/Argus100/agent/internal/api"
	"github.com/lostb053/Argus100/agent/internal/autostart"
	"github.com/lostb053/Argus100/agent/internal/collect"
	"github.com/lostb053/Argus100/agent/internal/config"
	"github.com/lostb053/Argus100/agent/internal/data"
)

// setup lets the page and the window change config.yaml.
func (a *agent) setup() api.Setup {
	return api.Setup{
		State: a.setupState, Put: a.putMachine, Delete: a.deleteMachine, Probe: a.probe,
		SetNetwork: a.setNetwork, SetAutostart: a.setAutostart, Restart: a.requestRestart,
	}
}

func (a *agent) setupState() (api.State, error) {
	st := api.State{Listen: a.cfg.Listen, Network: reachable(a.cfg.Listen), Config: a.cfgPath, Data: a.dataDir, Machines: []api.Machine{}}
	if f, err := os.OpenFile(a.cfgPath, os.O_WRONLY, 0); err == nil {
		st.Writable = f.Close() == nil
	}
	if a.canAutostart {
		on, err := autostart.On()
		if err != nil {
			return st, err
		}
		st.Autostart = &on
	}
	for _, h := range a.cfg.Hosts {
		m := api.Machine{Name: h.Name, Mode: h.Mode, Watch: h.Watch}
		if h.SSH != nil {
			m.Address, m.User, m.KeyFile = h.SSH.Address, h.SSH.User, h.SSH.Key
		}
		if h.Agent != nil {
			m.AgentURL = h.Agent.URL
		}
		st.Machines = append(st.Machines, m)
	}
	return st, nil
}

// reachable reports whether any address is more than this computer's own.
func reachable(listen []string) bool {
	return slices.ContainsFunc(listen, func(l string) bool {
		host, _, err := net.SplitHostPort(l)
		ip := net.ParseIP(host)
		return err == nil && host != "localhost" && (ip == nil || !ip.IsLoopback())
	})
}

func (a *agent) setNetwork(on bool) error {
	port := strconv.Itoa(config.DefaultPort)
	if _, p, err := net.SplitHostPort(a.cfg.Listen[0]); err == nil {
		port = p
	}
	host := "127.0.0.1"
	if on {
		host = "0.0.0.0"
	}
	return a.editConfig(func(raw []byte) ([]byte, error) { return config.SetListen(raw, []string{net.JoinHostPort(host, port)}) })
}

func (a *agent) setAutostart(on bool) error {
	if !a.canAutostart {
		return errors.New("only the tray app starts at sign-in")
	}
	return autostart.Set(on, a.cfgPath)
}

// editConfig changes the file as it is now, which may be newer than what runs.
func (a *agent) editConfig(edit func(raw []byte) ([]byte, error)) error {
	raw, err := os.ReadFile(a.cfgPath)
	if err != nil {
		return err
	}
	changed, err := edit(raw)
	if err != nil {
		return err
	}
	if err := config.Save(a.cfgPath, changed); err != nil {
		if errors.Is(err, os.ErrPermission) {
			return fmt.Errorf("the agent may not change %s; edit it as root and restart the agent", a.cfgPath)
		}
		return err
	}
	return nil
}

func (a *agent) machine(name string) *config.Host {
	if i := slices.IndexFunc(a.cfg.Hosts, func(h config.Host) bool { return h.Name == name }); i >= 0 {
		return &a.cfg.Hosts[i]
	}
	return nil
}

func withPort(address string) string {
	if _, _, err := net.SplitHostPort(address); err == nil {
		return address
	}
	return net.JoinHostPort(strings.Trim(address, "[]"), "22")
}

// sshKey is the key to use with m: a new one, or the one m already has.
func (a *agent) sshKey(m api.MachineChange) ([]byte, error) {
	if m.Key != "" {
		return []byte(m.Key), nil
	}
	return collect.ReadSSHKey(m.KeyFile, a.saved(data.SecretMachineKey+m.Name))
}

func (a *agent) probe(ctx context.Context, m api.MachineChange) (collect.Probe, error) {
	if m.Address == "" || m.User == "" {
		return collect.Probe{}, errors.New("give an address and a user")
	}
	key, err := a.sshKey(m)
	if err != nil {
		return collect.Probe{}, err
	}
	signer, err := collect.ParseSSHKey(key)
	if err != nil {
		return collect.Probe{}, err
	}
	return collect.ProbeSSH(ctx, withPort(m.Address), m.User, signer)
}

func (a *agent) putMachine(m api.MachineChange) error {
	if a.db == nil {
		return errors.New("the agent's database is not open; see its log")
	}
	m.Name = strings.TrimSpace(m.Name)
	h := config.Host{Name: m.Name, Mode: m.Mode, Watch: m.Watch}
	old := a.machine(m.Name)
	if old != nil {
		h.Docker = old.Docker
	}
	if h.UsesSSH() {
		h.SSH = &config.SSH{Address: withPort(m.Address), User: m.User}
		if m.Key == "" {
			h.SSH.Key = m.KeyFile
		}
		if old != nil && old.SSH != nil && old.SSH.KnownHosts != defaultKnownHosts() {
			h.SSH.KnownHosts = old.SSH.KnownHosts
		}
	}
	if h.UsesAgent() {
		h.Agent = &config.Agent{URL: m.AgentURL, Token: m.AgentToken}
		if m.AgentToken == "" && old != nil && old.Agent != nil {
			h.Agent.Token = old.Agent.Token
		}
	}
	// The keys go first: without them the config would name a host it can't open.
	for name, v := range map[string]string{data.SecretMachineKey + m.Name: m.Key, data.SecretHostKey + m.Name: m.HostKey} {
		if v == "" {
			continue
		}
		if err := a.db.SetSecret(a.db, name, []byte(v)); err != nil {
			return err
		}
	}
	to := strings.TrimSpace(m.Rename)
	if to == "" || to == m.Name {
		return a.editConfig(func(raw []byte) ([]byte, error) { return config.PutHost(raw, h) })
	}
	if a.machine(to) != nil {
		return fmt.Errorf("there is a machine called %s already", to)
	}
	if err := a.db.Planned(data.Rename{From: m.Name, To: to}); err != nil {
		return err
	}
	return a.editConfig(func(raw []byte) ([]byte, error) {
		raw, err := config.PutHost(raw, h)
		if err != nil {
			return nil, err
		}
		return config.RenameHost(raw, m.Name, to)
	})
}

func defaultKnownHosts() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".ssh", "known_hosts")
}

func (a *agent) deleteMachine(name string) error {
	if err := a.editConfig(func(raw []byte) ([]byte, error) { return config.DeleteHost(raw, name) }); err != nil {
		return err
	}
	if a.db == nil {
		return nil
	}
	return errors.Join(a.db.DeleteSecret(a.db, data.SecretMachineKey+name), a.db.DeleteSecret(a.db, data.SecretHostKey+name))
}
