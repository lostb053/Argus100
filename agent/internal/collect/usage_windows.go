package collect

import (
	"strings"
	"sync"
	"time"
)

// localState is what the collector remembers between its rounds.
type localState struct {
	usage usageCache
}

// usageEvery is how often the containers' use is read. Starting Docker's program
// costs more than everything else the agent does, so once a minute, as for the
// list itself, would double what the agent needs.
const usageEvery = 5 * time.Minute

// usageCache keeps the output of "docker stats" while the same containers run.
type usageCache struct {
	mu      sync.Mutex
	at      time.Time
	running string
	stats   string
}

// get returns the numbers for these containers, from read if the ones it has
// are old or for others.
func (c *usageCache) get(now time.Time, units []Unit, read func() string) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	var names []string
	for _, u := range units {
		if u.Up {
			names = append(names, u.Name)
		}
	}
	running := strings.Join(names, " ")
	if age := now.Sub(c.at); running != c.running || age < 0 || age >= usageEvery {
		c.at, c.running, c.stats = now, running, ""
		if running != "" {
			c.stats = read()
		}
	}
	return c.stats
}
