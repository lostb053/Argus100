package reliability

import (
	"context"
	"testing"
	"time"
)

func TestHistory(t *testing.T) {
	s := newStore(t, t0)
	put := func(ago time.Duration, cpu float64, failed bool) {
		p := Poll{Host: "server", Source: "ssh", At: t0.Add(-ago), CPU: &cpu, Memory: &cpu}
		if failed {
			p.Kind, p.CPU, p.Memory = "timeout", nil, nil
		}
		if err := s.Add(p); err != nil {
			t.Fatal(err)
		}
	}
	put(25*time.Hour, 99, false) // too old
	put(2*time.Hour, 10, false)
	put(2*time.Hour-time.Minute, 20, false) // the same step
	put(time.Hour, 0, true)
	put(time.Minute, 50, false)
	h, err := s.History(context.Background(), 24*time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	p := h.Hosts[0].Points
	if h.StepSec != 600 || len(p) != 2 || p[0].CPU != 15 || p[1].Memory != 50 || p[1].At > t0.Unix() || p[0].At < h.From.Unix() {
		t.Errorf("history %+v", h)
	}
}
