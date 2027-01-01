package watched

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/lostb053/Argus100/agent/internal/collect"
	"github.com/lostb053/Argus100/agent/internal/data"
	"github.com/lostb053/Argus100/agent/internal/services"
)

var t0 = time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)

// film is a made-up world that is looked at once a minute.
type film struct {
	t     *testing.T
	log   *Log
	now   time.Time
	scene Scene

	broken bool             // Jellyfin doesn't answer
	status *services.Status // what is known about it
}

func newFilm(t *testing.T) *film {
	t.Helper()
	db, err := data.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	f := &film{t: t, now: t0, status: &services.Status{Online: true}}
	f.restart(db)
	f.scene = Scene{
		Snaps: []collect.Snapshot{{Name: "server", OK: true, Disks: []collect.Disk{{Mount: "/", UsedPercent: 70}}}},
		Services: &services.List{Services: []services.Public{
			{Service: services.Service{ID: "a", Name: "Jellyfin"}, Status: f.status},
		}},
	}
	return f
}

// restart is what happens to the log when the agent starts again.
func (f *film) restart(db *data.DB) {
	f.log = NewLog(db)
	f.log.now = func() time.Time { return f.now }
}

// run lets some minutes pass.
func (f *film) run(minutes int) {
	f.t.Helper()
	for range minutes {
		f.now = f.now.Add(time.Minute)
		f.check()
		f.look()
	}
}

// check asks Jellyfin for an answer, as the monitor does.
func (f *film) check() {
	st := services.Status{Online: !f.broken}
	if f.broken {
		st.Error, st.FailedAt = "timeout", f.now
		if !f.status.Online { // not the first time
			st.Down, st.FailedAt = true, f.status.FailedAt
		}
	}
	*f.status = st
}

func (f *film) look() {
	f.t.Helper()
	if err := f.log.Note(f.t.Context(), f.scene); err != nil {
		f.t.Fatal(err)
	}
}

func (f *film) jellyfin(up bool) { f.broken = !up }

func (f *film) rewind(period time.Duration) *Rewind {
	f.t.Helper()
	r, err := f.log.Rewind(f.t.Context(), period, Look(f.scene.Snaps, f.scene.Services, f.scene.Checks))
	if err != nil {
		f.t.Fatal(err)
	}
	return r
}

// past writes down how an item was, with minutes since t0.
func (r *Rewind) past(key string) string {
	i := slices.IndexFunc(r.Eyes, func(p Past) bool { return p.Key == key })
	if i < 0 {
		return ""
	}
	var out []string
	for _, w := range r.Eyes[i].Was {
		s := fmt.Sprintf("%d %v %s", (w.At-t0.Unix())/60, w.Level, w.Note)
		if w.Gone {
			s = fmt.Sprintf("%d gone", (w.At-t0.Unix())/60)
		}
		out = append(out, s)
	}
	return strings.Join(out, ", ")
}

func (f *film) want(key, want string) {
	f.t.Helper()
	if got := f.rewind(24 * time.Hour).past(key); got != want {
		f.t.Errorf("%s was %q, want %q", key, got, want)
	}
}

func TestLogKeepsWhatLasted(t *testing.T) {
	f := newFilm(t)
	f.run(10)
	f.jellyfin(false)
	f.run(1) // only once
	f.jellyfin(true)
	f.run(9)
	f.jellyfin(false) // 20 minutes in
	f.run(5)
	f.want("service:a", "1 ok up, 21 crit down: timeout")
	f.jellyfin(true)
	f.run(3) // not long enough
	f.jellyfin(false)
	f.run(5)
	f.jellyfin(true) // 33 minutes in
	f.run(1)
	f.want("service:a", "1 ok up, 21 crit down: timeout, 34 ok up") // not saved, but known
	f.run(11)
	f.want("service:a", "1 ok up, 21 crit down: timeout, 34 ok up")
	var n int
	if err := f.log.db.QueryRow(`SELECT COUNT(*) FROM eye_log WHERE key = 'service:a'`).Scan(&n); err != nil || n != 3 {
		t.Errorf("%d rows were saved, want 3 (%v)", n, err)
	}
}

// Whatever counts as down is remembered, however soon somebody starts it again.
func TestLogKeepsShortOutages(t *testing.T) {
	f := newFilm(t)
	f.run(10)
	f.jellyfin(false)
	f.run(2)
	f.jellyfin(true)
	f.run(1)
	was, happened := "1 ok up, 11 crit down: timeout, 13 ok up", `11 worse service:a: Jellyfin down: timeout
13 better service:a: Jellyfin up`
	for range 2 {
		f.want("service:a", was)
		if got := f.rewind(time.Hour).happened(); got != happened {
			t.Errorf("it says\n%s\nwant\n%s", got, happened)
		}
		f.run(20)
	}
}

// Something new may stop before it is looked at twice.
func TestLogNewAndBroken(t *testing.T) {
	f := newFilm(t)
	f.run(1)
	f.jellyfin(false)
	f.run(2)
	f.want("service:a", "1 ok up, 2 crit down: timeout")
	if got, want := f.rewind(time.Hour).happened(), "2 worse service:a: Jellyfin down: timeout"; got != want {
		t.Errorf("it says\n%s\nwant\n%s", got, want)
	}
}

// A check can take so long that the first failure is seen twice.
func TestLogSlowChecks(t *testing.T) {
	f := newFilm(t)
	f.run(10)
	f.jellyfin(false)
	f.now = f.now.Add(57 * time.Second)
	f.check()
	f.now = f.now.Add(3 * time.Second)
	f.look()
	f.now = f.now.Add(time.Minute)
	f.look()
	f.want("service:a", "1 ok up, 11 warn did not answer: timeout")
	f.check()
	f.look()
	f.want("service:a", "1 ok up, 11 crit down: timeout")
	f.restart(f.log.db)
	f.run(1)
	f.want("service:a", "1 ok up, 11 crit down: timeout")
}

func TestLogNotes(t *testing.T) {
	f := newFilm(t)
	disk := &f.scene.Snaps[0].Disks[0]
	for p := 70; p < 78; p++ { // one percent every 20 minutes
		disk.UsedPercent = float64(p)
		f.run(20)
	}
	f.want("server:disk:/", "1 ok 70% full, 61 ok 73% full, 121 ok 76% full, 141 ok 77% full")
	disk.UsedPercent = 91
	f.run(5)
	f.want("server:disk:/", "1 ok 70% full, 61 ok 73% full, 121 ok 76% full, 161 crit 91% full")
	// Over a month, nobody could tell them apart.
	if got := f.rewind(30 * 24 * time.Hour).past("server:disk:/"); got != "1 ok 76% full, 161 crit 91% full" {
		t.Errorf("over a month it was %q", got)
	}
	// One hour back starts with how it was then.
	if got := f.rewind(time.Hour).past("server:disk:/"); got != "105 ok 73% full, 121 ok 76% full, 161 crit 91% full" {
		t.Errorf("over an hour it was %q", got)
	}
}

func TestLogSilentMachine(t *testing.T) {
	f := newFilm(t)
	up := []collect.Unit{{Kind: collect.UnitDocker, Name: "web", State: "running", Up: true}}
	f.scene.Snaps[0].Units = up
	f.run(10)
	f.scene.Snaps[0].OK = false
	f.run(20)
	f.want("server:machine", "1 ok reporting, 11 down not reporting")
	f.want("server:unit:web", "1 ok running, 11 unknown no news")
	// Even after a restart, when what is on it isn't known at all.
	f.restart(f.log.db)
	f.scene.Snaps[0].Units, f.scene.Snaps[0].Disks = nil, nil
	f.run(20)
	f.want("server:unit:web", "1 ok running, 11 unknown no news")
	f.scene.Snaps[0].OK = true
	f.scene.Snaps[0].Units = []collect.Unit{{Kind: collect.UnitDocker, Name: "web", State: "exited"}}
	f.run(20) // 51 minutes in
	f.want("server:machine", "1 ok reporting, 11 down not reporting, 51 ok reporting")
	f.want("server:unit:web", "1 ok running, 11 unknown no news, 51 unknown not running (exited)")
	f.want("server:disk:/", "1 ok 70% full, 11 unknown no news, 51 gone")
}

func TestLogComingAndGoing(t *testing.T) {
	f := newFilm(t)
	f.run(10)
	list := f.scene.Services.Services
	f.scene.Services.Services = append(list, services.Public{Service: services.Service{ID: "b", Name: "New"}})
	f.run(10)
	f.scene.Services.Services = f.scene.Services.Services[1:]
	f.run(20)
	f.want("service:b", "11 unknown not checked yet")
	f.want("service:a", "1 ok up, 21 gone")
	r := f.rewind(24 * time.Hour)
	if r.Eyes[0].Key != "service:b" || r.Eyes[len(r.Eyes)-1].Key != "service:a" {
		t.Errorf("the one that is gone should come last: %+v", r.Eyes)
	}
	if got := f.rewind(10 * time.Minute).past("service:a"); got != "" {
		t.Errorf("it was gone all the time, but is listed as %q", got)
	}
}

func TestLogBlind(t *testing.T) {
	f := newFilm(t)
	f.run(10)
	f.jellyfin(false)
	f.run(1)
	f.now = f.now.Add(2 * time.Hour) // the computer slept
	f.run(10)
	f.want("service:a", "1 ok up, 132 crit down: timeout")
	f.now = f.now.Add(3 * time.Minute) // a restart, too short to matter
	f.restart(f.log.db)
	f.run(10)
	at := func(m int64) int64 { return t0.Unix() + m*60 }
	slept := Span{at(11), at(132)}
	if got := f.rewind(150 * time.Minute).Blind; !slices.Equal(got, []Span{slept}) { // from minute 4 on
		t.Errorf("blind %+v", got)
	}
	if got := f.rewind(3 * time.Hour).Blind; !slices.Equal(got, []Span{{at(-26), at(1)}, slept}) {
		t.Errorf("before the first look it was blind too, not %+v", got)
	}
}

func (r *Rewind) happened() string {
	var out []string
	for _, e := range r.Events {
		out = append(out, fmt.Sprintf("%d %s %s: %s %s", (e.At-t0.Unix())/60, e.Kind, e.Key, e.Name, e.Text))
	}
	return strings.Join(out, "\n")
}

// dockerStatus rounds as Docker does.
func dockerStatus(up time.Duration) string {
	s, m, h := int(up.Seconds()), int(up.Minutes()), int(up.Hours()+0.5)
	var d string
	switch {
	case s < 1:
		d = "Less than a second"
	case s < 60:
		d = fmt.Sprintf("%d seconds", s)
	case m == 1:
		d = "About a minute"
	case m < 60:
		d = fmt.Sprintf("%d minutes", m)
	case h == 1:
		d = "About an hour"
	case h < 48:
		d = fmt.Sprintf("%d hours", h)
	case h < 24*7*2:
		d = fmt.Sprintf("%d days", h/24)
	case h < 24*30*2:
		d = fmt.Sprintf("%d weeks", h/24/7)
	case h < 24*365*2:
		d = fmt.Sprintf("%d months", h/24/30)
	default:
		d = fmt.Sprintf("%d years", h/24/365)
	}
	return "Up " + d + " (healthy)"
}

// The times a container was started are only known roughly. That must never look
// like a restart.
func TestSteadyContainer(t *testing.T) {
	started := t0
	var was fact
	saved := 0
	for up := time.Duration(0); up < 3*365*24*time.Hour; up += time.Minute + up/500 {
		u := collect.Unit{Kind: collect.UnitDocker, Name: "web", ID: "1", Detail: dockerStatus(up)}
		// It is read up to a minute before it is looked at.
		s := Scene{Snaps: []collect.Snapshot{{Name: "server", OK: true, Host: &collect.HostInfo{UptimeSec: 1}, Units: []collect.Unit{u}}}}
		now := started.Add(up + time.Duration(saved%2)*time.Minute)
		web := s.things(now)[1]
		if e, ok := web.event(was, now); ok {
			t.Fatalf("up for %v (%s): %+v", up, u.Detail, e)
		}
		is, news := web.after(was)
		if news {
			saved++
		}
		was = is
	}
	if saved > 10 {
		t.Errorf("saved %d times without news", saved)
	}
}

func TestLogEvents(t *testing.T) {
	f := newFilm(t)
	s := &f.scene.Snaps[0]
	boot := t0.Add(-48 * time.Hour)
	started := boot
	web := collect.Unit{Kind: collect.UnitDocker, Name: "web", State: "running", Up: true}
	dns := collect.Unit{Kind: collect.UnitSystemd, Name: "dns", State: "active", Up: true, Watched: true}
	unit := func(id, version string) {
		web.ID, web.Version, dns.Run, started = id, version, id, f.now
	}
	about := func(version string, start time.Time) {
		f.scene.About = map[string]services.About{"a": {Version: version, Started: start}}
	}
	run := func(minutes int) {
		for range minutes {
			s.CollectedAt = f.now.Add(time.Minute)
			web.Detail = dockerStatus(s.CollectedAt.Sub(started))
			s.Units = []collect.Unit{web, dns}
			s.Host = &collect.HostInfo{OS: "linux", Platform: "Debian 13", Kernel: "6.12.57", UptimeSec: uint64(s.CollectedAt.Sub(boot).Seconds())}
			f.run(1)
		}
	}
	unit("1", "10.11.0")
	started = boot
	about("4.0.1", boot)
	run(60)
	if got := f.rewind(time.Hour).happened(); got != "" {
		t.Errorf("nothing happened, but it says\n%s", got)
	}
	unit("1", "10.11.0")
	run(30)
	unit("2", "10.11.1")
	run(30)
	about("4.0.2", f.now)
	run(30)
	about("4.0.2", f.now)
	run(30) // 180 minutes in
	boot = f.now
	unit("2", "10.11.1")
	about("4.0.2", f.now.Add(time.Minute))
	run(30)
	f.scene.Agent = "1.2.0"
	run(1)
	f.restart(f.log.db)
	f.scene.Agent = "1.2.1"
	run(1)
	want := `60 restart server:unit:web: web restarted
90 update server:unit:web: web updated to 10.11.1
91 restart server:unit:dns: dns restarted
120 update service:a: Jellyfin updated to 4.0.2
150 restart service:a: Jellyfin restarted
180 restart server:machine: server restarted
212 update agent: Argus Agent updated to 1.2.1`
	if got := f.rewind(24 * time.Hour).happened(); got != want {
		t.Errorf("it says\n%s\nwant\n%s", got, want)
	}
}

// A restart by the agent is one event, whether the log sees it before or after
// the agent has noted it.
func TestLogFixIsNoRestart(t *testing.T) {
	for _, early := range []bool{true, false} {
		f := newFilm(t)
		s := &f.scene.Snaps[0]
		look := func(run string) {
			s.CollectedAt = f.now.Add(time.Minute)
			s.Host = &collect.HostInfo{UptimeSec: uint64(s.CollectedAt.Sub(t0.Add(-time.Hour)).Seconds())}
			s.Units = []collect.Unit{{Kind: collect.UnitSystemd, Name: "dns", State: "active", Up: true, Watched: true, Run: run}}
			f.run(1)
		}
		look("1")
		fix := Event{At: f.now.Unix(), Key: "server:unit:dns", Kind: EventFix, Name: "dns", Host: "server", Text: "started again by Argus"}
		if early {
			look("2")
		}
		if err := Add(f.log.db, fix); err != nil {
			t.Fatal(err)
		}
		look("2")
		if got := f.rewind(time.Hour).happened(); got != "1 fix server:unit:dns: dns started again by Argus" {
			t.Errorf("seen early: %v, but it says\n%s", early, got)
		}
	}
}

func TestLearn(t *testing.T) {
	f := newFilm(t)
	put := func(minute int, up bool, kinds ...string) {
		t.Helper()
		at := t0.Add(time.Duration(minute) * time.Minute)
		if _, err := f.log.db.Exec(`INSERT INTO checks (service, at, up, took_ms) VALUES ('a', ?, ?, 1)`, at.Unix(), up); err != nil {
			t.Fatal(err)
		}
		for i, kind := range kinds {
			if _, err := f.log.db.Exec(`INSERT INTO polls (host, source, at, took_ms, kind, error, reconnected) VALUES ('server', ?, ?, 1, ?, '', 0)`,
				fmt.Sprint(i), at.UnixMilli(), kind); err != nil {
				t.Fatal(err)
			}
		}
	}
	for m := range 200 {
		if m >= 100 && m < 130 {
			continue // the agent was off
		}
		put(m, m != 20 && (m < 40 || m >= 50), map[bool]string{true: "timeout"}[m >= 60 && m < 70], map[bool]string{true: "timeout"}[m >= 65 && m < 70])
	}
	f.now = t0.Add(200 * time.Minute)
	if err := f.log.Learn(t.Context(), f.scene.Services, []string{"server"}); err != nil {
		t.Fatal(err)
	}
	f.run(5)
	f.want("service:a", "0 ok up, 40 crit down, 50 ok up")
	f.want("server:machine", "0 ok reporting, 65 down not reporting, 70 ok reporting")
	if b := f.rewind(200 * time.Minute).Blind; len(b) != 1 || b[0] != (Span{t0.Unix() + 99*60, t0.Unix() + 130*60}) {
		t.Errorf("blind %+v", b)
	}
	// Only an empty log needs it.
	if err := f.log.Learn(t.Context(), f.scene.Services, []string{"other"}); err != nil {
		t.Fatal(err)
	}
	if f.rewind(24*time.Hour).past("other:machine") != "" {
		t.Error("it learned twice")
	}
}

func TestPrune(t *testing.T) {
	f := newFilm(t)
	f.run(10)
	list := f.scene.Services.Services
	f.scene.Services.Services = nil // gone for good
	f.run(20)
	f.now = f.now.Add(keepLog + time.Hour)
	f.scene.Snaps[0].Disks[0].UsedPercent = 95
	f.run(5)
	f.want("server:disk:/", fmt.Sprintf("%d ok 70%% full, %d crit 95%% full", 90*24*60+95-24*60, 90*24*60+91))
	var n int
	if err := f.log.db.QueryRow(`SELECT COUNT(*) FROM eye_log WHERE key = 'service:a'`).Scan(&n); err != nil || n != 0 {
		t.Errorf("%d rows are left of %s (%v)", n, list[0].Name, err)
	}
}

func TestRewindPicture(t *testing.T) {
	f := newFilm(t)
	f.scene.Snaps[0].Disks = []collect.Disk{{Mount: "/full", UsedPercent: 85}, {Mount: "/data", UsedPercent: 70}}
	f.run(200)
	f.jellyfin(false)
	f.run(30)
	f.jellyfin(true)
	f.run(370)
	f.now = f.now.Add(100 * time.Minute) // off for a while
	f.run(200)
	f.scene.Snaps[0].Disks[1].UsedPercent = 82
	f.run(100)
	f.scene.Snaps[0].Disks[1].UsedPercent = 70
	f.run(439)
	r := f.rewind(24 * time.Hour)

	if len(r.Steps) != Steps {
		t.Fatalf("%d steps", len(r.Steps))
	}
	var picture strings.Builder
	for _, s := range r.Steps {
		picture.WriteByte(".-!x "[slices.Index([]string{"ok", "warn", "crit", "down", "unknown"}, s.Level.String())])
	}
	// One step is ten minutes. The disk that is always too full is no news.
	want := strings.Repeat(".", 20) + "!!!!" + strings.Repeat(".", 37) + strings.Repeat(" ", 9) + strings.Repeat(".", 20) + strings.Repeat("-", 11) + strings.Repeat(".", 43)
	if got := picture.String(); got != want {
		t.Errorf("the picture is\n%q, want\n%q", got, want)
	}
	if got := r.happened(); got != `201 worse service:a: Jellyfin down: timeout
231 better service:a: Jellyfin up
600 asleep agent: Argus Agent stopped looking
701 awake agent: Argus Agent is back
901 worse server:disk:/data: /data 82% full
1001 better server:disk:/data: /data 70% full` {
		t.Errorf("it says\n%s", got)
	}
}
