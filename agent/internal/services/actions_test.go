package services

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestActions(t *testing.T) {
	s, m, _ := openTest(t)
	got, answer, code := "", "{}", http.StatusOK
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && r.URL.RawQuery == "" {
			return // only whether it is there
		}
		b, _ := io.ReadAll(r.Body)
		user, pass, _ := r.BasicAuth()
		got = strings.TrimSpace(r.Method + " " + r.URL.String() + " " + string(b) + " " + r.Header.Get("X-Api-Key") + r.Header.Get("X-Statistarr") + user + pass)
		w.WriteHeader(code)
		_, _ = io.WriteString(w, answer)
	})
	for _, c := range []struct{ kind, action, key, answer, asks, says string }{
		{"sonarr", "rss", key32, "{}", `POST /api/v3/command {"name":"RssSync"} ` + key32, "RSS sync has started"},
		{"prowlarr", "test", key32, "[]", "POST /api/v1/indexer/testall {} " + key32, "The indexers were tested"},
		{"sabnzbd", "pause", "abc", `{"status":true}`, "GET /api?output=json&mode=pause&apikey=abc", "Downloads are paused"},
		{"sabnzbd", "pause", "abc", `{"status":false,"error":"API Key Incorrect"}`, "GET /api?output=json&mode=pause&apikey=abc", "!SABnzbd refused: API Key Incorrect"},
		{"adguard", "pause", "me:you", "", `POST /control/protection {"enabled":false,"duration":600000} meyou`, "Paused for 10 minutes"},
		{"statistarr", "sync", "", `{"started":false}`, "POST /api/sync {} sync", "A sync is running already"},
		{"aria2", "pause", "s", "{}", `POST / {"id":"argus","jsonrpc":"2.0","method":"aria2.pauseAll","params":["token:s"]}`, "Everything is paused"},
		{"radarr", "rss", "", "", "", "!this needs the service's API key"},
		{"radarr", "dance", key32, "", "", "!this service can't do that"},
	} {
		v, _ := serve(t, s, c.kind, "", h)
		v.APIKey = c.key
		must(t, s.PutService(v, false))
		got, answer = "", c.answer
		says, err := m.Do(t.Context(), v.ID, c.action)
		if err != nil {
			says = "!" + err.Error()
		}
		if got != c.asks || says != c.says {
			t.Errorf("%s %s:\nasked %s\nwant  %s\nsays %q", c.kind, c.action, got, c.asks, says)
		}
	}
	v, _ := serve(t, s, "sonarr", "", h)
	v.APIKey = key32
	must(t, s.PutService(v, false))
	for status, want := range map[int]string{401: "refused the key", 500: "HTTP 500"} {
		code = status
		if _, err := m.Do(t.Context(), v.ID, "rss"); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%d: got %v", status, err)
		}
	}
	for kind, list := range actions {
		seen := map[string]bool{}
		for _, a := range list {
			if a.ID == "" || a.Label == "" || a.done == "" && a.read == nil || seen[a.ID] {
				t.Errorf("%s: %+v", kind, a)
			}
			seen[a.ID] = true
		}
	}
	if len(Actions("generic")) != 0 || NeedsKey("aria2") || !NeedsKey("sonarr") {
		t.Error("actions are not what they were")
	}
}
