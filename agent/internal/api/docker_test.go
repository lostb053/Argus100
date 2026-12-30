package api

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/lostb053/Argus100/agent/internal/services"
)

func TestDocker(t *testing.T) {
	on := false
	db, st := openStore(t)
	d := Docker{
		Hosts: func() []DockerHost { return []DockerHost{{Name: "server", On: on}} },
		Set: func(_ context.Context, host string, want bool) error {
			if host != "server" {
				return services.ErrNotFound
			}
			on = want
			return st.SetDocker(host, want)
		},
	}
	h := opened(t, staticSource{}, Logs{}, Services{Store: st, Access: keeper(t, db), Docker: d}, "1", time.Unix(0, 0))
	if c := call(h, "PUT", "/v1/docker/server", `{"on":true}`, other, token).Code; c != http.StatusForbidden || on {
		t.Errorf("from another machine = %d, on %v", c, on)
	}
	if c := call(h, "PUT", "/v1/docker/typo", `{"on":true}`, here, token).Code; c != http.StatusNotFound {
		t.Errorf("an unknown host = %d", c)
	}
	if r := call(h, "PUT", "/v1/docker/server", `{"on":true}`, here, token); r.Code != http.StatusOK || !strings.Contains(r.Body.String(), `"on":true`) {
		t.Errorf("switching on = %d %s", r.Code, r.Body)
	}
	if got := st.Docker(); len(got) != 1 || got[0] != "server" {
		t.Errorf("saved = %v", got)
	}
	if r := call(h, "PUT", "/v1/docker/server", `{"on":false}`, here, token); r.Code != http.StatusOK || len(st.Docker()) != 0 {
		t.Errorf("switching off = %d, saved %v", r.Code, st.Docker())
	}
}
