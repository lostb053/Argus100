package api

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/lostb053/Argus100/agent/internal/update"
)

func TestUpdate(t *testing.T) {
	restarts, installErr := 0, error(nil)
	h := Handler(staticSource{}, Logs{}, Services{Updates: Updates{
		Check: func(context.Context) (update.Release, error) {
			return update.Release{Latest: "2.0.0", Newer: true}, nil
		},
		Install: func(context.Context) (string, error) { return "2.0.0", installErr },
		Restart: func() { restarts++ },
	}}, token, "1.0.0", time.Unix(0, 0))

	for _, method := range []string{"GET", "POST"} {
		if c := call(h, method, "/v1/update", "", other, token).Code; c != http.StatusForbidden {
			t.Errorf("%s from another computer: %d", method, c)
		}
		if c := call(h, method, "/v1/update", "", here, "wrong").Code; c != http.StatusUnauthorized {
			t.Errorf("%s without the token: %d", method, c)
		}
	}
	if r := call(h, "GET", "/v1/update", "", here, token); r.Code != http.StatusOK || !strings.Contains(r.Body.String(), `"newer":true`) {
		t.Errorf("check: %d %s", r.Code, r.Body)
	}
	installErr = errors.New("damaged")
	if c := call(h, "POST", "/v1/update", "", here, token).Code; c != http.StatusBadGateway || restarts != 0 {
		t.Errorf("a failed update: %d, %d restarts", c, restarts)
	}
	installErr = nil
	if c := call(h, "POST", "/v1/update", "", here, token).Code; c != http.StatusOK || restarts != 1 {
		t.Errorf("an update: %d, %d restarts", c, restarts)
	}
}
