package services

import (
	"net"
	"os"
	"slices"
	"strings"
)

// Place is a machine that the agent reads, and where it is.
type Place struct {
	Name string
	// Address is where it is reached, if it isn't the agent's own computer.
	Address string
	Local   bool
}

// MachinePrefix and the name of a machine that the agent reads stand in for the ID
// of a host that is not there yet.
const MachinePrefix = "machine:"

// OwnAddresses returns what this computer goes by.
func OwnAddresses() []string {
	out := []string{"localhost"}
	if name, err := os.Hostname(); err == nil {
		out = append(out, name)
	}
	addrs, _ := net.InterfaceAddrs()
	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok {
			out = append(out, n.IP.String())
		}
	}
	return out
}

// PlaceOf finds the machine among places that h is: the one with the same address,
// or else with the same name. here is what this computer goes by. It returns -1 if
// the agent doesn't read that machine.
func PlaceOf(h Host, places []Place, here []string) int {
	same := func(p Place) bool {
		by := []string{p.Address}
		if p.Local {
			by = here
		}
		return slices.ContainsFunc(h.Addresses, func(a Address) bool {
			return a.Address != "" && slices.ContainsFunc(by, func(b string) bool { return strings.EqualFold(a.Address, b) })
		})
	}
	if i := slices.IndexFunc(places, same); i >= 0 {
		return i
	}
	return slices.IndexFunc(places, func(p Place) bool { return strings.EqualFold(p.Name, h.Name) })
}
