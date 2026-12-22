package services

import (
	"fmt"
	"log/slog"
	"net"
	"slices"
	"strconv"
	"strings"
)

// Login is an SSH login the agent uses itself.
type Login struct {
	Name    string
	Address string // host:port
	User    string
	// Key reads its private key. It may be nil, for none.
	Key func() ([]byte, error)
}

// sshKeyPrefix marks SSH keys among the shared keys. Service IDs can't hold a colon.
const sshKeyPrefix = "ssh:"

func loginID(i int) string { return fmt.Sprintf("ssh-%d", i+1) }

// loginKeys reads the private keys of logins, by terminal ID with sshKeyPrefix.
// One that can't be read is left out: the app then asks for a login.
func loginKeys(logins []Login) map[string]string {
	out := map[string]string{}
	for i, l := range logins {
		if l.Key == nil {
			continue
		}
		b, err := l.Key()
		if err != nil {
			slog.Warn("sharing an SSH key", "host", l.Name, "err", err)
			continue
		}
		out[sshKeyPrefix+loginID(i)] = string(b)
	}
	return out
}

// Terminal is an SSH login offered to the Argus app, in the shape of its
// config. It holds no password or key: keys are only shared encrypted.
type Terminal struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Host     string `json:"host"` // a Host's ID
	Port     int    `json:"port"`
	Username string `json:"username"`
}

// Terminals turns logins into terminals. It returns hosts with a new entry for
// each login whose address is not in there yet.
func Terminals(hosts []Host, logins []Login) ([]Host, []Terminal) {
	hosts = slices.Clone(hosts)
	out := []Terminal{}
	for i, l := range logins {
		address, p, err := net.SplitHostPort(l.Address)
		if err != nil {
			continue
		}
		port, err := strconv.Atoi(p)
		if err != nil {
			continue
		}
		id := loginID(i)
		at := slices.IndexFunc(hosts, func(h Host) bool {
			return slices.ContainsFunc(h.Addresses, func(a Address) bool { return strings.EqualFold(a.Address, address) })
		})
		if at < 0 {
			at = len(hosts)
			hosts = append(hosts, Host{ID: id, Name: l.Name, Addresses: []Address{{Address: address, Priority: 1}}})
		}
		out = append(out, Terminal{ID: id, Name: hosts[at].Name, Host: hosts[at].ID, Port: port, Username: l.User})
	}
	return hosts, out
}
