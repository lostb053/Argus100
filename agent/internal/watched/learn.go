package watched

import (
	"context"
	"database/sql"

	"github.com/lostb053/Argus100/agent/internal/health"
	"github.com/lostb053/Argus100/agent/internal/services"
)

// Learn fills an empty log from what was noted for other purposes: whether the
// services answered, and the machines. So the first look back already shows the
// last weeks. It can take a few seconds.
func (l *Log) Learn(ctx context.Context, list *services.List, machines []string) error {
	var some bool
	if err := l.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM eye_log)`).Scan(&some); err != nil || some {
		return err
	}
	from := l.now().Add(-MaxPeriod).Unix()
	var writes []write
	if list != nil {
		for _, s := range list.Services {
			e := ofService(s, list.Hosts)
			was, _, err := l.replay(ctx, e, `SELECT at, up FROM checks WHERE service = ? AND at > ? ORDER BY at`, s.ID, from)
			if err != nil {
				return err
			}
			writes = append(writes, was...)
		}
	}
	for i, name := range machines {
		e := Item{Key: name + ":" + KindMachine, Kind: KindMachine, Name: name, Host: name}
		was, awake, err := l.replay(ctx, e, `SELECT at / 1000, MAX(kind = '') FROM polls WHERE host = ? AND at > ? * 1000 GROUP BY at ORDER BY at`, name, from)
		if err != nil {
			return err
		}
		writes = append(writes, was...)
		if i == 0 { // the others are polled at the same times
			for _, s := range awake {
				writes = append(writes, write{`INSERT OR IGNORE INTO awake (since, until) VALUES (?, ?)`, []any{s.From, s.To}})
			}
		}
	}
	return l.save(ctx, writes)
}

// replay follows e through a query's rows, each a time and whether it was well
// then. It returns what to save, and when there were any rows.
func (l *Log) replay(ctx context.Context, e Item, query string, args ...any) (writes []write, awake []Span, err error) {
	well, ill := e, e
	well.Level, well.Note = health.OK, "up"
	ill.Level, ill.Note = health.Crit, "down"
	if e.Kind == KindMachine {
		well.Note, ill.Level, ill.Note = "reporting", health.Down, "not reporting"
	}
	t := &track{}
	err = each(ctx, l.db, query, args, func(rows *sql.Rows) error {
		var at int64
		var ok bool
		if err := rows.Scan(&at, &ok); err != nil {
			return err
		}
		if n := len(awake); n > 0 && at-awake[n-1].To <= int64(nap.Seconds()) {
			awake[n-1].To = at
		} else {
			awake = append(awake, Span{at, at})
			t.since = 0
		}
		cur := state{ill, true}
		if ok {
			cur.Item = well
		}
		if t.look(cur, 0, at) {
			t.save()
			writes = append(writes, saving(e.Key, t))
		}
		return nil
	})
	return writes, awake, err
}
