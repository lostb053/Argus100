package services

import (
	"fmt"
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
}

func loginID(i int) string { return fmt.Sprintf("ssh-%d", i+1) }

// Terminal is an SSH login offered to the Argus app, in the shape of its
// config. It holds no password or key: a phone logs in with a key of its own.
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
