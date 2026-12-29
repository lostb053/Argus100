package access

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRelays(t *testing.T) {
	for name, want := range map[string]bool{
		"com.docker.backend.exe": true, "Com.Docker.Proxy.exe": true, "wslrelay.exe": true,
		"argus-window.exe": false, "chrome.exe": false, "docker.exe": false, "": false,
	} {
		if isRelay(name) != want {
			t.Errorf("%q: %v", name, !want)
		}
	}
}

// A container that comes with an address of this computer is not this computer.
func TestContainersAreNotHere(t *testing.T) {
	h := open(t, false)
	for _, inside := range []bool{false, true} {
		c := &conn{inside: inside}
		c.once.Do(func() {})
		r := request("127.0.0.1", token, false)
		r = r.WithContext(context.WithValue(r.Context(), connKey{}, c))
		l, v, err := h.ask(r)
		if v.Here == inside || !v.Private || (err == nil) == inside || l.Manage == inside {
			t.Errorf("inside %v: %+v, %+v, %v", inside, l, v, err)
		}
	}
}

// Runs for real on Windows, where the program at the other end is looked up.
func TestThisProgramIsHere(t *testing.T) {
	h := open(t, false)
	for _, network := range []string{"tcp4", "tcp6"} {
		addr := map[string]string{"tcp4": "127.0.0.1:0", "tcp6": "[::1]:0"}[network]
		l, err := (&net.ListenConfig{}).Listen(t.Context(), network, addr)
		if err != nil {
			t.Log(err) // no IPv6
			continue
		}
		var v Visit
		srv := httptest.NewUnstartedServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { v = h.Visit(r) }))
		_ = srv.Listener.Close()
		srv.Listener = l
		srv.Config.ConnContext = Connected
		srv.Start()
		resp, err := srv.Client().Get(srv.URL) //nolint:noctx // in a test
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		srv.Close()
		if !v.Here {
			t.Errorf("%s: %+v", network, v)
		}
	}
}
