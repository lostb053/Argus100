package access

import (
	"context"
	"net"
	"net/netip"
	"slices"
	"strings"
	"sync"
)

// relays are the programs that pass on what containers and virtual machines
// send. By its address, that looks like it came from this computer.
var relays = []string{"vpnkit.exe", "wslrelay.exe", "gvproxy.exe", "host-switch.exe"}

func isRelay(program string) bool {
	program = strings.ToLower(program)
	return strings.HasPrefix(program, "com.docker.") || slices.Contains(relays, program)
}

type connKey struct{}

// conn is a connection to the agent. Who is at its other end doesn't change.
type conn struct {
	once        sync.Once
	peer, local netip.AddrPort
	inside      bool
}

// Connected is for http.Server.ConnContext. With it, Visit can tell a container
// from the computer that it runs on.
func Connected(ctx context.Context, c net.Conn) context.Context {
	return context.WithValue(ctx, connKey{}, &conn{peer: addrPort(c.RemoteAddr()), local: addrPort(c.LocalAddr())})
}

func addrPort(a net.Addr) netip.AddrPort {
	t, ok := a.(*net.TCPAddr)
	if !ok {
		return netip.AddrPort{}
	}
	p := t.AddrPort()
	return netip.AddrPortFrom(p.Addr().Unmap().WithZone(""), p.Port())
}

// contained is whether the connection, which has an address of this computer at
// both ends, comes from inside a container or a virtual machine.
func contained(ctx context.Context) bool {
	c, ok := ctx.Value(connKey{}).(*conn)
	if !ok {
		return false
	}
	c.once.Do(func() { c.inside = fromInside(c.peer, c.local) })
	return c.inside
}
