package api

import (
	"net/http"
	"testing"
	"time"

	"github.com/lostb053/Argus100/agent/internal/config"
)

func TestSetup(t *testing.T) {
	restarts := 0
	var put MachineChange
	h := opened(t, staticSource{}, Logs{}, Services{Setup: Setup{
		State: func() (State, error) { return State{}, nil },
		Put:   func(m MachineChange) error { put = m; return nil },
		Delete: func(name string) error {
			if name != "server" {
				return config.ErrNoHost
			}
			return nil
		},
		SetNetwork: func(bool, []string) error { return nil },
		Restart:    func() { restarts++ },
	}}, "1", time.Unix(0, 0))
	for _, r := range [][2]string{{"GET", "/v1/setup"}, {"PUT", "/v1/setup/network"}, {"PUT", "/v1/setup/autostart"}, {"PUT", "/v1/machines/a"}, {"DELETE", "/v1/machines/server"}, {"POST", "/v1/machines/probe"}} {
		if c := call(h, r[0], r[1], "{}", other, token).Code; c != http.StatusForbidden {
			t.Errorf("%s %s from another machine = %d", r[0], r[1], c)
		}
	}
	if c := call(h, "PUT", "/v1/machines/server", `{"name":"x","mode":"ssh","key":"K"}`, here, token).Code; c != http.StatusOK || put.Name != "server" || put.Key != "K" || restarts != 1 {
		t.Errorf("put = %d %+v, %d restarts", c, put, restarts)
	}
	if c := call(h, "DELETE", "/v1/machines/typo", "", here, token).Code; c != http.StatusNotFound || restarts != 1 {
		t.Errorf("deleting an unknown machine = %d, %d restarts", c, restarts)
	}
}
