// Package pairing makes the QR code that sets up the Argus app: it carries the
// agent's addresses, its token, and the secret that opens shared API keys.
package pairing

import (
	"encoding/base64"
	"net"
	"net/netip"
	"net/url"
	"strconv"
	"strings"

	"rsc.io/qr"
)

// Address is one address the app can reach the agent at.
type Address struct {
	Label   string `json:"label"`
	Address string `json:"address"`
}

// Offer is what the app needs to know.
type Offer struct {
	Name      string
	Port      int
	Addresses []Address
	Token     string
	Secret    []byte
}

// Link encodes the offer, e.g.
// argus-agent://pair?v=1&name=pc&port=7780&addr=192.168.1.10|LAN&token=...&secret=...
// The secret is in base64url without padding. Addresses are in order of preference.
func (o Offer) Link() string {
	q := url.Values{
		"v": {"1"}, "name": {o.Name}, "port": {strconv.Itoa(o.Port)}, "token": {o.Token},
		"secret": {base64.RawURLEncoding.EncodeToString(o.Secret)},
	}
	for _, a := range o.Addresses {
		q.Add("addr", a.Address+"|"+a.Label)
	}
	// "+" for a space is a form convention that URI parsers on Android do not share.
	return "argus-agent://pair?" + strings.ReplaceAll(q.Encode(), "+", "%20")
}

// PNG draws the offer as a QR code.
func (o Offer) PNG() ([]byte, error) {
	c, err := qr.Encode(o.Link(), qr.M)
	if err != nil {
		return nil, err
	}
	c.Scale = 6
	return c.PNG(), nil
}

// virtual are parts of the names of network adapters no phone can reach.
var virtual = []string{"vethernet", "docker", "br-", "veth", "virbr", "vmware", "virtualbox", "wsl", "hyper-v", "npcap", "loopback"}

// Addresses lists where a phone could reach an agent listening on listen: the
// addresses named there, or every private IPv4 address of a real adapter when
// it listens on all of them. The port is that of the first one.
func Addresses(listen []string) (found []Address, port int) {
	all := false
	named := map[string]bool{}
	for _, l := range listen {
		host, p, err := net.SplitHostPort(l)
		if err != nil {
			continue
		}
		if port == 0 {
			port, _ = strconv.Atoi(p)
		}
		ip, err := netip.ParseAddr(host)
		switch {
		case host == "" || (err == nil && ip.IsUnspecified()):
			all = true
		case err != nil || !ip.IsLoopback():
			named[host] = true
		}
	}
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil, port
	}
	for _, i := range ifaces {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := i.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			n, ok := a.(*net.IPNet)
			if !ok {
				continue
			}
			ip := n.IP.String()
			if named[ip] || (all && n.IP.To4() != nil && n.IP.IsPrivate() && !isVirtual(i.Name)) {
				found = append(found, Address{Label: i.Name, Address: ip})
				delete(named, ip)
			}
		}
	}
	for host := range named { // a name, or an address of an adapter that is off
		found = append(found, Address{Address: host})
	}
	return found, port
}

func isVirtual(name string) bool {
	name = strings.ToLower(name)
	for _, v := range virtual {
		if strings.Contains(name, v) {
			return true
		}
	}
	return false
}

// Text draws link as a QR code out of half blocks, for a terminal. It sets both
// colours, so it can be scanned on a dark and on a light background.
func Text(link string) (string, error) {
	c, err := qr.Encode(link, qr.L)
	if err != nil {
		return "", err
	}
	const margin = 2
	var b strings.Builder
	for y := -margin; y < c.Size+margin; y += 2 {
		b.WriteString("\x1b[30;107m") // black on white
		for x := -margin; x < c.Size+margin; x++ {
			switch top, bottom := c.Black(x, y), c.Black(x, y+1); {
			case top && bottom:
				b.WriteString("█")
			case top:
				b.WriteString("▀")
			case bottom:
				b.WriteString("▄")
			default:
				b.WriteString(" ")
			}
		}
		b.WriteString("\x1b[0m\n")
	}
	return b.String(), nil
}
