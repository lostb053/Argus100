package watched

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"sync"
	"time"

	"github.com/lostb053/Argus100/agent/internal/collect"
	"github.com/lostb053/Argus100/agent/internal/data"
	"github.com/lostb053/Argus100/agent/internal/health"
	"github.com/lostb053/Argus100/agent/internal/services"
)

const (
	keepLog    = 90 * 24 * time.Hour
	pruneEvery = 24 * time.Hour
	// nap is how long the agent must have looked away for that to count as
	// time it knows nothing about.
	nap = 5 * time.Minute
	// gone is the level saved for an item that was not watched any more.
	gone = "gone"
)

// Scene is all there is to see at one moment.
type Scene struct {
	Snaps    []collect.Snapshot
	Services *services.List // or nil
	Checks   []Item
	About    map[string]services.About
	// Agent is its own version.
	Agent string
}

// Log remembers how every item was and what happened to it. It saves only what
// changes, for 90 days.
type Log struct {
	db  *data.DB
	now func() time.Time

	mu     sync.Mutex
	tracks map[string]*track // nil until loaded
	facts  map[string]fact
	since  int64 // the agent has looked all the time from then to until
	until  int64
	pruned time.Time
}

// NewLog returns the log kept in db.
func NewLog(db *data.DB) *Log { return &Log{db: db, now: time.Now} }

type write struct {
	query string
	args  []any
}

const saveEye = `INSERT OR REPLACE INTO eye_log (key, at, kind, name, host, level, note) VALUES (?, ?, ?, ?, ?, ?, ?)`

func saving(key string, t *track) write {
	level := t.saved.Level.String()
	if !t.saved.watched {
		level = gone
	}
	return write{saveEye, []any{key, t.at, t.saved.Kind, t.saved.Name, t.saved.Host, level, t.saved.Note}}
}

// Note compares the scene with how things were and saves what is new. Call it
// about once a minute, and when a service went down or came back.
func (l *Log) Note(ctx context.Context, s Scene) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.tracks == nil {
		if err := l.load(ctx); err != nil {
			return err
		}
	}
	now := l.now()
	writes := append(l.awake(now.Unix()), l.lookAt(s, now.Unix())...)
	more, err := l.happened(s, now)
	if err != nil {
		return err
	}
	writes = append(writes, more...)
	if now.Sub(l.pruned) >= pruneEvery {
		l.pruned = now
		writes = append(writes, prune(now.Add(-keepLog).Unix())...)
	}
	if err := l.save(ctx, writes); err != nil {
		l.tracks = nil // what is in memory is no longer what is saved
		return err
	}
	return nil
}

func (l *Log) save(ctx context.Context, writes []write) error {
	tx, err := l.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }() // does nothing after Commit
	for _, w := range writes {
		if _, err := tx.ExecContext(ctx, w.query, w.args...); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// awake notes that the agent is looking.
func (l *Log) awake(now int64) []write {
	if now-l.until > int64(nap.Seconds()) || now < l.until {
		l.since = now
		for _, t := range l.tracks {
			t.since = 0 // nobody knows how it went on
		}
	}
	l.until = now
	return []write{{`INSERT INTO awake (since, until) VALUES (?, ?) ON CONFLICT DO UPDATE SET until = excluded.until`, []any{l.since, now}}}
}

func (l *Log) lookAt(s Scene, now int64) []write {
	var writes []write
	look := func(key string, cur state, since int64) {
		t := l.tracks[key]
		if t == nil {
			t = &track{}
			l.tracks[key] = t
		}
		if t.look(cur, since, now) {
			t.save()
			writes = append(writes, saving(key, t))
		}
	}
	down := s.downSince(l.since)
	seen, silent := map[string]bool{}, map[string]bool{}
	for _, e := range Look(s.Snaps, s.Services, s.Checks) {
		seen[e.Key] = true
		if e.Kind == KindMachine && e.Level == health.Down {
			silent[e.Host] = true
		}
		// What is on a silent machine stays as it was; see Rewind.
		if e.Note != noNews {
			look(e.Key, state{e, true}, down[e.Key])
		}
	}
	for key, t := range l.tracks {
		if seen[key] || !t.saved.watched || silent[t.saved.Host] && onMachine(t.saved.Kind) {
			continue
		}
		cur := t.saved
		cur.watched, cur.Level, cur.Note = false, health.Unknown, ""
		look(key, cur, 0)
	}
	return writes
}

// downSince returns when each service that counts as down began to fail its
// checks, by the key of its item. Nobody knows what was before from.
func (s Scene) downSince(from int64) map[string]int64 {
	out := map[string]int64{}
	if s.Services == nil {
		return out
	}
	for _, v := range s.Services.Services {
		if v.Status != nil && v.Status.Down {
			out[serviceKey(v.ID)] = max(from, v.Status.FailedAt.Unix())
		}
	}
	return out
}

// onMachine reports whether a kind of thing is known through its machine only.
func onMachine(kind string) bool {
	return kind == KindDisk || kind == KindDrive || kind == KindContainer || kind == KindUnit
}

// happened looks for updates and restarts.
func (l *Log) happened(s Scene, now time.Time) ([]write, error) {
	var writes []write
	for _, t := range s.things(now) {
		was, known := l.facts[t.key]
		if known {
			if e, ok := t.event(was, now); ok {
				fixed, err := l.fixed(e)
				if err != nil {
					return nil, err
				}
				if !fixed {
					writes = append(writes, adding(e))
				}
			}
		}
		is, news := t.after(was)
		if known && !news {
			continue
		}
		l.facts[t.key] = is
		raw, err := json.Marshal(is)
		if err != nil {
			return nil, err
		}
		writes = append(writes, write{`INSERT OR REPLACE INTO facts (name, value) VALUES (?, ?)`, []any{t.key, string(raw)}})
	}
	return writes, nil
}

func adding(e Event) write {
	return write{`INSERT INTO events (at, key, kind, name, host, text) VALUES (?, ?, ?, ?, ?, ?)`, []any{e.At, e.Key, e.Kind, e.Name, e.Host, e.Text}}
}

// Add saves an event that the agent itself is the reason for. When that is a
// fix, the restart may have been noted a moment ago.
func Add(q data.Queryer, e Event) error {
	if e.Kind == EventFix {
		if _, err := q.Exec(`DELETE FROM events WHERE key = ? AND kind = ? AND at >= ?`, e.Key, EventRestart, e.At-int64(jitter.Seconds())); err != nil {
			return err
		}
	}
	w := adding(e)
	_, err := q.Exec(w.query, w.args...)
	return err
}

// fixed reports whether a restart is the one of a fix, which was noted already.
func (l *Log) fixed(e Event) (yes bool, err error) {
	if e.Kind != EventRestart {
		return false, nil
	}
	err = l.db.QueryRow(`SELECT EXISTS (SELECT 1 FROM events WHERE key = ? AND kind = ? AND at BETWEEN ?3 - 600 AND ?3 + 600)`, e.Key, EventFix, e.At).Scan(&yes)
	return yes, err
}

func prune(before int64) []write {
	return []write{
		// The last one before stays: it says how things were from then on.
		{`DELETE FROM eye_log WHERE at < (SELECT MAX(at) FROM eye_log n WHERE n.key = eye_log.key AND n.at <= ?)`, []any{before}},
		{`DELETE FROM eye_log WHERE level = '` + gone + `' AND at <= ?1 AND NOT EXISTS (SELECT 1 FROM eye_log n WHERE n.key = eye_log.key AND n.at > ?1)`, []any{before}},
		{`DELETE FROM events WHERE at < ?`, []any{before}},
		{`DELETE FROM awake WHERE until < ?`, []any{before}},
		{`DELETE FROM facts WHERE name LIKE '%:unit:%' AND name NOT IN (SELECT key FROM eye_log)`, nil},
	}
}

func (l *Log) load(ctx context.Context) error {
	tracks, facts := map[string]*track{}, map[string]fact{}
	// Without MAX, SQLite would take the other columns from any of the rows.
	err := each(ctx, l.db, `SELECT key, kind, name, host, level, note, MAX(at) FROM eye_log GROUP BY key`, nil, func(rows *sql.Rows) error {
		t, level := &track{}, ""
		if err := rows.Scan(&t.saved.Key, &t.saved.Kind, &t.saved.Name, &t.saved.Host, &level, &t.saved.Note, &t.at); err != nil {
			return err
		}
		tracks[t.saved.Key] = t
		return t.saved.setLevel(level)
	})
	if err != nil {
		return err
	}
	err = each(ctx, l.db, `SELECT name, value FROM facts`, nil, func(rows *sql.Rows) error {
		var name string
		var raw []byte
		var f fact
		if err := rows.Scan(&name, &raw); err != nil {
			return err
		}
		err := json.Unmarshal(raw, &f)
		facts[name] = f
		return err
	})
	if err != nil {
		return err
	}
	err = l.db.QueryRowContext(ctx, `SELECT since, until FROM awake ORDER BY since DESC LIMIT 1`).Scan(&l.since, &l.until)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	l.tracks, l.facts = tracks, facts
	return nil
}

// each calls f for every row of a query.
func each(ctx context.Context, db *data.DB, query string, args []any, f func(*sql.Rows) error) error {
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		if err := f(rows); err != nil {
			return err
		}
	}
	return rows.Err()
}

func (s *state) setLevel(level string) error {
	if s.watched = level != gone; !s.watched {
		return nil
	}
	return s.Level.UnmarshalText([]byte(level))
}
