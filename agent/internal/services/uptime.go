package services

import (
	"context"
	"database/sql"
	"slices"
	"sync"
	"time"

	"github.com/lostb053/Argus100/agent/internal/health"
)

const (
	buckets = 24
	day     = 24 * time.Hour
	week    = 7 * day
)

// Uptime is the share of checks that succeeded, from 0 to 1. The fields match
// History.Summary in the Argus app; null means no data.
type Uptime struct {
	Day   *float64 `json:"day"`
	Week  *float64 `json:"week"`
	Month *float64 `json:"month"`
	// Buckets covers the last 24 hours, oldest first.
	Buckets []*float64 `json:"buckets"`
	// Levels say how good each of them is, so that everything shows the same colour.
	Levels []health.Level `json:"levels"`
}

// uptimeCache keeps the uptimes. An open window asks for them every few
// seconds, but they only change with a round of checks.
type uptimeCache struct {
	mu      sync.Mutex
	at      time.Time
	counted int                // the round that is in results
	results map[string]*Uptime // nil for one without any checks

	// round goes up with every round of checks. It has its own lock, so that a
	// round never waits for somebody who counts.
	roundMu sync.Mutex
	round   int

	summed int64 // the day before which all days are summed up; only for rounds
}

// tally is how many checks there were, and how many of them succeeded.
type tally struct{ n, up int64 }

func (t *tally) add(o tally) {
	t.n += o.n
	t.up += o.up
}

func (t tally) share() *float64 {
	if t.n == 0 {
		return nil
	}
	r := float64(t.up) / float64(t.n)
	return &r
}

// stale has the last day counted again when somebody asks next.
func (c *uptimeCache) stale() {
	c.roundMu.Lock()
	defer c.roundMu.Unlock()
	c.round++
}

func (c *uptimeCache) now() int {
	c.roundMu.Lock()
	defer c.roundMu.Unlock()
	return c.round
}

// knows reports whether all of these services have been counted.
func (c *uptimeCache) knows(list []Service) bool {
	return !slices.ContainsFunc(list, func(s Service) bool {
		_, ok := c.results[s.ID]
		return !ok
	})
}

// dayOf numbers the days since 1970, in UTC.
func dayOf(t time.Time) int64 { return t.Unix() / int64(day.Seconds()) }

// sumUpDays adds up the checks of every day that is over, once and for all. The
// first time, that is the whole history.
func (m *Monitor) sumUpDays(list []Service, now time.Time) error {
	today := dayOf(now)
	if m.uptime.summed == today {
		return nil
	}
	tx, err := m.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }() // does nothing after Commit
	for _, s := range list {
		from, _, _, err := readDays(context.Background(), tx, s.ID, now)
		if err != nil {
			return err
		}
		// Replaced are only days from a time when the clock was wrong.
		if _, err := tx.Exec(`INSERT OR REPLACE INTO check_days (service, day, checks, up)
			SELECT service, at / ?1, COUNT(*), SUM(up) FROM checks WHERE service = ?2 AND at >= ?3 * ?1 AND at < ?4 * ?1 GROUP BY 1, 2`,
			int64(day.Seconds()), s.ID, from, today); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	m.uptime.summed = today
	return nil
}

type rowQueryer interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// readDays adds up the sums of a service's days for the week and the month, and
// says which day is the first without one.
func readDays(ctx context.Context, q rowQueryer, id string, now time.Time) (from int64, inWeek, inMonth tally, err error) {
	err = q.QueryRowContext(ctx, `
		SELECT COALESCE(MAX(day) + 1, 0), COALESCE(SUM(checks), 0), COALESCE(SUM(up), 0),
			COALESCE(SUM(CASE WHEN day >= ?1 THEN checks END), 0), COALESCE(SUM(CASE WHEN day >= ?1 THEN up END), 0)
		FROM check_days WHERE service = ?2 AND day >= ?3 AND day < ?4`,
		dayOf(now.Add(-week)), id, dayOf(now.Add(-keepHistory)), dayOf(now)).Scan(&from, &inMonth.n, &inMonth.up, &inWeek.n, &inWeek.up)
	return from, inWeek, inMonth, err
}

// uptimes works out the uptime of every service that has been checked.
func (m *Monitor) uptimes(ctx context.Context, list []Service) (map[string]*Uptime, error) {
	c := &m.uptime
	c.mu.Lock()
	defer c.mu.Unlock()
	now, round := m.now(), c.now()
	// The hours move on without checks too. The clock may also have been set back.
	age := now.Sub(c.at)
	if c.results != nil && c.counted == round && age >= 0 && age < checkEvery && c.knows(list) {
		return c.results, nil
	}
	results := make(map[string]*Uptime, len(list))
	for _, s := range list {
		u, err := m.countUptime(ctx, s.ID, now)
		if err != nil {
			return nil, err
		}
		results[s.ID] = u
	}
	c.at, c.counted, c.results = now, round, results
	return results, nil
}

// countUptime works out the uptime of one service. The week and the month are
// whole days, as well as today. Checks are only read from the last 24 hours and
// from days that aren't summed up yet.
func (m *Monitor) countUptime(ctx context.Context, id string, now time.Time) (*Uptime, error) {
	from, inWeek, inMonth, err := readDays(ctx, m.db, id, now)
	if err != nil {
		return nil, err
	}
	const secs = int64(day / time.Second)
	since := max(from, dayOf(now.Add(-keepHistory))) * secs
	yesterday := now.Add(-day).Unix()
	// Bucket -1 is anything older than a day.
	rows, err := m.db.QueryContext(ctx, `
		SELECT CASE WHEN at > ?1 THEN MIN((at - ?1 - 1) / ?2, ?3) ELSE -1 END, COUNT(*), SUM(up),
			SUM(at >= ?4), SUM(up AND at >= ?4), SUM(at >= ?5), SUM(up AND at >= ?5)
		FROM checks WHERE service = ?6 AND at >= ?7 GROUP BY 1`,
		yesterday, secs/buckets, buckets-1, since, max(since, dayOf(now.Add(-week))*secs), id, min(since, yesterday+1))
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	u := &Uptime{Buckets: make([]*float64, buckets), Levels: make([]health.Level, buckets)}
	var lastDay tally
	for rows.Next() {
		var bucket int
		var all, month, week tally
		if err := rows.Scan(&bucket, &all.n, &all.up, &month.n, &month.up, &week.n, &week.up); err != nil {
			return nil, err
		}
		inMonth.add(month)
		inWeek.add(week)
		if bucket >= 0 {
			lastDay.add(all)
			u.Buckets[bucket] = all.share()
		}
	}
	for i, b := range u.Buckets {
		u.Levels[i] = health.ShareLevel(b)
	}
	u.Day, u.Week, u.Month = lastDay.share(), inWeek.share(), inMonth.share()
	if inMonth.n == 0 {
		return nil, rows.Err() // never checked
	}
	return u, rows.Err()
}
