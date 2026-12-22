package collect

import (
	"strconv"
	"testing"
	"time"
)

func TestUsageCache(t *testing.T) {
	var c usageCache
	reads := 0
	read := func() string { reads++; return strconv.Itoa(reads) }
	at := time.Date(2026, 1, 2, 3, 0, 0, 0, time.UTC)
	web, db := Unit{Name: "web", Up: true}, Unit{Name: "db", Up: true}
	for _, step := range []struct {
		what  string
		after time.Duration
		units []Unit
		want  string
	}{
		{"the first time", 0, []Unit{web}, "1"},
		{"a minute later", time.Minute, []Unit{web}, "1"},
		{"another one started", 2 * time.Minute, []Unit{db, web}, "2"},
		{"it stopped", 3 * time.Minute, []Unit{{Name: "db"}, web}, "3"},
		{"old", 8 * time.Minute, []Unit{web}, "4"},
		{"the clock went back", time.Minute, []Unit{web}, "5"},
		{"none run", time.Minute, nil, ""},
	} {
		if got := c.get(at.Add(step.after), step.units, read); got != step.want {
			t.Errorf("%s: %q, want %q", step.what, got, step.want)
		}
	}
}
