package collect

import (
	"testing"
)

// This machine answers the scripts as well, even without systemd or sudo.
func TestWaysHere(t *testing.T) {
	out, err := sh(t.Context(), linuxWaysScript)
	if err != nil {
		t.Fatal(err)
	}
	f, err := parseLinuxFacts(out)
	if err != nil || f.uid == "" || f.users["1"] == "" {
		t.Errorf("got %v, %+v", err, f)
	}
	l := &Local{}
	if ports, services, err := l.Ways(t.Context(), []Served{{Port: 1}}, []string{"cron.service"}); err != nil || len(ports) != 0 || services["cron.service"].Name == "" {
		t.Errorf("got %+v, %+v, %v", ports, services, err)
	}
	if err := l.Start(t.Context(), Way{Kind: UnitSystemd, Name: "no-such-service-here.service"}); err == nil {
		t.Error("something was started")
	}
}
