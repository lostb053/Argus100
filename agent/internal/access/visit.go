package access

import (
	"crypto/hmac"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"time"
)

const (
	// window is the time in which wrong tokens and moves are counted.
	window = 10 * time.Minute
	// guesses is how many wrong tokens an address has before it has to wait.
	guesses = 10
	// loudFor is how long somebody who guessed is reported.
	loudFor = 24 * time.Hour
	// movesInWindow is how often a login goes back and forth between two addresses
	// when two use it. A phone that leaves the Wi-Fi does so once.
	movesInWindow = 4
)

// Visit is where a request comes from.
type Visit struct {
	// From is the address of whoever asks, also behind a proxy that is trusted.
	From netip.Addr
	// Here is whether that is the agent's own computer, and not a container on it.
	Here bool
	// Private is whether nobody on the way can read along, or somebody has said
	// that this address may do without.
	Private bool
	// Safe is the same for all of the way, with what is known of a proxy. It takes
	// that to change things.
	Safe bool
	// Proxied is whether it was passed on by somebody.
	Proxied bool
}

// forwarding are the headers that proxies and tunnels add to what they pass on.
var forwarding = []string{
	"Forwarded", "Via", "X-Forwarded-For", "X-Forwarded-Host", "X-Forwarded-Proto", "X-Forwarded-Server", "X-Original-Forwarded-For",
	"X-Real-Ip", "X-Client-Ip", "X-Cluster-Client-Ip", "True-Client-Ip", "Cf-Connecting-Ip", "Cf-Ray", "Fly-Client-Ip", "Tailscale-User-Login",
}

// Visit works out where r comes from.
func (k *Keeper) Visit(r *http.Request) Visit {
	host, _, _ := net.SplitHostPort(r.RemoteAddr)
	peer, _ := netip.ParseAddr(host)
	peer = peer.Unmap().WithZone("")
	// Opened by its LAN address on the same computer: both ends are that address.
	own := peer.IsLoopback()
	if here, ok := r.Context().Value(http.LocalAddrContextKey).(*net.TCPAddr); ok && peer.IsValid() {
		a, _ := netip.AddrFromSlice(here.IP)
		own = own || a.Unmap() == peer
	}
	k.mu.Lock()
	listed := slices.ContainsFunc(k.plain, func(s span) bool { return s.holds(peer) })
	k.mu.Unlock()
	v := Visit{From: peer, Private: own || listed || r.TLS != nil}
	// Behind a proxy on this computer, every visitor would look local.
	v.Proxied = slices.ContainsFunc(forwarding, func(name string) bool { return len(r.Header.Values(name)) > 0 })
	if !v.Proxied {
		v.Here, v.Safe = own && !contained(r.Context()), v.Private
		return v
	}
	if own || listed { // it can be believed
		if list := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ","); len(list) > 0 {
			if a, err := netip.ParseAddr(strings.TrimSpace(list[len(list)-1])); err == nil {
				v.From = a.Unmap().WithZone("")
			}
		}
		v.Safe = strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
	}
	return v
}

// Who returns the login of r, or why it has none.
func (k *Keeper) Who(r *http.Request, v Visit) (Login, error) {
	got, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	k.mu.Lock()
	defer k.mu.Unlock()
	now := k.now()
	if ok && hmac.Equal([]byte(got), []byte(k.token)) {
		if v.Here {
			return Login{Kind: Owner, Name: "this computer", Manage: true}, nil
		}
		if !k.s.Shared {
			return Login{}, ErrToken
		}
		k.s.SharedSeen, k.s.SharedFrom = now, v.From.String()
		k.saveSeen(now)
		return Login{ID: string(Shared), Kind: Shared, Name: "paired before"}, nil
	}
	hash := hashOf(got)
	i := slices.IndexFunc(k.s.Logins, func(l Login) bool { return hmac.Equal(l.Hash, hash) })
	if !ok || got == "" {
		i = -1
	}
	// A good login always gets in. Otherwise somebody behind the same address,
	// or a program that makes one up, could lock out a phone.
	if i < 0 && !v.Here && k.blocked(v.From) {
		return Login{}, ErrMany
	}
	if !ok || got == "" {
		return Login{}, ErrToken
	}
	if i < 0 {
		if !v.Here && !slices.ContainsFunc(k.s.Forgotten, func(h []byte) bool { return hmac.Equal(h, hash) }) {
			k.miss(v.From)
		}
		return Login{}, ErrToken
	}
	if !v.Private {
		return Login{}, ErrPlain
	}
	l := &k.s.Logins[i]
	from := v.From.String()
	if l.From != from && l.From != "" {
		m := k.moves[l.ID]
		if m == nil {
			m = &moves{}
			k.moves[l.ID] = m
		}
		m.add(now, l.From)
	}
	l.Seen, l.From = now, from
	k.saveSeen(now)
	return *l, nil
}

func (k *Keeper) saveSeen(now time.Time) {
	if k.db != nil && now.Sub(k.savedAt) >= saveEvery {
		if err := k.save(k.s); err != nil {
			k.savedAt = now // not with every request
			k.log.Warn("saving who was here", "err", err)
		}
	}
}

// wrong are the tokens that an address got wrong.
type wrong struct {
	at   []time.Time // in the window
	all  int
	last time.Time
	seen bool
}

func (w *wrong) loud(now time.Time) bool {
	return w.all >= guesses && !w.seen && now.Sub(w.last) < loudFor
}

const maxWrong = 1000

func (k *Keeper) miss(from netip.Addr) {
	now := k.now()
	w := k.wrong[from]
	if w == nil {
		if len(k.wrong) >= maxWrong {
			oldest := from
			for a, o := range k.wrong {
				if oldest == from || o.last.Before(k.wrong[oldest].last) {
					oldest = a
				}
			}
			delete(k.wrong, oldest)
		}
		w = &wrong{}
		k.wrong[from] = w
	}
	if now.Sub(w.last) > loudFor {
		w.all, w.seen = 0, false
	}
	w.at = append(slices.DeleteFunc(w.at, func(t time.Time) bool { return now.Sub(t) > window }), now)
	w.all++
	w.last = now
}

func (k *Keeper) blocked(from netip.Addr) bool {
	w, now := k.wrong[from], k.now()
	if w == nil || from.IsLoopback() {
		return false
	}
	w.at = slices.DeleteFunc(w.at, func(t time.Time) bool { return now.Sub(t) > window })
	return len(w.at) >= guesses
}

// moves are the times at which a login came from another address than before.
type moves struct {
	at   []time.Time
	from []string
}

func (m *moves) add(now time.Time, before string) {
	m.at, m.from = append(m.at, now), append(m.from, before)
	if n := len(m.at) - movesInWindow; n > 0 {
		m.at, m.from = m.at[n:], m.from[n:]
	}
}

// twice returns the other address of a login that goes back and forth.
func (m *moves) twice(now time.Time) string {
	if m == nil || len(m.at) < movesInWindow || now.Sub(m.at[0]) > window {
		return ""
	}
	// Back to where it was before, and not on to somewhere else.
	if last := len(m.from) - 1; m.from[last] == m.from[last-2] && m.from[last-1] == m.from[last-3] {
		return m.from[last]
	}
	return ""
}

// Plainly sends a browser that comes without encryption to the same page with
// it, unless its address may do without. Others, such as the phones that only
// look whether the agent is there, get their answer.
func (k *Keeper) Plainly(page http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		v := k.Visit(r)
		if v.Private || !strings.Contains(r.Header.Get("Accept"), "text/html") {
			page.ServeHTTP(w, r)
			return
		}
		if v.Proxied { // sent on to https, it would only come back
			if k.Shared().On {
				page.ServeHTTP(w, r)
				return
			}
			http.Error(w, "The proxy at "+v.From.String()+" connects without encryption. Have it use https, or add its address to the list under Settings, Access.", http.StatusForbidden)
			return
		}
		http.Redirect(w, r, "https://"+r.Host+"/", http.StatusTemporaryRedirect) //nolint:gosec // to the same place; the fragment stays
	})
}
