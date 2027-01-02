package services

import (
	"context"
	"fmt"
	"log/slog"
	"testing"
	"time"

	"github.com/lostb053/Argus100/agent/internal/data"
)

// withHistory returns a monitor whose services were checked every step for so
// long. Every seventh check failed.
func withHistory(tb testing.TB, services int, long, step time.Duration, now *time.Time) (*Monitor, []Service) {
	tb.Helper()
	db, err := data.Open(tb.TempDir())
	if err != nil {
		tb.Fatal(err)
	}
	tb.Cleanup(func() { _ = db.Close() })
	tx, err := db.Begin()
	if err != nil {
		tb.Fatal(err)
	}
	var list []Service
	for i := range services {
		s := Service{ID: fmt.Sprintf("service-%d", i)}
		list = append(list, s)
		for n := range int(long / step) {
			if _, err := tx.Exec(`INSERT INTO checks VALUES (?, ?, ?, 5)`, s.ID, now.Add(-time.Duration(n)*step).Unix(), n%7 != i); err != nil {
				tb.Fatal(err)
			}
		}
	}
	if err := tx.Commit(); err != nil {
		tb.Fatal(err)
	}
	return &Monitor{db: db, log: slog.New(slog.DiscardHandler), now: func() time.Time { return *now }}, list
}

// The uptimes are the same as when all checks are counted at once, before any
// day is summed up as well as after, and across midnight.
func TestUptimesAddUp(t *testing.T) {
	now := time.Date(2027, 1, 2, 21, 0, 0, 0, time.UTC)
	m, list := withHistory(t, 2, 35*day, 10*time.Minute, &now)
	same := func(what string, got *float64, id string, from int64) {
		t.Helper()
		var want float64
		must(t, m.db.QueryRow(`SELECT AVG(up) FROM checks WHERE service = ? AND at >= ?`, id, from).Scan(&want))
		if got == nil || *got != want {
			t.Errorf("%s at %v = %v, want %v", what, now, got, want)
		}
	}
	for round := range 40 {
		now = now.Add(17 * time.Minute)
		_, err := m.db.Exec(`INSERT INTO checks VALUES (?, ?, 0, 5)`, list[0].ID, now.Unix())
		must(t, err)
		if round > 2 && round != 12 { // the first one after midnight comes late
			must(t, m.sumUpDays(list, now))
		}
		m.uptime.stale()
		up, err := m.uptimes(context.Background(), list)
		must(t, err)
		for _, s := range list {
			same("day", up[s.ID].Day, s.ID, now.Add(-day).Unix()+1)
			same("week", up[s.ID].Week, s.ID, now.Add(-week).Truncate(day).Unix())
			same("month", up[s.ID].Month, s.ID, now.Add(-keepHistory).Truncate(day).Unix())
		}
	}
}

// A day that is over is never counted again, and days that an older agent
// checked in between are added.
func TestDaysAreSummedUpOnce(t *testing.T) {
	now := time.Date(2027, 1, 10, 12, 0, 0, 0, time.UTC)
	m, list := withHistory(t, 1, 5*day, time.Hour, &now)
	id := list[0].ID
	must(t, m.sumUpDays(list, now))
	days := func() (n, checks int) {
		must(t, m.db.QueryRow(`SELECT COUNT(*), SUM(checks) FROM check_days WHERE service = ?`, id).Scan(&n, &checks))
		return n, checks
	}
	if n, checks := days(); n != 5 || checks != 5*24-13 {
		t.Fatalf("%d days with %d checks", n, checks)
	}
	_, before := days()
	_, err := m.db.Exec(`DELETE FROM checks WHERE at < ?`, now.Truncate(day).Unix())
	must(t, err)
	now = now.Add(2 * day)
	for _, ago := range []time.Duration{day, day + time.Hour, time.Hour} {
		_, err := m.db.Exec(`INSERT INTO checks VALUES (?, ?, 1, 5)`, id, now.Add(-ago).Unix())
		must(t, err)
	}
	must(t, m.sumUpDays(list, now))
	if n, checks := days(); n != 7 || checks != before+13+2 {
		t.Errorf("%d days with %d checks, before %d", n, checks, before)
	}
	now = now.Add(40 * day)
	must(t, m.prune(now))
	var left int
	must(t, m.db.QueryRow(`SELECT COUNT(*) FROM check_days`).Scan(&left))
	if left != 0 {
		t.Errorf("%d old days are left", left)
	}
}

// An open window asks every few seconds. That must not read the history again.
func TestUptimesAreKeptBetweenChecks(t *testing.T) {
	now := time.Now()
	m, list := withHistory(t, 1, time.Hour, time.Minute, &now)
	ask := func() *Uptime {
		up, err := m.uptimes(context.Background(), list)
		must(t, err)
		return up[list[0].ID]
	}
	if u := ask(); u == nil || u.Buckets[buckets-1] == nil {
		t.Fatalf("uptime = %+v", u)
	}
	_, err := m.db.Exec(`DELETE FROM checks`)
	must(t, err)
	now = now.Add(5 * time.Second)
	if ask() == nil {
		t.Error("counted again without a new check")
	}
	m.uptime.stale()
	if u := ask(); u != nil {
		t.Errorf("not counted again after a check: %+v", u)
	}
}

func BenchmarkUptimes(b *testing.B) {
	now := time.Now()
	m, list := withHistory(b, 16, keepHistory, time.Minute, &now)
	ask := func() {
		if _, err := m.uptimes(context.Background(), list); err != nil {
			b.Fatal(err)
		}
	}
	if err := m.sumUpDays(list, now); err != nil {
		b.Fatal(err)
	}
	b.Run("after a check", func(b *testing.B) {
		for b.Loop() {
			m.uptime.stale()
			ask()
		}
	})
	b.Run("in between", func(b *testing.B) {
		for b.Loop() {
			ask()
		}
	})
}
