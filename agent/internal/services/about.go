package services

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"
)

// How often a service is asked what it says about itself: also whenever it comes
// back, but seldom when it refuses the key.
const (
	askEvery     = 10 * time.Minute
	refusedEvery = 6 * time.Hour
)

// About is what a service says about itself.
type About struct {
	Version string
	// Started is zero for one that doesn't say.
	Started time.Time

	next time.Time // when to ask again
	key  string    // the key it was asked with
}

// aboutPaths is where each type tells its version, with no more than its key.
var aboutPaths = map[string]string{
	"sonarr":      "/api/v3/system/status",
	"radarr":      "/api/v3/system/status",
	"prowlarr":    "/api/v1/system/status",
	"sabnzbd":     "/api?mode=version&output=json",
	"jellyfin":    "/System/Info/Public",
	"adguard":     "/control/status",
	"navidrome":   "/rest/ping.view?v=1.16.1&c=argus-agent&f=json", // also without a login
	"vaultwarden": "/api/version",
}

// About returns what each service says about itself, by ID.
func (m *Monitor) About() map[string]About {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make(map[string]About, len(m.about))
	for id, a := range m.about {
		if a.Version != "" {
			out[id] = a
		}
	}
	return out
}

// askAbout asks a service that answered at base, if that is due.
func (m *Monitor) askAbout(ctx context.Context, s Service, base string) {
	path, ok := aboutPaths[s.Type]
	if !ok || needsKey(s.Type) && !UsableKey(s.APIKey) {
		return
	}
	m.mu.RLock()
	last, back := m.about[s.ID], m.status[s.ID].failures > 0
	m.mu.RUnlock()
	now := m.now()
	if !back && now.Before(last.next) && s.APIKey == last.key {
		return
	}
	a, code := m.readAbout(ctx, s, base+path)
	if a.Version == "" {
		a = last // it may just not be ready yet
	}
	a.next, a.key = now.Add(askEvery), s.APIKey
	if code == http.StatusUnauthorized || code == http.StatusForbidden {
		a.next = now.Add(refusedEvery)
	}
	m.mu.Lock()
	m.about[s.ID] = a
	m.mu.Unlock()
}

func isArr(kind string) bool    { return kind == "sonarr" || kind == "radarr" || kind == "prowlarr" }
func needsKey(kind string) bool { return isArr(kind) || kind == "adguard" }

func (m *Monitor) readAbout(ctx context.Context, s Service, url string) (about About, code int) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return About{}, 0
	}
	if user, pass, ok := strings.Cut(s.APIKey, ":"); ok && s.Type == "adguard" {
		req.SetBasicAuth(user, pass)
	} else if isArr(s.Type) {
		req.Header.Set("X-Api-Key", s.APIKey)
	}
	resp, err := m.client.Do(req)
	if err != nil {
		return About{}, 0
	}
	defer func() { _ = resp.Body.Close() }()
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxPage))
	if err != nil || resp.StatusCode != http.StatusOK {
		return About{}, resp.StatusCode
	}
	return parseAbout(b), resp.StatusCode
}

func parseAbout(b []byte) About {
	var v struct {
		Version   string    `json:"version"`
		StartTime time.Time `json:"startTime"`
		Subsonic  struct {
			ServerVersion string `json:"serverVersion"`
		} `json:"subsonic-response"`
	}
	if json.Unmarshal(b, &v.Version) == nil { // Vaultwarden says no more than that
		return About{Version: v.Version}
	}
	if json.Unmarshal(b, &v) != nil {
		return About{}
	}
	if v.Version == "" {
		// Navidrome adds what it was built from.
		v.Version, _, _ = strings.Cut(v.Subsonic.ServerVersion, " ")
	}
	return About{Version: strings.TrimPrefix(v.Version, "v"), Started: v.StartTime}
}
