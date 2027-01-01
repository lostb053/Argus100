package agent

import (
	"context"
	"errors"
	"fmt"
	"net"
	"slices"
	"strconv"
	"syscall"
	"time"

	"github.com/lostb053/Argus100/agent/internal/api"
	"github.com/lostb053/Argus100/agent/internal/config"
	"github.com/lostb053/Argus100/agent/internal/data"
	"github.com/lostb053/Argus100/agent/internal/pairing"
)

// listenAgain is how often an address is tried that this computer doesn't have,
// such as that of a VPN that is off.
const listenAgain = 30 * time.Second

// notHere reports whether err says that this computer has no such address.
func notHere(err error) bool {
	return errors.Is(err, syscall.EADDRNOTAVAIL) || errors.Is(err, syscall.Errno(10049)) // the second is Windows'
}

// listen opens all addresses of the config and hands them to serve. One that
// this computer doesn't have now is opened as soon as it does.
func (a *agent) listen(ctx context.Context, serve func(net.Listener)) error {
	var open []net.Listener
	var later []string
	for _, addr := range a.cfg.Listen {
		l, err := net.Listen("tcp", addr)
		if err == nil {
			open = append(open, l)
			continue
		}
		if notHere(err) {
			a.log.Warn("this computer doesn't have that address now; trying again", "addr", addr)
			later = append(later, addr)
			continue
		}
		for _, o := range open {
			_ = o.Close()
		}
		return fmt.Errorf("listen %s: %w", addr, err)
	}
	for _, l := range open {
		serve(l)
	}
	for _, addr := range later {
		go func() {
			tick := time.NewTicker(listenAgain)
			defer tick.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-tick.C:
				}
				l, err := net.Listen("tcp", addr)
				if err == nil {
					serve(l)
					return
				}
				if !notHere(err) {
					a.log.Error("can't listen", "addr", addr, "err", err)
					return
				}
			}
		}()
	}
	return nil
}

func (a *agent) port() string {
	for _, l := range a.cfg.Listen {
		if _, p, err := net.SplitHostPort(l); err == nil {
			return p
		}
	}
	return strconv.Itoa(config.DefaultPort)
}

// networks lists the addresses that others could reach the agent at, and which
// of them it listens on.
func (a *agent) networks() []api.Network {
	all, _ := pairing.Addresses([]string{":" + a.port()})
	on, _ := pairing.Addresses(a.cfg.Listen)
	out := make([]api.Network, 0, len(all))
	for _, n := range all {
		out = append(out, api.Network{Address: n, On: slices.ContainsFunc(on, func(o pairing.Address) bool { return o.Address == n.Address })})
	}
	for _, o := range on { // such as one of a VPN that is off now
		if !slices.ContainsFunc(all, func(n pairing.Address) bool { return n.Address == o.Address }) {
			out = append(out, api.Network{Address: o, On: true})
		}
	}
	return out
}

// setNetwork has the agent listen on these addresses, on all of them if there
// are none, or only on this computer. What somebody wrote in the config by hand
// comes back when it is switched on again.
func (a *agent) setNetwork(on bool, addresses []string) error {
	port := a.port()
	listen := []string{net.JoinHostPort("127.0.0.1", port)}
	switch {
	case !on:
		if reachable(a.cfg.Listen) && a.db != nil {
			if err := data.SetSetting(a.db, data.SettingListen, a.cfg.Listen); err != nil {
				return err
			}
		}
	case len(addresses) > 0:
		known := a.networks()
		for _, addr := range addresses {
			if !slices.ContainsFunc(known, func(n api.Network) bool { return n.Address.Address == addr }) {
				return fmt.Errorf("%s is no address of this computer", addr)
			}
			listen = append(listen, net.JoinHostPort(addr, port))
		}
	default:
		var before []string
		if a.db != nil {
			if err := data.Setting(a.db, data.SettingListen, &before); err != nil {
				return err
			}
		}
		listen = []string{net.JoinHostPort("0.0.0.0", port)}
		if reachable(before) && !reachable(a.cfg.Listen) {
			listen = before
		}
	}
	return a.editConfig(func(raw []byte) ([]byte, error) { return config.SetListen(raw, listen) })
}
