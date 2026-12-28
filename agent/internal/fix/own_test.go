package fix

import (
	"context"
	"errors"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/lostb053/Argus100/agent/internal/collect"
)

// shed is a house where scripts can be run. heals is what they do.
type shed struct {
	*house
	ran   []string
	out   string
	err   error
	helps bool
}

func (s *shed) Script(_ context.Context, script string) (string, error) {
	s.mu.Lock()
	s.ran = append(s.ran, script)
	s.mu.Unlock()
	if s.helps {
		s.status("music", true, false, time.Time{})
		s.set("music", true)
	}
	return s.out, s.err
}

func (s *shed) runs() int { s.mu.Lock(); defer s.mu.Unlock(); return len(s.ran) }

func newShed(t *testing.T) (*shed, *Fixer) {
	t.Helper()
	s := &shed{house: newHouse(), out: "secret\n"}
	f := s.fixer(t, true)
	for i := range f.machines {
		f.machines[i].Starter = s
	}
	return s, f
}

func (s *shed) goesDown() {
	s.set("music", false)
	s.status("music", false, true, time.Now().Add(-time.Minute))
}

func TestOwnFixesAreKept(t *testing.T) {
	s, f := newShed(t)
	for _, c := range []struct {
		id   string
		o    Own
		want string
	}{
		{"music", Own{Script: "x"}, "name"}, {"music", Own{Name: "Clear"}, "should run"}, {"nobody", Own{Name: "Clear", Script: "x"}, "not found"},
		{"board", Own{Name: "Clear", Script: "x"}, "can't run a script"},
	} {
		if err := f.PutOwn(c.id, c.o); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s %+v: got %v", c.id, c.o, err)
		}
	}
	if err := f.Set("music", AutoFix); !errors.Is(err, errNoFix) {
		t.Errorf("got %v", err)
	}
	if err := errors.Join(f.PutOwn("music", Own{Name: " Clear ", Script: "a\r\nb\n", Host: "moon"}), f.Set("music", AutoFix)); err != nil {
		t.Fatal(err)
	}
	// Saying how it runs keeps the fix, also after the agent started again.
	if err := f.Choose(t.Context(), "music", Choice{Kind: collect.UnitDocker, Name: "tunes"}); err != nil {
		t.Fatal(err)
	}
	again, err := New(f.db, f.machines, s, s.latest, f.log)
	if err != nil {
		t.Fatal(err)
	}
	host := f.chosen["music"].Machine
	if c := again.chosen["music"]; c.Fix == nil || *c.Fix != (Own{Name: "Clear", Script: "a\nb", Host: host}) || !c.AutoFix || c.Auto || c.Name != "tunes" {
		t.Errorf("got %+v, %+v", c, c.Fix)
	}
	// Only one of both is ever on.
	if err := f.Set("music", AutoOn); err != nil {
		t.Fatal(err)
	}
	if c := f.chosen["music"]; !c.Auto || c.AutoFix || c.Fix == nil {
		t.Errorf("got %+v", c)
	}
	if err := f.Set("music", AutoFix); err != nil {
		t.Fatal(err)
	}
	if c := f.chosen["music"]; c.Auto || !c.AutoFix {
		t.Errorf("got %+v", c)
	}
	if err := f.Choose(t.Context(), "music", Choice{Auto: true}); err != nil {
		t.Fatal(err)
	}
	if c := f.chosen["music"]; !c.Auto || c.AutoFix {
		t.Errorf("got %+v", c)
	}
	// Without its fix, nothing is done by itself.
	if err := errors.Join(f.Set("music", AutoFix), f.DeleteOwn("music")); err != nil {
		t.Fatal(err)
	}
	if c, ok := f.chosen["music"]; ok {
		t.Errorf("got %+v", c)
	}
}

func TestOwnFixesRun(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, f := newShed(t)
		if _, err := f.Do(t.Context(), "service:music", DoFix, ""); !errors.Is(err, errNoFix) {
			t.Errorf("got %v", err)
		}
		if err := f.PutOwn("music", Own{Name: "Clear", Script: "x"}); err != nil {
			t.Fatal(err)
		}
		s.goesDown()
		s.helps = true
		text, err := f.Do(t.Context(), "service:music", DoFix, FromPhone)
		if err != nil || !strings.HasPrefix(text, "Clear is done after ") || !strings.HasSuffix(text, " is well") || s.runs() != 1 {
			t.Errorf("got %q, %v", text, err)
		}
		if c, _ := f.Control(t.Context(), "music"); c.Ran == nil || !c.Ran.Well || c.Ran.Output != "secret\n" || c.ForPhones().Ran != nil {
			t.Errorf("got %+v", c.Ran)
		}
		// It ran well, but that didn't help.
		s.helps = false
		s.goesDown()
		if _, err := f.Do(t.Context(), "service:music", DoFix, ""); err == nil || !strings.Contains(err.Error(), "still isn't well") {
			t.Errorf("got %v", err)
		}
		s.err = collect.ErrScript
		if _, err := f.Do(t.Context(), "service:music", DoFix, FromPhone); err == nil || strings.Contains(err.Error(), "secret") {
			t.Errorf("a phone gets %v", err)
		}
		// It stays on the machine that it was written for.
		c := f.chosen["music"]
		moved := *c.Fix
		moved.Host = "moon"
		c.Fix = &moved
		f.chosen["music"] = c
		if _, err := f.Do(t.Context(), "service:music", DoFix, ""); err == nil || !strings.Contains(err.Error(), "written for moon") || s.runs() != 3 {
			t.Errorf("ran %d times, %v", s.runs(), err)
		}
		if err := f.Switch(t.Context(), false); err != nil {
			t.Fatal(err)
		}
		if _, err := f.Do(t.Context(), "service:music", DoFix, ""); !errors.Is(err, ErrOff) {
			t.Errorf("got %v", err)
		}
		var n int
		if err := f.db.QueryRow(`SELECT COUNT(*) FROM events WHERE text LIKE '%secret%'`).Scan(&n); err != nil || n != 0 {
			t.Errorf("%d events tell what was printed, %v", n, err)
		}
	})
}

func TestOwnFixesByThemselves(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s, f := newShed(t)
		if err := errors.Join(f.PutOwn("music", Own{Name: "Clear", Script: "x"}), f.Set("music", AutoFix)); err != nil {
			t.Fatal(err)
		}
		s.status("music", true, false, time.Time{})
		wait(t, f, time.Minute)
		// There is one try, so a service that is only just missing has to wait.
		s.set("music", false)
		s.status("music", false, false, time.Now())
		wait(t, f, time.Minute)
		if s.runs() != 0 {
			t.Fatal("it doesn't count as down yet")
		}
		s.goesDown()
		s.helps = true
		wait(t, f, time.Minute)
		if s.runs() != 1 || s.starts() != 0 {
			t.Fatalf("ran %d times, started %d times", s.runs(), s.starts())
		}
		if c, _ := f.Control(t.Context(), "music"); c.GaveUp || !c.AutoFix || c.Auto {
			t.Errorf("got %+v", c)
		}

		// One that doesn't help is run once, however long that lasts.
		wait(t, f, 11*time.Minute)
		s.helps = false
		s.goesDown()
		wait(t, f, time.Hour)
		if s.runs() != 2 || s.starts() != 0 {
			t.Fatalf("ran %d times, started %d times", s.runs(), s.starts())
		}
		if c, _ := f.Control(t.Context(), "music"); !c.GaveUp {
			t.Error("it has given up")
		}
		var n int
		if err := f.db.QueryRow(`SELECT COUNT(*) FROM events WHERE text LIKE '%leaves it alone'`).Scan(&n); err != nil || n != 1 {
			t.Errorf("said so %d times, %v", n, err)
		}

		// A script that says it failed, but helped.
		s.status("music", true, false, time.Time{})
		wait(t, f, 11*time.Minute)
		s.helps, s.err = true, collect.ErrScript
		s.goesDown()
		wait(t, f, 5*time.Minute)
		if c, _ := f.Control(t.Context(), "music"); c.GaveUp || s.runs() != 3 {
			t.Errorf("ran %d times: %+v", s.runs(), c)
		}
		// Down again right after that, it is left alone.
		s.goesDown()
		wait(t, f, 5*time.Minute)
		if c, _ := f.Control(t.Context(), "music"); !c.GaveUp || s.runs() != 3 {
			t.Errorf("ran %d times: %+v", s.runs(), c)
		}
	})
}
