package api

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/lostb053/Argus100/agent/internal/drivereader"
)

func TestDriveReader(t *testing.T) {
	on, declined := false, false
	d := DriveReader{
		State: func() drivereader.State { return drivereader.State{Useful: true, On: on} },
		Set: func(want bool) error {
			if declined {
				return drivereader.ErrDeclined
			}
			on = want
			return nil
		},
	}
	h := Handler(staticSource{}, Logs{}, Services{Drives: d}, token, "1", time.Unix(0, 0))
	const path = "/v1/drive-reader"
	if c := call(h, "PUT", path, `{"on":true}`, other, token).Code; c != http.StatusForbidden || on {
		t.Errorf("from another machine = %d, on %v", c, on)
	}
	if c := call(h, "PUT", path, `{"on":true}`, here, "").Code; c != http.StatusUnauthorized || on {
		t.Errorf("without the token = %d, on %v", c, on)
	}
	if r := call(h, "PUT", path, `{"on":true}`, here, token); r.Code != http.StatusOK || !strings.Contains(r.Body.String(), `"on":true`) {
		t.Errorf("switching on = %d %s", r.Code, r.Body)
	}
	declined = true
	if r := call(h, "PUT", path, `{"on":false}`, here, token); r.Code != http.StatusBadGateway || !strings.Contains(r.Body.String(), "declined") || !on {
		t.Errorf("declined = %d %s", r.Code, r.Body)
	}
}
