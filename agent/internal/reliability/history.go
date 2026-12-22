package reliability

import (
	"context"
	"time"
)

// historyPoints is how many points a history has at most: enough for a chart.
const historyPoints = 144

// History is the body of GET /v1/history.
type History struct {
	From time.Time `json:"from"`
	To   time.Time `json:"to"`
	// StepSec is the time each point covers.
	StepSec int64         `json:"stepSec"`
	Hosts   []HostHistory `json:"hosts"`
}

// HostHistory is one host's CPU and memory over time.
type HostHistory struct {
	Name   string  `json:"name"`
	Points []Point `json:"points"` // oldest first; times without data are missing
}

// Point is the average over one step, in percent.
type Point struct {
	At     int64   `json:"at"` // Unix seconds, the start of the step
	CPU    float64 `json:"cpu"`
	Memory float64 `json:"memory"`
}

// History returns every host's CPU and memory over the last period.
func (s *Store) History(ctx context.Context, period time.Duration) (*History, error) {
	now := s.now()
	from := now.Add(-period)
	step := (period / historyPoints).Milliseconds()
	out := &History{From: from, To: now, StepSec: step / 1000, Hosts: make([]HostHistory, len(s.hosts))}
	for i, host := range s.hosts {
		points, err := s.points(ctx, host, from.UnixMilli(), step)
		if err != nil {
			return nil, err
		}
		out.Hosts[i] = HostHistory{Name: host, Points: points}
	}
	return out, nil
}

func (s *Store) points(ctx context.Context, host string, from, step int64) ([]Point, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT (at - ?1) / ?2, AVG(cpu), AVG(memory) FROM polls WHERE host = ?3 AND at >= ?1 AND cpu IS NOT NULL GROUP BY 1 ORDER BY 1`,
		from, step, host)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	points := []Point{}
	for rows.Next() {
		var n int64
		var p Point
		if err := rows.Scan(&n, &p.CPU, &p.Memory); err != nil {
			return nil, err
		}
		p.At = (from + n*step) / 1000
		points = append(points, p)
	}
	return points, rows.Err()
}
