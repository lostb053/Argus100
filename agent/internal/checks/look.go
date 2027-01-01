package checks

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net/http"
	"path"
	"regexp"
	"slices"
	"time"

	"github.com/lostb053/Argus100/agent/internal/collect"
	"github.com/lostb053/Argus100/agent/internal/health"
	"github.com/lostb053/Argus100/agent/internal/services"
	"github.com/lostb053/Argus100/agent/internal/watched"
)

const (
	// knockEvery is how often an address is asked for that was fine, and
	// againAfter how soon when it was not.
	knockEvery = 10 * time.Minute
	againAfter = time.Minute
	// patience is how long something may be out of reach before that is worth a
	// look: it may just be the connection.
	patience = 30 * time.Minute
	// lookTimeout is for a folder with a great many files.
	lookTimeout = 2 * time.Minute
)

// finding is what one look says.
type finding struct {
	level health.Level
	note  string
	next  time.Duration // when to look again
	// lost means there was nothing to see. That is only worth a look if it lasts.
	lost bool
	// doubt means it takes a second look to be sure.
	doubt bool
}

// state is how a check is doing.
type state struct {
	level health.Level
	note  string
	at    time.Time // of the last look
	next  time.Time
	busy  bool

	odd   int       // how many looks in a row were not fine
	since time.Time // the first of them
}

// remembered is the state after a start. A backup that can't be late yet is left
// alone, so that its drive can stay asleep.
func remembered(c Check, now time.Time) *state {
	if c.Newest != nil {
		if f := c.judgeFile(c.Newest, nil, now); f.level == health.OK {
			return &state{level: f.level, note: f.note, next: now.Add(f.next)}
		}
	}
	return &state{note: "not checked yet"}
}

// settle takes in what a look found.
func (s *state) settle(f finding, now time.Time) {
	s.at, s.next = now, now.Add(f.next)
	if f.level == health.OK {
		s.odd = 0
	} else if s.odd++; s.odd == 1 {
		s.since = now
	}
	if f.doubt && s.odd < 2 {
		return
	}
	if f.lost && now.Sub(s.since) < patience {
		f.level = health.Unknown
	}
	s.level, s.note = f.level, f.note
}

// Run looks whenever a check is due, until ctx is cancelled.
func (w *Checker) Run(ctx context.Context) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		for _, c := range w.due() {
			// A drive that doesn't answer must not hold up the others.
			go w.look(ctx, c)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// due returns the checks to do now, and marks them as busy.
func (w *Checker) due() []Check {
	w.mu.Lock()
	defer w.mu.Unlock()
	now := w.now()
	var out []Check
	for _, c := range w.checks {
		if s := w.states[c.ID]; !s.busy && !now.Before(s.next) {
			s.busy = true
			out = append(out, c)
		}
	}
	return out
}

// Look does one check now and returns when it is done.
func (w *Checker) Look(ctx context.Context, id string) error {
	w.mu.Lock()
	i := index(w.checks, id)
	if i < 0 {
		w.mu.Unlock()
		return ErrNotFound
	}
	c := w.checks[i]
	w.mu.Unlock()
	w.look(ctx, c)
	return nil
}

func (w *Checker) look(ctx context.Context, c Check) {
	var f finding
	var newest *collect.File
	switch c.Kind {
	case watched.KindLogin:
		r, err := knock(ctx, c.URL)
		f = c.judgeReply(r, err, w.now())
	case watched.KindBackup:
		newest, f = w.lookInto(ctx, c)
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	s, i := w.states[c.ID], index(w.checks, c.ID)
	if i < 0 {
		return // deleted meanwhile
	}
	s.busy = false
	if ctx.Err() != nil || w.checks[i] != c { // shutting down, or changed meanwhile
		return
	}
	was := s.level
	s.settle(f, w.now())
	if s.level != was {
		w.log.Info("check changed", "check", c.Name, "level", s.level, "note", s.note)
	}
	next := w.checks[i]
	if newest != nil && (c.Newest == nil || *newest != *c.Newest) {
		next.Newest = newest
	}
	if newest != nil && c.whole(newest, w.now()) && (c.Whole == nil || *newest != *c.Whole) {
		next.Whole = newest
	}
	if next == w.checks[i] {
		return
	}
	list := slices.Clone(w.checks)
	list[i] = next
	if err := w.save(list); err != nil {
		w.log.Error("saving a check", "err", err)
	}
}

// lookInto looks into the folder of a backup.
func (w *Checker) lookInto(ctx context.Context, c Check) (*collect.File, finding) {
	dir := w.folders(c.Host)
	if dir == nil {
		return nil, finding{level: health.Unknown, note: "can't be checked: the agent doesn't read " + c.Host + " itself", next: knockEvery}
	}
	ctx, cancel := context.WithTimeout(ctx, lookTimeout)
	defer cancel()
	newest, err := dir.Newest(ctx, c.Path, c.enough(w.now()))
	return newest, c.judgeFile(newest, err, w.now())
}

// judgeReply says what an answer means for an address that has to ask for a login.
func (c Check) judgeReply(r reply, err error, now time.Time) finding {
	bad := finding{level: health.Warn, next: againAfter, doubt: true}
	var cert *tls.CertificateVerificationError
	switch {
	case errors.Is(err, errBots):
		bad.level, bad.note, bad.next = health.Unknown, "can't be checked: "+err.Error(), knockEvery
	case errors.As(err, &cert):
		bad.note = "has a certificate that " + services.Distrust(cert)
	case err != nil:
		bad.note, bad.lost = "is out of reach: "+short(err), true
	case r.by == "" && r.code/100 == 2:
		bad.level, bad.note = health.Crit, "is open to everyone, without a login"
	case r.by == "" && r.code == http.StatusForbidden:
		// A login may be behind it, or an address that is blocked, or a mistake.
		bad.level, bad.note, bad.next = health.Unknown, "refuses visitors (HTTP 403), so it can't be told whether it asks for a login", knockEvery
	case r.by == "":
		bad.note, bad.lost = fmt.Sprintf("is out of reach: HTTP %d", r.code), true
	case r.by != c.By:
		bad.note = "is behind another login than before: " + r.by
	case r.cert != nil && runsOut(r.cert, now):
		bad.note, bad.next, bad.doubt = "has a certificate that runs out in "+span(r.cert.NotAfter.Sub(now)), knockEvery, false
	default:
		return finding{level: health.OK, note: "behind a login", next: knockEvery}
	}
	return bad
}

// runsOut reports whether a certificate should have been replaced by now: those
// that renew themselves do so with about a third of their time left.
func runsOut(c *x509.Certificate, now time.Time) bool {
	return c.NotAfter.Sub(now) < min(14*24*time.Hour, c.NotAfter.Sub(c.NotBefore)/6)
}

func (c Check) period() time.Duration { return time.Duration(c.Hours) * time.Hour }

// late is the age from which a backup has a successor that didn't come. Some
// start later on some days, or take longer.
func (c Check) late() time.Duration {
	return c.period() + min(max(c.period()/4, time.Hour), 4*24*time.Hour)
}

// enough is when a file must be from to show that the backup works.
func (c Check) enough(now time.Time) time.Time { return now.Add(-c.period() / 2) }

// judgeFile says what the newest file, or the reason for not finding one, means
// for a backup.
func (c Check) judgeFile(f *collect.File, err error, now time.Time) finding {
	if f == nil {
		return c.judgeNothing(err)
	}
	age := max(now.Sub(f.Modified), 0)
	late := finding{level: health.Warn, note: "has not changed for " + span(age), next: min(max(c.period()/24, 10*time.Minute), 24*time.Hour)}
	switch {
	case age <= c.late() && settled(f, now) && c.cutShort(f):
		return finding{level: health.Warn, note: fmt.Sprintf("is much smaller than before: %s instead of %s. If that is right, save the check again",
			bytes(f.Size), bytes(c.Whole.Size)), next: 10 * time.Minute}
	case age <= c.late() && !settled(f, now):
		return finding{level: health.OK, note: "up to date", next: stillGrows}
	case age <= c.late():
		return finding{level: health.OK, note: "up to date", next: max(c.late()-age, 10*time.Minute)}
	case err != nil:
		return c.judgeNothing(err)
	case age > c.late()+c.period(): // the one after that didn't come either
		late.level = health.Crit
	}
	return late
}

// stillGrows is how long a file must be left alone to count as finished.
const stillGrows = 10 * time.Minute

func settled(f *collect.File, now time.Time) bool { return now.Sub(f.Modified) >= stillGrows }

// cutShort reports whether a backup is much smaller than the last whole one of
// the same kind. A folder may hold several kinds, such as full ones and changes.
func (c Check) cutShort(f *collect.File) bool {
	return c.Whole != nil && f.Size > 0 && f.Size < c.Whole.Size/4 && kind(f.Name) == kind(c.Whole.Name)
}

func (c Check) whole(f *collect.File, now time.Time) bool {
	switch {
	case f.Size == 0 || !settled(f, now) || c.cutShort(f):
		return false
	case c.Whole == nil || kind(f.Name) == kind(c.Whole.Name):
		return true
	}
	return f.Size > c.Whole.Size // the big ones are those that matter
}

var digits = regexp.MustCompile(`[0-9]+`)

// kind is what the names of backups of one kind have in common: all but the date
// or the number.
func kind(name string) string { return digits.ReplaceAllString(path.Base(name), "0") }

func bytes(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	v, i := float64(n)/unit, 0
	for ; v >= unit && i < 3; i++ {
		v /= unit
	}
	return fmt.Sprintf("%.1f %cB", v, "KMGT"[i])
}

func (c Check) judgeNothing(err error) finding {
	f := finding{level: health.Warn, note: "is empty", next: 10 * time.Minute}
	if err == nil {
		return f
	}
	f.note, f.lost = "is out of reach: "+err.Error(), true
	switch collect.FailureKind(err) {
	case collect.FailOther, collect.FailCommand:
	default: // the machine is out of reach, and has an item of its own
		f.level, f.note = health.Unknown, "is out of reach like its machine"
	}
	return f
}

// span is a time in words, in whole days from the first one on.
func span(d time.Duration) string {
	n, unit := int(d/(24*time.Hour)), "day"
	if n < 1 {
		n, unit = int(d/time.Hour), "hour"
	}
	switch n {
	case 0:
		return "less than an hour"
	case 1:
		return "1 " + unit
	}
	return fmt.Sprintf("%d %ss", n, unit)
}
