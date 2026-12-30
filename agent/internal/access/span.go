package access

import (
	"fmt"
	"net/netip"
	"strings"
)

// span is a range of addresses.
type span struct{ first, last netip.Addr }

func (s span) holds(a netip.Addr) bool {
	return a.IsValid() && a.BitLen() == s.first.BitLen() && s.first.Compare(a) <= 0 && a.Compare(s.last) <= 0
}

func spans(list []string) ([]span, error) {
	out := make([]span, 0, len(list))
	for _, text := range list {
		s, err := parseSpan(text)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, nil
}

// parseSpan reads 192.168.1.10, 192.168.1.10-20, 192.168.1.10-192.168.1.20 and
// 192.168.1.0/24.
func parseSpan(text string) (span, error) {
	bad := fmt.Errorf("%q is no address, and no range such as 192.168.1.10-20 or 192.168.1.0/24", text)
	if p, err := netip.ParsePrefix(text); err == nil {
		p = p.Masked()
		if p.Bits() == 0 {
			return span{}, fmt.Errorf("%s would let in everyone", text)
		}
		return span{p.Addr(), lastOf(p)}, nil
	}
	from, to, ranged := strings.Cut(text, "-")
	first, err := netip.ParseAddr(strings.TrimSpace(from))
	if err != nil {
		return span{}, bad
	}
	first = first.Unmap().WithZone("")
	if !ranged {
		return span{first, first}, nil
	}
	to = strings.TrimSpace(to)
	last, err := netip.ParseAddr(to)
	if err != nil && first.Is4() { // only the end of it
		last, err = netip.ParseAddr(first.String()[:strings.LastIndexByte(first.String(), '.')+1] + to)
	}
	last = last.Unmap().WithZone("")
	if err != nil || last.BitLen() != first.BitLen() || last.Less(first) {
		return span{}, bad
	}
	return span{first, last}, nil
}

func lastOf(p netip.Prefix) netip.Addr {
	b := p.Addr().AsSlice()
	for i := p.Bits(); i < len(b)*8; i++ {
		b[i/8] |= 1 << (7 - i%8)
	}
	a, _ := netip.AddrFromSlice(b)
	return a
}
