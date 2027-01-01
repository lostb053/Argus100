package services

import (
	"context"
	"fmt"
	"html"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"sync"
)

// Discover looks for known services at their default ports on every host,
// and on more that are not in the list yet, and
// returns those not in the list yet. Nothing is saved: a port is only a hint
// at what is there.
func (m *Monitor) Discover(ctx context.Context, more []Host) []Service {
	d := m.store.snapshot()
	byPort := map[int][]Type{}
	for _, t := range Types {
		if t.Port != 0 {
			byPort[t.Port] = append(byPort[t.Port], t)
		}
	}
	var mu sync.Mutex
	var found []Service
	var wg sync.WaitGroup
	limit := make(chan struct{}, 16)
	for _, h := range slices.Concat(d.Hosts, more) {
		for port, types := range byPort {
			if slices.ContainsFunc(d.Services, func(s Service) bool { return s.Host == h.ID && s.Port == port }) {
				continue
			}
			wg.Go(func() {
				limit <- struct{}{}
				defer func() { <-limit }()
				if s, ok := m.identify(ctx, h, types); ok {
					mu.Lock()
					defer mu.Unlock()
					found = append(found, s)
				}
			})
		}
	}
	wg.Wait()
	slices.SortFunc(found, func(a, b Service) int { return strings.Compare(a.Host+a.Name, b.Host+b.Name) })
	for i := range found {
		found[i].ID = freeID(d, found[i].Type, found[i].Host)
		d.Services = append(d.Services, found[i]) // so the next one gets another ID
	}
	return found
}

// identify checks one port of h, which every one of types uses by default. If
// they are several, or other software uses it too, the page has to name the
// app. One that names none of them is offered as a generic service.
func (m *Monitor) identify(ctx context.Context, h Host, types []Type) (Service, bool) {
	s := Service{Name: types[0].Label, Type: types[0].ID, Host: h.ID, Scheme: "http", Port: types[0].Port}
	st, base := m.check(ctx, s, &h)
	if !st.Online {
		return s, false
	}
	t := types[0]
	if len(types) > 1 || t.Shared {
		f := &fetcher{ctx: ctx, base: base, client: newClient(nil)}
		defer f.client.CloseIdleConnections()
		_, page, _ := f.do(http.MethodGet, "/", nil, nil) // unreadable counts as naming none
		i := slices.IndexFunc(types, func(t Type) bool { return names(page, t.Label) })
		if i < 0 {
			s.Type, s.Name = "generic", pageTitle(page)
			if s.Name == "" {
				s.Name = fmt.Sprintf("Port %d", s.Port)
			}
			return s, true
		}
		t = types[i]
	}
	s.Name, s.Type, s.Path = t.Label, t.ID, t.Path
	if t.ProxyPath != "" {
		s.Path = t.ProxyPath
		if st, _ := m.check(ctx, s, &h); !st.Online || st.HTTPCode == http.StatusNotFound {
			s.Path = t.Path
		}
	}
	return s, true
}

// names ignores case and spaces: "FileBrowser Quantum" is a File Browser.
func names(page, app string) bool {
	plain := func(s string) string { return strings.ToLower(strings.ReplaceAll(s, " ", "")) }
	return strings.Contains(plain(page), plain(app))
}

var titleTag = regexp.MustCompile(`(?is)<title[^>]*>([^<]{1,60})<`)

// pageTitle is a page's own name, or "" when it has none that is short enough.
func pageTitle(page string) string {
	if m := titleTag.FindStringSubmatch(page); m != nil {
		return strings.Join(strings.Fields(html.UnescapeString(m[1])), " ")
	}
	return ""
}

// freeID returns an ID no service has yet: "sonarr", else "sonarr-pc", "sonarr-pc2"...
func freeID(d list, kind, host string) string {
	id := kind
	for n := 1; slices.ContainsFunc(d.Services, func(s Service) bool { return s.ID == id }); n++ {
		id = kind
		if idPattern.MatchString(host) {
			id += "-" + host
		}
		if n > 1 || id == kind {
			id += fmt.Sprint(n)
		}
	}
	return id
}
