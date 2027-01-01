package watched

import (
	"time"

	"github.com/lostb053/Argus100/agent/internal/health"
)

const (
	// settle is how long an item must look different before that is noted, which
	// takes two looks in a row: one lost packet is no history. A service that
	// counts as down has failed two checks already, so it is noted at once.
	settle = 45 * time.Second
	// mend is the same for trouble that is over and for an item that is gone.
	// Both may be back in a moment.
	mend = 10 * time.Minute
	// reword is how often another note is saved while the level stays the same.
	reword = time.Hour
)

// state is how an item was from some moment on. The zero value is that of an item
// nobody has heard of.
type state struct {
	Item
	watched bool
}

func (s state) bad() bool { return s.watched && s.Level >= health.Warn }

func (s state) like(o state) bool { return s.watched == o.watched && s.Level == o.Level }

// track follows one item: how it was saved last, and what has changed since.
type track struct {
	saved state
	at    int64 // of saved, in Unix seconds
	next  state
	since int64 // of next; 0 when nothing has changed
}

// look takes in how the item is now. It returns true when next has lasted long
// enough to be saved. What is certain already needs no waiting: since is when
// that began, otherwise 0.
func (t *track) look(cur state, since, now int64) bool {
	if cur == t.saved {
		t.since = 0
		return false
	}
	if t.since == 0 || !cur.like(t.next) {
		t.since = now
	}
	t.next = cur
	wait := settle
	switch {
	case cur.like(t.saved):
		if now-t.at < int64(reword.Seconds()) {
			return false
		}
		t.since = now
		return true
	case since > 0:
		t.since = max(since, t.at) // never before what was saved last
		return true
	case t.at == 0 && cur.Level == health.OK: // a new one, and it is well
		return true
	case !cur.watched, t.saved.bad() && cur.Level < t.saved.Level:
		wait = mend
	}
	return now-t.since >= int64(wait.Seconds())
}

// save makes next the saved state.
func (t *track) save() { t.saved, t.at, t.since = t.next, t.since, 0 }
