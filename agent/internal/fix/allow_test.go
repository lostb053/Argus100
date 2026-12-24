package fix

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/lostb053/Argus100/agent/internal/collect"
	"github.com/lostb053/Argus100/agent/internal/elevated"
)

// guarded is a house where an administrator can be asked.
type guarded struct {
	*house
	answer error
	asked  []string
}

func (*guarded) CanAsk() bool { return true }

func (*guarded) Allow(_ context.Context, names []string) (string, error) {
	return `sc.exe sdset "` + strings.Join(names, " ") + `"`, nil
}

func (g *guarded) Let(_ context.Context, names []string) error {
	g.asked = append(g.asked, names...)
	if g.answer == nil {
		g.allow(4533)
	}
	return g.answer
}

func (g *guarded) TakeOver(_ context.Context, w collect.Way) error {
	g.asked = append(g.asked, "take over "+w.Name)
	if g.answer == nil {
		g.allow(7878)
	}
	return g.answer
}

func (g *guarded) allow(port int) {
	g.mu.Lock()
	defer g.mu.Unlock()
	w := g.ways[port]
	w.Denied = false
	g.ways[port] = w
}

func newGuarded(t *testing.T) (*guarded, *Fixer) {
	t.Helper()
	g := &guarded{house: newHouse()}
	g.snaps = nil // no container is behind music
	g.ways[4533] = collect.Way{Kind: collect.UnitWindows, Name: "Tunes", Denied: true}
	g.ways[7878] = collect.Way{Kind: collect.WayProgram, Name: "Films.exe", Port: 7878, Denied: true}
	f := g.fixer(t, false)
	f.machines[0].Starter = g
	if err := f.Switch(t.Context(), true); err != nil {
		t.Fatal(err)
	}
	return g, f
}

func TestAllow(t *testing.T) {
	g, f := newGuarded(t)
	c, err := f.Control(t.Context(), "music")
	if err != nil || c.Allow == nil || !c.Allow.Ask || c.TakeOver || len(c.Do) > 0 {
		t.Fatalf("got %+v, %v", c, err)
	}
	if l := f.List(); len(l.Allow) != 2 || !l.Allow[0].Ask || l.Allow[1].Ask {
		t.Errorf("got %+v", l.Allow)
	}
	g.answer = elevated.ErrDeclined
	if _, err := f.Allow(t.Context(), ""); !errors.Is(err, elevated.ErrDeclined) {
		t.Errorf("got %v", err)
	}
	g.answer = nil
	if text, err := f.Allow(t.Context(), "service:music"); err != nil || !strings.Contains(text, "Tunes") {
		t.Errorf("got %q, %v", text, err)
	}
	if !slices.Equal(g.asked, []string{"Tunes", "Tunes"}) {
		t.Errorf("asked for %q", g.asked)
	}
	if c, _ = f.Control(t.Context(), "music"); c.Allow != nil || !slices.Contains(c.Do, collect.DoRestart) {
		t.Errorf("got %+v", c)
	}
	for _, key := range []string{"", "service:music", "service:video", "service:nobody"} {
		if _, err := f.Allow(t.Context(), key); !errors.Is(err, ErrUnknown) {
			t.Errorf("%q: got %v", key, err)
		}
	}
	if err := f.Switch(t.Context(), false); err != nil {
		t.Fatal(err)
	}
	if _, err := f.Allow(t.Context(), ""); !errors.Is(err, ErrOff) {
		t.Errorf("got %v", err)
	}
}

func TestTakingOver(t *testing.T) {
	g, f := newGuarded(t)
	const key = "service:films"
	c, err := f.Control(t.Context(), "films")
	if err != nil || !c.TakeOver || c.Allow != nil || !strings.Contains(c.Note, "take it over") || c.ForPhones().TakeOver {
		t.Fatalf("got %+v, %v", c, err)
	}
	// A phone has nobody at the computer who could agree.
	if _, err := f.Do(t.Context(), key, takeOver, FromPhone); !errors.Is(err, ErrUnknown) {
		t.Errorf("got %v", err)
	}
	if _, err := f.Do(t.Context(), key, collect.DoStop, ""); err == nil {
		t.Error("it isn't the agent's to stop yet")
	}
	g.answer = elevated.ErrDeclined
	if _, err := f.Allow(t.Context(), key); !errors.Is(err, elevated.ErrDeclined) {
		t.Errorf("got %v", err)
	}
	g.answer = nil
	if text, err := f.Allow(t.Context(), key); err != nil || !strings.Contains(text, "answers again") {
		t.Errorf("got %q, %v", text, err)
	}
	if c, _ = f.Control(t.Context(), "films"); c.TakeOver || !slices.Contains(c.Do, collect.DoStop) {
		t.Errorf("got %+v", c)
	}
}

// What was allowed by hand counts at once, also while the service is down.
func TestAllowedByHand(t *testing.T) {
	g, f := newGuarded(t)
	g.set("music", false)
	g.units["Tunes"] = collect.Way{Kind: collect.UnitWindows, Name: "Tunes"}
	if text, err := f.Do(t.Context(), "service:music", collect.DoStop, ""); err != nil || text != "Music is stopped" {
		t.Errorf("got %q, %v", text, err)
	}
	if c, _ := f.Control(t.Context(), "music"); c.Allow != nil || !slices.Equal(c.Do, []string{collect.DoStart}) {
		t.Errorf("got %+v", c)
	}
}

func TestNobodyToAsk(t *testing.T) {
	h := newHouse()
	h.snaps = nil
	h.ways[4533] = collect.Way{Kind: collect.UnitWindows, Name: "Tunes", Denied: true}
	f := h.fixer(t, true)
	if _, err := f.Allow(t.Context(), ""); err == nil {
		t.Error("nobody was asked")
	}
	if l := f.List(); slices.ContainsFunc(l.Allow, func(a Allow) bool { return a.Ask }) {
		t.Errorf("got %+v", l.Allow)
	}
}
