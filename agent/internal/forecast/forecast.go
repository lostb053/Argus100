// Package forecast sees trouble coming: a disk that will soon be full, and a drive
// that loses more and more sectors.
package forecast

import (
	"context"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/lostb053/Argus100/agent/internal/collect"
	"github.com/lostb053/Argus100/agent/internal/data"
	"github.com/lostb053/Argus100/agent/internal/health"
)

const (
	keep       = 40 * 24 * time.Hour
	pruneEvery = 24 * time.Hour
	day        = 24 * time.Hour

	// A forecast looks back this many days, and needs so many of them.
	lookBack = 14
	minSteps = 4
	// One further ahead than this many days is no more than a guess.
	inSight = 30.0
	// A disk that grew every hour for so long is taken to go on like that, if
	// it is then full within a day.
	spurt = 6
	// That is over, such as when files have been moved, once it takes less than
	// this share of its pace for so long.
	slack     = 0.25
	calmAfter = 15 * time.Minute
	// Once a disk was close enough to full to be a problem, it takes this many
	// days until it is none, so the warning doesn't come and go.
	settled = 1.5 * health.SoonDays
	// Sectors that were lost longer ago than this are old news.
	lately = 30 * day
)

// Keeper notes once an hour how full every disk is, and how many sectors every
// drive has lost when that changes.
type Keeper struct {
	db  *data.DB
	log *slog.Logger
	now func() time.Time

	mu         sync.Mutex
	pruned     time.Time
	complained time.Time
	hours      map[string]int64   // when a disk or drive was last looked at
	full       map[string]float64 // in how many days a disk is full, where that is in sight
	surge      map[string]surge   // what fills up right now
	recent     map[string]recent
	newly      map[string]int64 // how many sectors a drive lost lately
}

// surge is a disk that fills up right now: in so many days, by so much an hour.
type surge struct{ days, pace float64 }

// recent is how full a disk was a few minutes ago, and whether it has kept its
// pace since.
type recent struct {
	at   time.Time
	used uint64
	calm bool
}

// New returns a keeper that remembers in db.
func New(db *data.DB, log *slog.Logger) *Keeper {
	return &Keeper{db: db, log: log, now: time.Now, hours: map[string]int64{}, full: map[string]float64{}, surge: map[string]surge{}, recent: map[string]recent{}, newly: map[string]int64{}}
}

func diskKey(host string, d collect.Disk) string { return host + "\x00" + d.Mount }

// driveKey follows a drive with a serial number wherever it is plugged in.
func driveKey(host string, d collect.Drive) string {
	if d.ID != "" {
		return d.ID
	}
	return host + "/" + d.Device + "/" + d.Model
}

// size is what a disk can hold. Some of the total may be kept for the system.
func size(d collect.Disk) uint64 {
	if d.Free > 0 {
		return d.Used + d.Free
	}
	return d.Total
}

// Look saves what is new in the snapshots, and adds to them what is coming. It
// copies what it changes. Call it at least once an hour.
func (k *Keeper) Look(snaps []collect.Snapshot) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if err := k.note(context.Background(), snaps); err != nil && k.now().Sub(k.complained) > time.Hour {
		k.complained = k.now()
		k.log.Error("noting how disks fill up", "err", err)
	}
	k.annotate(snaps)
}

func (k *Keeper) note(ctx context.Context, snaps []collect.Snapshot) error {
	now := k.now()
	hour := now.Truncate(time.Hour).Unix()
	for _, s := range snaps {
		if !s.OK {
			continue
		}
		for _, d := range s.Disks {
			key := diskKey(s.Name, d)
			k.watch(key, d.Used, now)
			if k.hours[key] == hour {
				continue
			}
			if _, err := k.db.ExecContext(ctx, `INSERT OR IGNORE INTO disk_use (host, mount, at, used, size) VALUES (?, ?, ?, ?, ?)`,
				s.Name, d.Mount, hour, int64(d.Used), int64(size(d))); err != nil { //nolint:gosec // no disk is that big
				return err
			}
			if err := k.forecast(ctx, key, s.Name, d, now); err != nil {
				return err
			}
			k.hours[key] = hour
		}
		for _, d := range s.Drives {
			key := driveKey(s.Name, d)
			if k.hours[key] == hour || d.Passed == nil || d.Asleep {
				continue
			}
			if err := k.noteDrive(ctx, key, d.Reallocated, now); err != nil {
				return err
			}
			k.hours[key] = hour
		}
	}
	if now.Sub(k.pruned) < pruneEvery {
		return nil
	}
	k.pruned = now
	_, err := k.db.ExecContext(ctx, `DELETE FROM disk_use WHERE at < ?`, now.Add(-keep).Unix())
	return err
}

// watch sees within minutes when a disk stops filling up. The hours show that
// only later.
func (k *Keeper) watch(key string, used uint64, now time.Time) {
	r, ok := k.recent[key]
	since := now.Sub(r.at)
	switch {
	case !ok || since > 2*time.Hour: // or nobody looked
		k.recent[key] = recent{at: now, used: used}
	case since >= calmAfter:
		grew := float64(used) - float64(r.used)
		k.recent[key] = recent{now, used, grew < slack*k.surge[key].pace*since.Hours()}
	}
}

// soon says in how many days a disk will be full, if that is in sight.
func (k *Keeper) soon(key string) (float64, bool) {
	days, ok := k.full[key]
	if s, now := k.surge[key]; now && !k.recent[key].calm && (!ok || s.days < days) {
		return s.days, true
	}
	return days, ok
}

func (k *Keeper) noteDrive(ctx context.Context, key string, bad int64, now time.Time) error {
	if _, err := k.db.ExecContext(ctx, `INSERT INTO drive_wear (drive, at, bad)
		SELECT ?1, ?2, ?3 WHERE ?3 IS NOT (SELECT bad FROM drive_wear WHERE drive = ?1 ORDER BY at DESC LIMIT 1)
		ON CONFLICT DO UPDATE SET bad = excluded.bad`, key, now.Unix(), bad); err != nil {
		return err
	}
	// What it was a while ago, or when the drive was first seen.
	var before int64
	if err := k.db.QueryRowContext(ctx, `SELECT bad FROM drive_wear WHERE drive = ?1 AND at = COALESCE(
		(SELECT MAX(at) FROM drive_wear WHERE drive = ?1 AND at <= ?2), (SELECT MIN(at) FROM drive_wear WHERE drive = ?1))`,
		key, now.Add(-lately).Unix()).Scan(&before); err != nil {
		return err
	}
	k.newly[key] = max(0, bad-before)
	return nil
}

func (k *Keeper) annotate(snaps []collect.Snapshot) {
	for i := range snaps {
		s := &snaps[i]
		copied := false
		for j, d := range s.Disks {
			if days, ok := k.soon(diskKey(s.Name, d)); ok {
				if !copied {
					s.Disks, copied = slices.Clone(s.Disks), true
				}
				s.Disks[j].FullInDays = &days
			}
		}
		copied = false
		for j, d := range s.Drives {
			if n := k.newly[driveKey(s.Name, d)]; n > 0 {
				if !copied {
					s.Drives, copied = slices.Clone(s.Drives), true
				}
				s.Drives[j].NewlyBad = n
			}
		}
	}
}

type use struct{ at, used int64 }

// forecast works out when a disk will be full.
func (k *Keeper) forecast(ctx context.Context, key, host string, d collect.Disk, now time.Time) error {
	size := float64(size(d))
	// Another size is another disk, or one that was made bigger.
	rows, err := k.db.QueryContext(ctx, `SELECT at, used FROM disk_use WHERE host = ? AND mount = ? AND at > ? AND size BETWEEN ? AND ? ORDER BY at`,
		host, d.Mount, now.Add(-(lookBack+1)*day).Unix(), size*0.98, size*1.02)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	var past []use
	for rows.Next() {
		var u use
		if err := rows.Scan(&u.at, &u.used); err != nil {
			return err
		}
		past = append(past, u)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if s, ok := surging(past, size); ok {
		k.surge[key] = s
	} else {
		delete(k.surge, key)
	}
	if days, ok := steady(past, size, now); ok && days <= inSight {
		before, had := k.full[key]
		k.full[key] = steadied(before, had, days)
	} else {
		delete(k.full, key)
	}
	return nil
}

// steadied keeps a warning up until the disk is clearly out of danger.
func steadied(before float64, had bool, days float64) float64 {
	if had && before <= health.SoonDays && days <= settled {
		return min(days, health.SoonDays)
	}
	return days
}

// steady looks at what each day added for good. Files that come and go, as when
// something is unpacked, don't count: a day is judged by the least that was in use.
func steady(past []use, size float64, now time.Time) (float64, bool) {
	type least struct {
		ago  int64
		used float64
	}
	var daily []least // the oldest first
	for _, u := range past {
		ago := (now.Unix() - u.at) / int64(day.Seconds())
		if n := len(daily); n > 0 && daily[n-1].ago == ago {
			daily[n-1].used = min(daily[n-1].used, float64(u.used))
		} else {
			daily = append(daily, least{ago, float64(u.used)})
		}
	}
	var steps []float64
	for i := 1; i < len(daily); i++ {
		gap := daily[i-1].ago - daily[i].ago // more than 1 when the machine was off
		for range gap {
			steps = append(steps, (daily[i].used-daily[i-1].used)/float64(gap))
		}
	}
	n := len(steps)
	if n < minSteps || steps[n-1]+steps[n-2] <= 0 {
		return 0, false
	}
	sorted := slices.Sorted(slices.Values(steps))
	if sorted[n/2] <= 0 {
		return 0, false // it doesn't grow on most days
	}
	// Without the most unusual days: a film collection moved in once is no trend.
	sorted = sorted[n/5 : n-n/5]
	var rate float64
	for _, s := range sorted {
		rate += s / float64(len(sorted))
	}
	if rate <= 0 {
		return 0, false
	}
	// The least of the last day is from about a day ago.
	return max(0, (size-daily[len(daily)-1].used)/rate-1), true
}

// surging looks at the last hours, for something that fills the disk right now.
func surging(past []use, size float64) (surge, bool) {
	if len(past) <= spurt {
		return surge{}, false
	}
	last := past[len(past)-spurt-1:]
	for i := 1; i < len(last); i++ {
		if last[i].used <= last[i-1].used || last[i].at-last[i-1].at != int64(time.Hour.Seconds()) {
			return surge{}, false
		}
	}
	now := float64(last[spurt].used)
	pace := (now - float64(last[0].used)) / spurt
	hours := (size - now) / pace
	return surge{max(0, hours/24), pace}, hours <= 24 && now-float64(last[spurt-1].used) >= slack*pace
}
