// Package reliability logs every poll to SQLite and reports how often each
// route to a host breaks.
package reliability

import (
	"context"
	"sync"
	"time"

	"github.com/lostb053/Argus100/agent/internal/data"
)

const (
	// keep is how long polls stay in the log.
	keep       = 90 * 24 * time.Hour
	pruneEvery = 24 * time.Hour
	// cacheFor limits how often a report is worked out again.
	cacheFor = 20 * time.Second
)

// Poll is one logged poll.
type Poll struct {
	Host        string
	Source      string
	At          time.Time
	Took        time.Duration
	Kind        string // why it failed; empty when it succeeded
	Error       string
	Reconnected bool // the connection had been lost and was set up again
	// CPU and Memory are in percent, or nil.
	CPU, Memory *float64
	otherOK     bool // it failed while another route to the host worked
}

// Store is the reliability log.
type Store struct {
	db     *data.DB
	hosts  []string
	maxGap time.Duration
	now    func() time.Time

	mu       sync.Mutex
	pruned   time.Time
	cached   *Report
	cachedAt time.Time
}

// New returns the log kept in db. hosts are the names to report on, in order;
// interval is how often they are polled.
func New(db *data.DB, hosts []string, interval time.Duration) *Store {
	return &Store{db: db, hosts: hosts, maxGap: max(3*interval, 5*time.Minute), now: time.Now}
}

// Add logs one poll, and once a day removes those older than 90 days.
func (s *Store) Add(p Poll) error {
	if _, err := s.db.Exec(
		`INSERT INTO polls (host, source, at, took_ms, kind, error, reconnected, cpu, memory) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		p.Host, p.Source, p.At.UnixMilli(), p.Took.Milliseconds(), p.Kind, p.Error, p.Reconnected, p.CPU, p.Memory); err != nil {
		return err
	}
	now := s.now()
	s.mu.Lock()
	due := now.Sub(s.pruned) >= pruneEvery
	if due {
		s.pruned = now
	}
	s.mu.Unlock()
	if !due {
		return nil
	}
	_, err := s.db.Exec(`DELETE FROM polls WHERE at < ?`, now.Add(-keep).UnixMilli())
	return err
}

// Report works out the statistics of every host and route.
func (s *Store) Report(ctx context.Context) (*Report, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	if s.cached != nil && now.Sub(s.cachedAt) < cacheFor {
		return s.cached, nil
	}
	rep := &Report{GeneratedAt: now, Hosts: []HostReport{}}
	for _, h := range s.hosts {
		routes, err := s.hostRoutes(ctx, h, now)
		if err != nil {
			return nil, err
		}
		rep.Hosts = append(rep.Hosts, routes...)
	}
	s.cached, s.cachedAt = rep, now
	return rep, nil
}

// hostRoutes reads a host's polls of the longest window, one report per route.
func (s *Store) hostRoutes(ctx context.Context, host string, now time.Time) ([]HostReport, error) {
	longest := windows[len(windows)-1].length
	rows, err := s.db.QueryContext(ctx,
		`SELECT source, at, took_ms, kind, error, reconnected,
			kind <> '' AND EXISTS (SELECT 1 FROM polls o WHERE o.at = p.at AND o.host = p.host AND o.source <> p.source AND o.kind = '')
		FROM polls p WHERE host = ? AND at >= ? ORDER BY source DESC, at`,
		host, now.Add(-longest).UnixMilli())
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	var out []HostReport
	var cur *tally
	for rows.Next() {
		p := Poll{Host: host}
		var at, took int64
		if err := rows.Scan(&p.Source, &at, &took, &p.Kind, &p.Error, &p.Reconnected, &p.otherOK); err != nil {
			return nil, err
		}
		p.At, p.Took = time.UnixMilli(at), time.Duration(took)*time.Millisecond
		if cur == nil || cur.source != p.Source {
			if cur != nil {
				out = append(out, cur.report())
			}
			cur = newTally(host, p.Source, now, s.maxGap)
		}
		cur.add(p)
	}
	if cur != nil {
		out = append(out, cur.report())
	}
	return out, rows.Err()
}
