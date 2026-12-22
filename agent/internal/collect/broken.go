package collect

import "context"

// Broken stands in for a host that can't be set up, such as one whose SSH key
// is missing. It shows as not reporting, and the other hosts work on.
type Broken struct {
	Route string // the Source it would have had
	Err   error
}

// Source implements Collector.
func (b Broken) Source() string { return b.Route }

// Collect implements Collector. It always fails.
func (b Broken) Collect(context.Context) (*Snapshot, error) { return nil, b.Err }

// Close implements Collector.
func (Broken) Close() error { return nil }
