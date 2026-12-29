package pairing

import (
	"bytes"
	"image/png"
	"net/url"
	"testing"
)

func TestLink(t *testing.T) {
	o := Offer{
		Name: "My PC", Port: 7780, Code: "a+b/c=&d", Fingerprint: "x_-",
		Addresses: []Address{{"LAN", "192.168.1.10"}, {"wg 1", "10.0.0.4"}},
	}
	u, err := url.Parse(o.Link())
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	if u.Scheme != "argus-agent" || u.Host != "pair" || q.Get("name") != "My PC" || q.Get("code") != o.Code || q.Get("fp") != o.Fingerprint || q.Get("v") != "2" {
		t.Errorf("link = %s", u)
	}
	if a := q["addr"]; len(a) != 2 || a[0] != "192.168.1.10|LAN" || a[1] != "10.0.0.4|wg 1" {
		t.Errorf("addresses = %v", a)
	}
	b, err := o.PNG()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := png.Decode(bytes.NewReader(b)); err != nil {
		t.Error(err)
	}
}

func TestAddresses(t *testing.T) {
	a, port := Addresses([]string{"127.0.0.1:7781", "192.0.2.7:7781"})
	if port != 7781 || len(a) != 1 || a[0].Address != "192.0.2.7" {
		t.Errorf("addresses = %v, port %d", a, port)
	}
	if a, _ := Addresses([]string{"127.0.0.1:7781"}); len(a) != 0 {
		t.Errorf("loopback offered: %v", a)
	}
	for name, want := range map[string]bool{"vEthernet (WSL)": true, "docker0": true, "br-12ab": true, "Ethernet": false, "win2": false, "wlp2s0": false} {
		if isVirtual(name) != want {
			t.Errorf("isVirtual(%q) = %v", name, !want)
		}
	}
}
