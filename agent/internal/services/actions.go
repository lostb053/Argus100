package services

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
)

// Action is something that a service can be asked to do. They are the ones that
// the Argus app has.
type Action struct {
	ID    string `json:"id"`
	Label string `json:"label"`

	noKey  bool
	method string // GET if empty
	path   string
	body   string
	// done says how it went, if not in the same words each time.
	done string
	read func(answer []byte) (string, error)
}

// actionTimeout is for actions that try everything out, as testing indexers does.
const actionTimeout = 60 * time.Second

func arrDo(id, label, api, command string) Action {
	return Action{ID: id, Label: label, method: http.MethodPost, path: "/api/" + api + "/command", body: `{"name":"` + command + `"}`, done: label + " has started"}
}

func sabDo(id, label, done string) Action {
	return Action{ID: id, Label: label, path: "/api?output=json&mode=" + id, done: done, read: func(b []byte) (string, error) {
		var v struct {
			Status bool
			Error  string
		}
		if json.Unmarshal(b, &v) != nil || !v.Status {
			return "", fmt.Errorf("SABnzbd refused: %s", strings.TrimSpace(v.Error))
		}
		return done, nil
	}}
}

func adguardDo(id, label, body, done string) Action {
	return Action{ID: id, Label: label, method: http.MethodPost, path: "/control/protection", body: body, done: done}
}

func ariaDo(id, label, method, done string) Action {
	return Action{ID: id, Label: label, noKey: true, method: http.MethodPost, body: method, done: done}
}

var arrActions = []Action{arrDo("rss", "RSS sync", "v3", "RssSync")}

var actions = map[string][]Action{
	"sabnzbd": {sabDo("pause", "Pause downloads", "Downloads are paused"), sabDo("resume", "Resume downloads", "Downloads go on")},
	"adguard": {
		adguardDo("pause", "Pause 10 minutes", `{"enabled":false,"duration":600000}`, "Paused for 10 minutes"),
		adguardDo("on", "Protection on", `{"enabled":true}`, "Protection is on"),
		adguardDo("off", "Protection off", `{"enabled":false}`, "Protection is off"),
	},
	"sonarr": append([]Action{arrDo("missing", "Search missing episodes", "v3", "MissingEpisodeSearch"), arrDo("refresh", "Refresh all series", "v3", "RefreshSeries")}, arrActions...),
	"radarr": append([]Action{arrDo("missing", "Search missing movies", "v3", "MissingMoviesSearch"), arrDo("refresh", "Refresh all movies", "v3", "RefreshMovie")}, arrActions...),
	"prowlarr": {
		{ID: "test", Label: "Test all indexers", method: http.MethodPost, path: "/api/v1/indexer/testall", body: "{}", done: "The indexers were tested"},
		arrDo("sync", "Sync apps", "v1", "ApplicationIndexerSync"),
	},
	"statistarr": {{ID: "sync", Label: "Sync now", noKey: true, method: http.MethodPost, path: "/api/sync", body: "{}", read: func(b []byte) (string, error) {
		var v struct{ Started bool }
		if json.Unmarshal(b, &v) == nil && v.Started {
			return "Sync has started", nil
		}
		return "A sync is running already", nil
	}}},
	"aria2": {ariaDo("pause", "Pause all", "aria2.pauseAll", "Everything is paused"), ariaDo("resume", "Resume all", "aria2.unpauseAll", "Everything goes on")},
}

var errNoAction = errors.New("this service can't do that")

// Actions lists what a service of this type can be asked to do.
func Actions(kind string) []Action {
	if a, ok := actions[kind]; ok {
		return a
	}
	return []Action{}
}

// NeedsKey reports whether that takes the API key.
func NeedsKey(kind string) bool {
	return slices.ContainsFunc(actions[kind], func(a Action) bool { return !a.noKey })
}

// Do asks a service to do something, and says how that went.
func (m *Monitor) Do(ctx context.Context, id, action string) (string, error) {
	d := m.store.snapshot()
	i := slices.IndexFunc(d.Services, func(s Service) bool { return s.ID == id })
	if i < 0 {
		return "", ErrNotFound
	}
	s := d.Services[i]
	j := slices.IndexFunc(actions[s.Type], func(a Action) bool { return a.ID == action })
	if j < 0 {
		return "", errNoAction
	}
	a := actions[s.Type][j]
	if !a.noKey && !UsableKey(s.APIKey) {
		return "", errors.New("this needs the service's API key")
	}
	st, base := m.check(ctx, s, d.host(s.Host))
	if !st.Online {
		return "", fmt.Errorf("%s doesn't answer", s.Name)
	}
	ctx, cancel := context.WithTimeout(ctx, actionTimeout)
	defer cancel()
	answer, err := m.act(ctx, s, a, base)
	if err != nil {
		return "", err
	}
	if a.read != nil {
		return a.read(answer)
	}
	return a.done, nil
}

func (m *Monitor) act(ctx context.Context, s Service, a Action, base string) ([]byte, error) {
	target, body := base+a.path, a.body
	switch s.Type {
	case "sabnzbd":
		target += "&apikey=" + url.QueryEscape(s.APIKey)
	case "aria2":
		params := []string{}
		if UsableKey(s.APIKey) {
			params = append(params, "token:"+s.APIKey)
		}
		b, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": "argus", "method": a.body, "params": params})
		if err != nil {
			return nil, err
		}
		body = string(b)
	}
	req, err := http.NewRequestWithContext(ctx, a.method, target, bytes.NewReader([]byte(body)))
	if err != nil {
		return nil, errNoAction // the error would show the key
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	switch {
	case isArr(s.Type):
		req.Header.Set("X-Api-Key", s.APIKey)
	case s.Type == "adguard":
		if user, pass, ok := strings.Cut(s.APIKey, ":"); ok {
			req.SetBasicAuth(user, pass)
		}
	case s.Type == "statistarr":
		req.Header.Set("X-Statistarr", "sync")
	}
	client := *m.client
	client.Timeout = actionTimeout
	client.Transport = &http.Transport{DisableKeepAlives: true} // the monitor's gives up on slow answers
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%s didn't answer: %s", s.Name, shortError(err))
	}
	defer func() { _ = resp.Body.Close() }()
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxPage))
	switch {
	case resp.StatusCode == http.StatusUnauthorized, resp.StatusCode == http.StatusForbidden:
		return nil, fmt.Errorf("%s refused the key", s.Name)
	case resp.StatusCode/100 != 2:
		return nil, fmt.Errorf("%s refused (HTTP %d)", s.Name, resp.StatusCode)
	}
	return b, err
}
