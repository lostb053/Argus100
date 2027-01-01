package watched

import (
	"cmp"
	"context"
	"database/sql"
	"slices"
	"time"

	"github.com/lostb053/Argus100/agent/internal/health"
)

// MaxPeriod is how far back Rewind goes at most.
const MaxPeriod = 31 * 24 * time.Hour

// Steps is how many parts the whole period is drawn in.
const Steps = 144

const (
	// A note is left out when the next one came sooner than this part of the
	// whole period: nobody could tell on a slider.
	grain = 200
	// maxGone is how many items are listed that are not watched any more.
	maxGone = 40
	// maxEvents is how many events are listed, the latest ones.
	maxEvents = 500
)

// Rewind is the body of GET /v1/rewind: how everything was at any time from
// From to To.
type Rewind struct {
	From time.Time `json:"from"`
	To   time.Time `json:"to"`
	// Eyes has those watched now in their usual order, then the others.
	Eyes []Past `json:"eyes"`
	// Events is what happened, the oldest first.
	Events []Event `json:"events"`
	// Blind is when the agent wasn't running, so nothing is known.
	Blind []Span `json:"blind"`
	// Steps are equal parts of the whole period, for a picture of it.
	Steps []Step `json:"steps"`
}

// Step is one part of the period.
type Step struct {
	// Level is the worst there was in it, without warnings that were there most
	// of the time. It is unknown when the agent didn't look at all.
	Level health.Level `json:"level"`
	// Load is how busy the busiest machine was, in percent.
	Load *float64 `json:"load,omitempty"`
}

// Past is how one item was over time.
type Past struct {
	Key  string `json:"key"`
	Kind string `json:"kind"`
	Name string `json:"name"`
	Host string `json:"host,omitempty"`
	// Was has the oldest first. Before that, it was not watched.
	Was []Was `json:"was"`
}

// Was is how an item was from At until the next one.
type Was struct {
	At    int64        `json:"at"` // Unix seconds
	Level health.Level `json:"level"`
	Note  string       `json:"note,omitempty"`
	// Gone means it was not watched.
	Gone bool `json:"gone,omitempty"`
}

// Span is a time from From until To, in Unix seconds.
type Span struct {
	From int64 `json:"from"`
	To   int64 `json:"to"`
}

// Rewind returns how everything was over the last period. live is how it is
// now, which decides on the order.
func (l *Log) Rewind(ctx context.Context, period time.Duration, live []Item) (*Rewind, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	from := now.Add(-period)
	out := &Rewind{From: from, To: now, Events: []Event{}}
	pasts, err := l.pasts(ctx, from.Unix())
	if err != nil {
		return nil, err
	}
	if out.Blind, err = l.blind(ctx, from.Unix(), now.Unix()); err != nil {
		return nil, err
	}
	if out.Events, err = l.events(ctx, from.Unix()); err != nil {
		return nil, err
	}
	out.Events = arrangeEvents(append(append(out.Events, turns(pasts)...), naps(out.Blind, from.Unix(), now.Unix())...))
	hideSilent(pasts)
	out.Steps = steps(pasts, out.Blind, from.Unix(), now.Unix())
	for _, p := range pasts {
		p.Was = thin(p.Was, int64(period.Seconds())/grain)
	}
	out.Eyes = arrange(pasts, live)
	return out, nil
}

// turns lists what became bad, and what became good again.
func turns(pasts map[string]*Past) []Event {
	var out []Event
	for _, p := range pasts {
		was := p.Was[0].Level
		for _, w := range p.Was[1:] {
			e := Event{At: w.At, Key: p.Key, Level: w.Level, Name: p.Name, Host: p.Host, Text: w.Note}
			if p.Kind == KindMachine {
				e.Host = ""
			}
			switch {
			case w.Gone: // nobody asks any more
			case w.Level >= health.Warn && w.Level > was:
				e.Kind = EventWorse
				out = append(out, e)
			case w.Level == health.OK && was >= health.Warn:
				e.Kind = EventBetter
				out = append(out, e)
			}
			was = w.Level
		}
	}
	return out
}

// naps lists when the agent stopped looking and when it started again.
func naps(blind []Span, from, to int64) []Event {
	var out []Event
	for _, s := range blind {
		e := Event{Key: agentKey, Name: agentName}
		if s.From > from {
			e.At, e.Kind, e.Text = s.From, EventAsleep, "stopped looking"
			out = append(out, e)
		}
		if s.To < to && s.From > from {
			e.At, e.Kind, e.Text = s.To, EventAwake, "is back"
			out = append(out, e)
		}
	}
	return out
}

func arrangeEvents(events []Event) []Event {
	slices.SortStableFunc(events, func(a, b Event) int { return cmp.Or(cmp.Compare(a.At, b.At), cmp.Compare(a.Key, b.Key)) })
	return events[max(0, len(events)-maxEvents):]
}

// steps works out the worst level in each part of the period.
func steps(pasts map[string]*Past, blind []Span, from, to int64) []Step {
	out := make([]Step, Steps)
	at := func(t int64) float64 { return float64(t-from) / float64(to-from) * Steps }
	for i := range out {
		if !slices.ContainsFunc(blind, func(s Span) bool { return at(s.From) <= float64(i) && at(s.To) >= float64(i+1) }) {
			out[i].Level = health.OK
		}
	}
	for _, p := range pasts {
		var warned int64
		for i, w := range p.Was {
			if w.Level == health.Warn {
				warned += p.until(i, to) - w.At
			}
		}
		for i, w := range p.Was {
			if w.Level < health.Warn || w.Level == health.Warn && warned > (to-from)/2 {
				continue
			}
			end := at(p.until(i, to))
			for n := int(at(w.At)); n < Steps && float64(n) < end; n++ {
				if out[n].Level != health.Unknown {
					out[n].Level = max(out[n].Level, w.Level)
				}
			}
		}
	}
	return out
}

// until is when what came i-th was over.
func (p *Past) until(i int, now int64) int64 {
	if i+1 < len(p.Was) {
		return p.Was[i+1].At
	}
	return now
}

func (l *Log) pasts(ctx context.Context, from int64) (map[string]*Past, error) {
	out := map[string]*Past{}
	add := func(at int64, s state) {
		p := out[s.Key]
		if p == nil {
			p = &Past{}
			out[s.Key] = p
		}
		p.Key, p.Kind, p.Name, p.Host = s.Key, s.Kind, s.Name, s.Host // what it is called now
		p.Was = append(p.Was, Was{At: max(at, from), Level: s.Level, Note: s.Note, Gone: !s.watched})
	}
	// What is from before starts with the last thing noted until then.
	err := each(ctx, l.db, `SELECT key, at, kind, name, host, level, note FROM eye_log e
		WHERE at > ?1 OR at = (SELECT MAX(at) FROM eye_log WHERE key = e.key AND at <= ?1) ORDER BY key, at`,
		[]any{from}, func(rows *sql.Rows) error {
			var at int64
			var level string
			var s state
			if err := rows.Scan(&s.Key, &at, &s.Kind, &s.Name, &s.Host, &level, &s.Note); err != nil {
				return err
			}
			if err := s.setLevel(level); err != nil {
				return err
			}
			add(at, s)
			return nil
		})
	if err != nil {
		return nil, err
	}
	for _, t := range l.tracks {
		if t.since > 0 { // seen, but not saved yet
			add(t.since, t.next)
		}
	}
	for key, p := range out {
		if !slices.ContainsFunc(p.Was, func(w Was) bool { return !w.Gone }) {
			delete(out, key)
		}
	}
	return out, nil
}

// hideSilent makes everything unknown that is on a machine while that does not report.
func hideSilent(pasts map[string]*Past) {
	silent := map[string][]Span{}
	for _, p := range pasts {
		if p.Kind != KindMachine {
			continue
		}
		for i, w := range p.Was {
			if w.Level != health.Down {
				continue
			}
			s := Span{From: w.At}
			if i+1 < len(p.Was) {
				s.To = p.Was[i+1].At
			}
			silent[p.Host] = append(silent[p.Host], s)
		}
	}
	for _, p := range pasts {
		if onMachine(p.Kind) {
			for _, s := range silent[p.Host] {
				p.Was = hide(p.Was, s)
			}
		}
	}
}

// hide makes was unknown during s, which goes on when it has no end.
func hide(was []Was, s Span) []Was {
	var out []Was
	last := Was{Gone: true}
	i := 0
	for ; i < len(was) && was[i].At <= s.From; i++ {
		last = was[i]
		out = append(out, last)
	}
	if !last.Gone {
		out = append(out, Was{At: s.From, Note: noNews})
	}
	if s.To == 0 {
		return out
	}
	for ; i < len(was) && was[i].At <= s.To; i++ {
		last = was[i]
	}
	last.At = s.To
	return append(append(out, last), was[i:]...)
}

// thin leaves out what makes no difference: states that lasted no time at all,
// and notes that were soon followed by another one.
func thin(was []Was, apart int64) []Was {
	out := was[:0:0]
	for _, w := range was {
		n := len(out)
		if n > 0 && out[n-1].At == w.At {
			out = out[:n-1]
			n--
		}
		if n > 0 && out[n-1].Level == w.Level && out[n-1].Gone == w.Gone && (out[n-1].Note == w.Note || w.At-out[n-1].At < apart) {
			out[n-1].Note = w.Note
			continue
		}
		if n > 0 || !w.Gone {
			out = append(out, w)
		}
	}
	return out
}

// arrange puts the items that are watched now in their usual order.
func arrange(pasts map[string]*Past, live []Item) []Past {
	out := make([]Past, 0, len(pasts))
	for _, e := range live {
		if p := pasts[e.Key]; p != nil {
			out = append(out, *p)
			delete(pasts, e.Key)
		}
	}
	var rest []Past
	for _, p := range pasts {
		rest = append(rest, *p)
	}
	slices.SortFunc(rest, func(a, b Past) int {
		return cmp.Or(cmp.Compare(b.Was[len(b.Was)-1].At, a.Was[len(a.Was)-1].At), cmp.Compare(a.Key, b.Key))
	})
	return append(out, rest[:min(len(rest), maxGone)]...)
}

func (l *Log) events(ctx context.Context, from int64) ([]Event, error) {
	out := []Event{}
	err := each(ctx, l.db, `SELECT at, key, kind, name, host, text FROM events WHERE at >= ? ORDER BY at DESC, id DESC LIMIT ?`,
		[]any{from, maxEvents}, func(rows *sql.Rows) error {
			var e Event
			err := rows.Scan(&e.At, &e.Key, &e.Kind, &e.Name, &e.Host, &e.Text)
			out = append(out, e)
			return err
		})
	slices.Reverse(out)
	return out, err
}

// blind lists the time between from and to in which the agent didn't look.
func (l *Log) blind(ctx context.Context, from, to int64) ([]Span, error) {
	out := []Span{}
	last := from
	err := each(ctx, l.db, `SELECT since, until FROM awake WHERE until > ? ORDER BY since`, []any{from}, func(rows *sql.Rows) error {
		var s Span
		if err := rows.Scan(&s.From, &s.To); err != nil {
			return err
		}
		if s.From > last {
			out = append(out, Span{last, s.From})
		}
		last = max(last, s.To)
		return nil
	})
	if to-last > int64(nap.Seconds()) {
		out = append(out, Span{last, to})
	}
	return out, err
}
