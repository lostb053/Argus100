package fix

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/lostb053/Argus100/agent/internal/collect"
	"github.com/lostb053/Argus100/agent/internal/eyes"
	"github.com/lostb053/Argus100/agent/internal/services"
)

const (
	// tick is how often to look at the services that start again by themselves.
	// That only compares what the monitor knows already.
	tick = 5 * time.Second
	// settle is how long to wait once something is down, so that it is really
	// gone before it is started again.
	settle = 10 * time.Second
	// maxTries is how often it is started before that is given up. They count
	// until it has been well for wellFor.
	maxTries = 3
	wellFor  = 10 * time.Minute
	// updateFor is how long to let an updater work before looking again.
	updateFor = 30 * time.Second
)

// watched is how it goes with a service that starts again by itself.
type watched struct {
	// armed means that it was well since the agent runs, and nobody stopped it.
	armed bool
	// handled is when someone last did something about it. What was seen before
	// that counts no longer.
	handled time.Time
	well    time.Time // since when it is, or zero
	next    time.Time // not before that
	tries   int
	gaveUp  bool
	trying  bool
}

// watch starts what went down.
func (f *Fixer) watch(ctx context.Context) {
	f.mu.Lock()
	some := false
	for _, c := range f.chosen {
		some = some || c.Auto
	}
	on := f.on && some
	f.mu.Unlock()
	if !on {
		return
	}
	list := f.services.Now().Services
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, s := range list {
		if !f.chosen[s.ID].Auto || s.Status == nil {
			continue
		}
		w := f.watched[s.ID]
		if w == nil {
			w = &watched{}
			f.watched[s.ID] = w
		}
		if w.see(*s.Status, f.now()) && !f.busy["service:"+s.ID] {
			w.trying = true
			go f.again(ctx, s.ID, s.Name, w)
		}
	}
}

// see takes in how a service is doing, and reports whether it is time to start
// it again.
func (w *watched) see(st services.Status, now time.Time) bool {
	if st.CheckedAt.Before(w.handled) || w.trying {
		return false
	}
	if st.Online {
		if w.well.IsZero() {
			w.well = now
		}
		if now.Sub(w.well) >= wellFor {
			w.tries = 0
		}
		w.armed, w.gaveUp = true, false
		return false
	}
	w.well = time.Time{}
	return w.armed && !w.gaveUp && !now.Before(w.next) && now.Sub(st.FailedAt) >= settle
}

// again starts a service once more.
func (f *Fixer) again(ctx context.Context, id, name string, w *watched) {
	key := "service:" + id
	wait, tried, well := time.Duration(0), false, false
	if ready, later := f.gone(ctx, id, key); !ready {
		wait = later
	} else if w.tries < maxTries {
		_, err := f.Fix(ctx, key, ByItself)
		switch {
		case errors.Is(err, collect.ErrUpdating):
			wait = updateFor
		case errors.Is(err, ErrOff), errors.Is(err, ErrUnknown), ctx.Err() != nil:
			wait = time.Minute
		default:
			tried, well = true, err == nil
		}
	} else {
		tried = true // that was all, and it is down once more
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	w.trying, w.next = false, f.now().Add(wait)
	if !tried {
		return
	}
	w.tries++
	w.next = f.now().Add(time.Duration(w.tries) * time.Minute)
	if well || w.tries < maxTries {
		return
	}
	w.gaveUp, w.tries = true, maxTries
	f.log.Warn("not starting it any more", "service", name)
	text := fmt.Sprintf("is still down after Argus started it %d times, so it leaves it alone", maxTries)
	if err := eyes.Add(f.db, eyes.Event{At: f.now().Unix(), Key: key, Kind: eyes.EventUnfixed, Name: name, Text: text}); err != nil {
		f.log.Error("remembering that", "err", err)
	}
}

// gone reports whether a service has stopped, or is down for long enough to
// restart it although it seems to run. A program that runs is left alone.
func (f *Fixer) gone(ctx context.Context, id, key string) (ready bool, later time.Duration) {
	snaps := f.snaps()
	f.mu.Lock()
	k, ok := f.way(key, snaps)
	f.mu.Unlock()
	m := f.machine(k.Machine)
	ctl := m.controller()
	if !ok || ctl == nil || k.Way.Denied || !m.inReach(snaps) {
		return false, time.Minute
	}
	rctx, cancel := context.WithTimeout(ctx, runsTimeout)
	defer cancel()
	runs, err := ctl.Runs(rctx, k.Way)
	if err != nil {
		return false, time.Minute
	}
	if !runs {
		return true, 0
	}
	if k.Way.Kind == collect.WayProgram {
		return false, time.Minute
	}
	for _, s := range f.services.Now().Services {
		if s.ID == id {
			return s.Status != nil && s.Status.Down, settle
		}
	}
	return false, time.Minute
}

// byHand notes that someone did something. Call it with f.mu held.
func (f *Fixer) byHand(j *job, err error) {
	for id, w := range f.watched {
		if "service:"+id == j.thing.key {
			*w = watched{armed: j.what != collect.DoStop && err == nil, handled: f.now(), trying: w.trying}
		}
	}
}
