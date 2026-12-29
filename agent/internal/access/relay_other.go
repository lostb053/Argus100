//go:build !windows

package access

import "net/netip"

// fromInside is false: on Linux, containers come from an address of their own,
// unless they were given the computer's network and with it all that is local.
func fromInside(_, _ netip.AddrPort) bool { return false }
