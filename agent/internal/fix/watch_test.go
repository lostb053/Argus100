package fix

import (
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/lostb053/Argus100/agent/internal/collect"
	"github.com/lostb053/Argus100/agent/internal/data"
)

func TestWhatWasWellIsRemembered(t *testing.T) {
	h := newHouse()
	f := h.fixer(t, true)
	synctest.Test(t, func(t *testing.T) {
		if err := f.Set("music", AutoOn); err != nil {
			t.Fatal(err)
		}
		wait(t, f, time.Minute)
		// The power goes, and it doesn't come back with the rest.
		again, err := New(f.db, f.machines, f.services, f.snaps, f.log)
		if err != nil || again.watched["music"] == nil || !again.watched["music"].armed {
			t.Fatalf("forgotten: %v", err)
		}
		h.mu.Lock()
		h.stopped["tunes"] = true
		h.mu.Unlock()
		h.status("music", false, true, time.Now())
		wait(t, again, time.Minute)
		if h.starts() != 0 {
			t.Error("it had no time to start on its own")
		}
		wait(t, again, 2*time.Minute)
		if h.starts() == 0 {
			t.Error("it was left down")
		}
	})
}

func TestPausedIsLeftAlone(t *testing.T) {
	h := newHouse()
	f := h.fixer(t, true)
	synctest.Test(t, func(t *testing.T) {
		if err := f.Set("music", AutoOn); err != nil {
			t.Fatal(err)
		}
		wait(t, f, time.Minute)
		paused := true
		f.Paused = func(id string) bool { return paused && id == "music" }
		h.mu.Lock()
		h.stopped["tunes"] = true
		h.mu.Unlock()
		h.status("music", false, true, time.Now())
		wait(t, f, 10*time.Minute)
		if h.starts() != 0 {
			t.Fatal("it was paused")
		}
		paused = false
		wait(t, f, 4*time.Minute)
		if h.starts() == 0 {
			t.Error("the pause is over")
		}
	})
}

func TestChoicesThatCantBeReadAreKept(t *testing.T) {
	h := newHouse()
	f := h.fixer(t, true)
	if err := f.db.SetSecret(f.db, data.SecretChoices, []byte("{broken")); err != nil {
		t.Fatal(err)
	}
	f.loadChoices()
	if err := f.Set("music", AutoOn); err == nil || f.Broken() == nil {
		t.Errorf("saved over them: %v", err)
	}
	if raw, err := f.db.Secret(f.db, data.SecretChoices); err != nil || string(raw) != "{broken" {
		t.Errorf("now %q, %v", raw, err)
	}
}

func TestTwoChangesAtOnce(t *testing.T) {
	h := newHouse()
	f := h.fixer(t, true)
	for range 20 {
		var both sync.WaitGroup
		both.Go(func() {
			if err := f.Set("music", AutoOn); err != nil {
				t.Error(err)
			}
		})
		both.Go(func() {
			if err := f.change("music", func(c *Choice) error { c.Kind, c.Name = collect.UnitDocker, "tunes"; return nil }); err != nil {
				t.Error(err)
			}
		})
		both.Wait()
		if c := f.chosen["music"]; !c.Auto || c.Name != "tunes" {
			t.Fatalf("one was lost: %+v", c)
		}
		f.mu.Lock()
		delete(f.chosen, "music")
		f.mu.Unlock()
	}
}
