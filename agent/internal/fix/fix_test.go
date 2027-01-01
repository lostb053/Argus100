package fix

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/lostb053/Argus100/agent/internal/collect"
	"github.com/lostb053/Argus100/agent/internal/data"
	"github.com/lostb053/Argus100/agent/internal/health"
	"github.com/lostb053/Argus100/agent/internal/services"
)

// home is a pretend home: a computer with a program and a container, and a
// server with two services.
type home struct {
	mu       sync.Mutex
	list     *services.List
	snaps    []collect.Snapshot
	ways     map[int]collect.Way
	units    map[string]collect.Way
	askedFor []string
	started  []collect.Way
	startErr error
	// heals says what is up again once something was started.
	heals  func(*home)
	looked int
	// byHand is what somebody has just started without the agent.
	byHand string
}

func (h *home) Now() *services.List { h.mu.Lock(); defer h.mu.Unlock(); return h.list }

func (h *home) Check(_ context.Context, id string) bool {
	h.mu.Lock()
	if id == h.byHand {
		h.set(id, true)
	}
	h.mu.Unlock()
	for _, s := range h.Now().Services {
		if s.ID == id {
			return s.Status.Online
		}
	}
	return false
}

func (h *home) Ways(_ context.Context, ports []collect.Served, units []string) (map[int]collect.Way, map[string]collect.Way, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, p := range ports {
		h.askedFor = append(h.askedFor, fmt.Sprint(p.Port))
	}
	h.askedFor = append(h.askedFor, units...)
	return h.ways, h.units, nil
}

func (h *home) Start(_ context.Context, w collect.Way) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.started = append(h.started, w)
	if h.startErr == nil && h.heals != nil {
		h.heals(h)
	}
	return h.startErr
}

func (*home) Allow(_ context.Context, names []string) (string, error) {
	return "allow " + strings.Join(names, " "), nil
}

func (h *home) latest() []collect.Snapshot { h.mu.Lock(); defer h.mu.Unlock(); return h.snaps }

func (h *home) set(id string, up bool) {
	list := *h.list // the one before may still be read
	list.Services = slices.Clone(list.Services)
	h.list = &list
	for i := range h.list.Services {
		if s := &h.list.Services[i]; s.ID == id {
			s.Status = &services.Status{Online: up, Down: !up}
		}
	}
}

func newHome() *home {
	up := &services.Status{Online: true}
	service := func(id, host string, port int, st *services.Status) services.Public {
		return services.Public{Service: services.Service{ID: id, Name: strings.ToUpper(id[:1]) + id[1:], Type: "generic", Host: host, Port: port}, Status: st}
	}
	return &home{
		list: &services.List{
			Hosts: []services.Host{
				{ID: "p", Name: "Desk", Addresses: []services.Address{{Address: "10.0.0.9"}, {Address: "127.0.0.1"}}},
				{ID: "n", Name: "Shelf", Addresses: []services.Address{{Address: "10.0.0.2"}}},
				{ID: "x", Name: "Elsewhere", Addresses: []services.Address{{Address: "10.0.0.3"}}},
			},
			Services: []services.Public{
				service("films", "p", 7878, up), service("music", "p", 4533, up), service("video", "n", 8096, up), service("chat", "n", 9000, up),
				service("board", "x", 80, up), service("late", "p", 5555, &services.Status{}),
			},
		},
		snaps: []collect.Snapshot{
			{Name: "pc", OK: true, Units: []collect.Unit{
				{Kind: collect.UnitDocker, Name: "tunes", ID: "abc", State: "running", Up: true, Ports: []string{"4533→4533/tcp"}},
				{Kind: collect.UnitDocker, Name: "cache", ID: "def", State: "restarting", Trouble: true},
			}},
			{Name: "server", OK: true, Units: []collect.Unit{{Kind: collect.UnitSystemd, Name: "backup", State: "active", Up: true, Watched: true}}},
		},
		ways: map[int]collect.Way{
			7878: {Kind: collect.WayProgram, Name: "Films.exe", Path: `C:\Films\Films.exe`, Line: `Films.exe /key=secret`, Port: 7878},
			8096: {Kind: collect.UnitSystemd, Name: "video.service"}, 9000: {Kind: collect.UnitSystemd, Name: "chat.service", Denied: true},
		},
		units: map[string]collect.Way{"backup": {Kind: collect.UnitSystemd, Name: "backup"}},
	}
}

func (h *home) fixer(t *testing.T, db *data.DB) *Fixer {
	t.Helper()
	machines := []Machine{
		{Name: "pc", Local: true, Starter: h, Look: func(context.Context) { h.mu.Lock(); h.looked++; h.mu.Unlock() }},
		{Name: "server", Address: "10.0.0.2", Starter: h, Look: func(context.Context) {}},
	}
	f, err := New(db, machines, h, h.latest, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func open(t *testing.T) *data.DB {
	t.Helper()
	db, err := data.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func (f *Fixer) marks(keys ...string) map[string]string {
	problems := make([]health.Problem, len(keys))
	for i, k := range keys {
		problems[i].Key = k
	}
	f.Mark(problems, f.snaps())
	out := map[string]string{}
	for _, p := range problems {
		out[p.Key] = p.Fix
	}
	return out
}

func TestFindingOut(t *testing.T) {
	h, db := newHome(), open(t)
	f := h.fixer(t, db)
	at := time.Date(2026, 1, 2, 3, 0, 0, 0, time.UTC)
	f.now = func() time.Time { return at }
	keys := []string{"service:films", "service:music", "service:video", "service:chat", "service:board", "service:late", "pc:unit:cache", "server:unit:backup", "pc:down"}

	f.find(t.Context(), false)
	if got := f.marks(keys...); len(h.askedFor) != 0 || got["service:films"] != "" {
		t.Errorf("nobody turned it on, but it asked for %v and offers %v", h.askedFor, got)
	}
	if _, err := f.Do(t.Context(), "service:films", "", ""); !errors.Is(err, ErrOff) {
		t.Errorf("got %v", err)
	}

	if err := f.Switch(t.Context(), true); err != nil {
		t.Fatal(err)
	}
	// The container is known already, and what isn't up can't be found.
	if want := []string{"7878", "8096", "9000", "backup"}; !slices.Equal(h.askedFor, want) {
		t.Errorf("asked for %v, want %v", h.askedFor, want)
	}
	want := map[string]string{
		"service:films": Start, "service:music": Restart, "service:video": Restart, "service:chat": "", "service:board": "", "service:late": "",
		"pc:unit:cache": Start, "server:unit:backup": Restart, "pc:down": "",
	}
	if got := f.marks(keys...); !maps.Equal(got, want) {
		t.Errorf("got  %v\nwant %v", got, want)
	}
	l := f.List()
	if len(l.Allow) != 1 || l.Allow[0] != (Allow{Host: "server", Command: "allow backup chat.service video.service"}) {
		t.Errorf("got %+v", l.Allow)
	}
	does := map[string]string{}
	for _, p := range l.Fixes {
		does[p.Name] = p.Host + ": " + p.Does + p.Note
	}
	if want := map[string]string{
		"Films": `pc: C:\Films\Films.exe`, "Music": "pc: docker restart tunes", "Video": "server: systemctl restart video.service", "Chat": "server: systemctl restart chat.service",
		"Board": "Elsewhere: The agent can't run anything on this machine", "Late": "Desk: Argus can only find out while it runs", "backup": "server: systemctl restart backup",
	}; !maps.Equal(does, want) {
		t.Errorf("got  %v\nwant %v", does, want)
	}

	// Asked to look again, it notices what was started a moment ago.
	h.byHand, h.ways[5555] = "late", collect.Way{Kind: collect.WayProgram, Name: "late", Path: "/opt/late", Port: 5555}
	f.Find(t.Context())
	if got := f.marks("service:late")["service:late"]; got != Start {
		t.Errorf("got %q for what was just started by hand", got)
	}

	// Another start of the agent still knows, and doesn't ask again at once.
	h.askedFor = nil
	f = h.fixer(t, db)
	f.now = func() time.Time { return at }
	f.find(t.Context(), false)
	if got := f.marks("service:films")["service:films"]; got != Start || len(h.askedFor) != 0 {
		t.Errorf("got %q, and asked for %v", got, h.askedFor)
	}
	// A day later it looks again: one of them has moved into a container.
	at = at.Add(25 * time.Hour)
	h.snaps[0].Units = append(slices.Clone(h.snaps[0].Units), collect.Unit{Kind: collect.UnitDocker, Name: "films", ID: "123", State: "running", Up: true, Ports: []string{"7878-7880→7878-7880/tcp"}})
	delete(h.ways, 8096)
	f.find(t.Context(), false)
	if got := f.saved.Ways["service:films"].Way; got != (collect.Way{Kind: collect.UnitDocker, Name: "films"}) || !slices.Equal(h.askedFor, []string{"5555", "8096", "9000", "backup"}) {
		t.Errorf("got %+v, and asked for %v", got, h.askedFor)
	}
	if got := f.marks("service:video")["service:video"]; got != "" {
		t.Errorf("how it ran before may be wrong now, but got %q", got)
	}

	if err := f.Switch(t.Context(), false); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Secret(db, data.SecretWays); !errors.Is(err, data.ErrNoSecret) {
		t.Errorf("it is still saved: %v", err)
	}
	if l := f.List(); l.On || len(l.Fixes) != 0 {
		t.Errorf("got %+v", l)
	}
}

// Nothing can be done about what is on a machine that nobody reaches.
func TestOutOfReach(t *testing.T) {
	h, db := newHome(), open(t)
	f := h.fixer(t, db)
	if err := f.Switch(t.Context(), true); err != nil {
		t.Fatal(err)
	}
	h.snaps = slices.Clone(h.snaps)
	h.snaps[1].OK, h.askedFor = false, nil
	h.set("video", false)
	h.set("chat", false)
	keys := []string{"service:films", "service:video", "server:unit:backup"}
	if got, want := f.marks(keys...), map[string]string{keys[0]: Start, keys[1]: "", keys[2]: ""}; !maps.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	f.Find(t.Context())
	if !slices.Equal(h.askedFor, []string{"7878"}) {
		t.Errorf("asked for %v", h.askedFor)
	}
	h.snaps[1].OK = true
	if got := f.marks(keys...); got[keys[1]] != Restart || got[keys[2]] != Restart {
		t.Errorf("it is back, but got %v", got)
	}
}

func TestFix(t *testing.T) {
	h, db := newHome(), open(t)
	f := h.fixer(t, db)
	if err := f.Switch(t.Context(), true); err != nil {
		t.Fatal(err)
	}
	var asked time.Time
	synctest.Test(t, func(t *testing.T) {
		try := func(key string) string {
			t.Helper()
			text, err := f.Do(t.Context(), key, "", FromPhone)
			synctest.Wait()
			if err != nil {
				return "! " + err.Error()
			}
			return text
		}
		if got := try("service:films"); got != "Films is fine again already" || h.started != nil {
			t.Errorf("got %q, and started %v", got, h.started)
		}
		h.set("films", false)
		if got := try("service:films"); got != "! Films was started, but isn't well after a minute. Its own log may say why" {
			t.Errorf("got %q", got)
		}
		h.heals = func(h *home) {
			time.AfterFunc(11*time.Second, func() { h.mu.Lock(); defer h.mu.Unlock(); h.set("films", true) })
		}
		asked = time.Now()
		if got := try("service:films"); got != "Films answers again after 12 seconds" || len(h.started) != 2 || h.started[1].Line != `Films.exe /key=secret` {
			t.Errorf("got %q, and started %v", got, h.started)
		}

		h.set("music", false)
		h.heals = func(h *home) { h.set("music", true) }
		if got := try("service:music"); got != "Music answers again after a moment" || h.looked != 1 {
			t.Errorf("got %q, and looked %d times", got, h.looked)
		}
		h.heals = func(h *home) {
			h.snaps = slices.Clone(h.snaps)
			h.snaps[0].Units = []collect.Unit{{Kind: collect.UnitDocker, Name: "cache", State: "running", Up: true}}
		}
		if got := try("pc:unit:cache"); got != "cache runs again after a moment" {
			t.Errorf("got %q", got)
		}

		h.set("films", false)
		h.heals, h.startErr = nil, collect.ErrRuns
		if got := try("service:films"); !strings.Contains(got, "still runs") {
			t.Errorf("got %q", got)
		}
		h.startErr = errors.New("access is denied")
		if got := try("service:films"); got != "! Films couldn't be started: access is denied" {
			t.Errorf("got %q", got)
		}
		for key, want := range map[string]string{"service:chat": "may not start", "service:board": ErrUnknown.Error(), "pc:down": ErrUnknown.Error()} {
			if got := try(key); !strings.Contains(got, want) {
				t.Errorf("%s: got %q", key, got)
			}
		}
	})
	texts, err := data.Column(db, `SELECT kind || ': ' || name || ' ' || text FROM events ORDER BY id`)
	if err != nil || len(texts) != 6 || texts[0] != "unfixed: Films couldn't be started again by Argus, from a phone" || texts[1] != "fix: Films started again by Argus, from a phone" {
		t.Errorf("got %q, %v", texts, err)
	}
	// It was started before it answered, so that is what a look back shows.
	at, err := data.Column(db, `SELECT at FROM events WHERE id = 2`)
	if want := fmt.Sprint(asked.Unix()); err != nil || !slices.Equal(at, []string{want}) {
		t.Errorf("noted at %v, want %v (%v)", at, want, err)
	}
}

// Whoever asked may go away. It is still done, once at a time.
func TestSlowFix(t *testing.T) {
	h, db := newHome(), open(t)
	f := h.fixer(t, db)
	if err := f.Switch(t.Context(), true); err != nil {
		t.Fatal(err)
	}
	synctest.Test(t, func(t *testing.T) {
		h.set("films", false)
		h.heals = func(h *home) {
			time.AfterFunc(30*time.Second, func() { h.mu.Lock(); defer h.mu.Unlock(); h.set("films", true) })
		}
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		if _, err := f.Do(ctx, "service:films", "", ""); !errors.Is(err, ErrSlow) {
			t.Errorf("got %v", err)
		}
		if got := f.marks("service:films")["service:films"]; got != Busy {
			t.Errorf("got %q", got)
		}
		if _, err := f.Do(t.Context(), "service:films", "", ""); err == nil || !strings.Contains(err.Error(), "already") {
			t.Errorf("got %v", err)
		}
		time.Sleep(25 * time.Second)
		synctest.Wait()
		if got := f.marks("service:films")["service:films"]; got != Start || len(h.started) != 1 {
			t.Errorf("got %q after %d starts", got, len(h.started))
		}
	})
}
