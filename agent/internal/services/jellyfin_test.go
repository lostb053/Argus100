package services

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Jellyfin 12 only takes a token in the Authorization header, unless its
// legacy option is on.
func TestJellyfinKey(t *testing.T) {
	created := false
	mux := http.NewServeMux()
	mux.HandleFunc("POST /Users/AuthenticateByName", func(w http.ResponseWriter, r *http.Request) {
		if b, _ := io.ReadAll(r.Body); !strings.Contains(string(b), `"Pw":"secret"`) || !strings.Contains(r.Header.Get("Authorization"), `DeviceId="`) {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = io.WriteString(w, `{"AccessToken":"session"}`)
	})
	mux.HandleFunc("/Auth/Keys", func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Header.Get("Authorization") != `MediaBrowser Token="session"`:
			w.WriteHeader(http.StatusUnauthorized)
		case r.Method == http.MethodPost:
			created = r.URL.Query().Get("app") == "Argus"
			w.WriteHeader(http.StatusNoContent)
		case created:
			_, _ = io.WriteString(w, `{"Items":[{"AppName":"Other","AccessToken":"no"},{"AppName":"Argus","AccessToken":"thekey"}]}`)
		default:
			_, _ = io.WriteString(w, `{"Items":[]}`)
		}
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	for pass, want := range map[string]string{"secret": "thekey", "wrong": ""} {
		f := &fetcher{ctx: t.Context(), base: srv.URL, user: "me", pass: pass, client: srv.Client()}
		if got, err := f.fetch("jellyfin"); err != nil || got != want {
			t.Errorf("password %q: %q, %v", pass, got, err)
		}
	}
}
