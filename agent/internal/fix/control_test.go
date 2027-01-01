package fix

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/lostb053/Argus100/agent/internal/collect"
	"github.com/lostb053/Argus100/agent/internal/compose"
	"github.com/lostb053/Argus100/agent/internal/services"
)

// house is a home where things can also be stopped, and have logs.
type house struct {
	*home
	stopped map[string]bool // by the name of what runs
	runsErr error
	did     []string
	files   map[string]string
}

func newHouse() *house {
	return &house{home: newHome(), stopped: map[string]bool{}, files: map[string]string{}}
}

func (h *house) Do(_ context.Context, w collect.Way, what string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.did = append(h.did, what+" "+w.Name)
	h.stopped[w.Name] = what == collect.DoStop
	if h.heals != nil && what != collect.DoStop {
		h.heals(h.home)
	}
	return h.startErr
}

func (h *house) Runs(_ context.Context, w collect.Way) (bool, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return !h.stopped[w.Name], h.runsErr
}

func (*house) Options(_ context.Context, names []string, w collect.Way) (*collect.Options, error) {
	return &collect.Options{
		Kinds: names, Logs: []string{w.Name},
		Programs:   []collect.Option{{Name: "tunes", Path: "/opt/tunes", Fits: true}},
		Containers: []collect.Option{{Name: "tunes-1", Fits: true}, {Name: "other"}, {Name: "tunes"}},
	}, nil
}

func (*house) Log(_ context.Context, l collect.Log) (string, error) {
	return strings.TrimSpace(l.Kind + " " + l.Name + l.Path), nil
}

func (h *house) Read(_ context.Context, p string) ([]byte, error) {
	if s, ok := h.files[p]; ok {
		return []byte(s), nil
	}
	return nil, errors.New("there is no such file")
}

func (*house) LogsIn(_ context.Context, folders []string) (map[string][]string, error) {
	out := map[string][]string{}
	for _, f := range folders {
		if strings.Contains(f, "log") {
			out[f] = []string{f + "/app.log"}
		}
	}
	return out, nil
}

func (*house) Composes(context.Context) ([]string, error) {
	return []string{"/opt/home/compose.yaml"}, nil
}

func (h *house) fixer(t *testing.T, on bool) *Fixer {
	t.Helper()
	f := h.home.fixer(t, open(t))
	for i := range f.machines {
		f.machines[i].Starter = h
	}
	if on {
		if err := f.Switch(t.Context(), true); err != nil {
			t.Fatal(err)
		}
	}
	return f
}

func program(t *testing.T) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "Films.exe")
	if err := os.WriteFile(p, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestChoosing(t *testing.T) {
	h := newHouse()
	f := h.fixer(t, true)
	exe := program(t)
	for what, c := range map[string]Choice{
		"no file": {Kind: collect.WayProgram, Path: exe + "x"}, "no path": {Kind: collect.WayProgram, Path: "Films.exe"}, "no name": {Kind: collect.UnitDocker},
		"an option": {Kind: collect.UnitDocker, Name: "-f"}, "another kind": {Kind: "magic", Name: "x"}, "half a log": {Logs: []string{"app.log"}},
	} {
		if err := f.Choose(t.Context(), "films", c); err == nil {
			t.Errorf("%s was accepted", what)
		}
	}
	if err := f.Choose(t.Context(), "board", Choice{Kind: collect.UnitDocker, Name: "board"}); err == nil {
		t.Error("nothing runs on a machine that nobody reaches")
	}
	if err := f.Choose(t.Context(), "nobody", Choice{}); !errors.Is(err, services.ErrNotFound) {
		t.Errorf("got %v", err)
	}

	way := func(id string) collect.Way { return f.saved.Ways["service:"+id].Way }
	// How the program was started is known from when it ran.
	h.ways[7878] = collect.Way{Kind: collect.WayProgram, Name: filepath.Base(exe), Path: exe, Line: "Films.exe /key=secret", Dir: "/data", Port: 7878}
	if err := f.Choose(t.Context(), "films", Choice{Kind: collect.WayProgram, Path: `"` + exe + `"`, Logs: []string{"/var/log/films.log ", "", "/var/log/films.log"}}); err != nil {
		t.Fatal(err)
	}
	if got := way("films"); got != h.ways[7878] {
		t.Errorf("got %+v", got)
	}
	if got := f.chosen["films"].Logs; !slices.Equal(got, []string{"/var/log/films.log"}) {
		t.Errorf("logs %q", got)
	}
	// Options of one's own come first, and another program keeps nothing.
	if err := f.Choose(t.Context(), "films", Choice{Kind: collect.WayProgram, Path: exe, Options: "-data=/x"}); err != nil {
		t.Fatal(err)
	}
	if got := way("films").Line; got != `"`+exe+`" -data=/x` {
		t.Errorf("got %q", got)
	}
	other := program(t)
	if err := f.Choose(t.Context(), "films", Choice{Kind: collect.WayProgram, Path: other}); err != nil {
		t.Fatal(err)
	}
	if got := way("films"); got.Path != other || got.Line != "" || got.Dir != filepath.Dir(other) || got.Port != 7878 {
		t.Errorf("got %+v", got)
	}

	// A container stays the chosen one, whatever is behind the port.
	if err := f.Choose(t.Context(), "music", Choice{Kind: collect.UnitDocker, Name: "cache"}); err != nil {
		t.Fatal(err)
	}
	f.Find(t.Context())
	if got := way("music"); got != (collect.Way{Kind: collect.UnitDocker, Name: "cache"}) {
		t.Errorf("got %+v", got)
	}
	// A system service is asked about.
	h.units["video"] = collect.Way{Kind: collect.UnitSystemd, Name: "video", Denied: true}
	if err := f.Choose(t.Context(), "video", Choice{Kind: collect.UnitSystemd, Name: "video"}); err != nil {
		t.Fatal(err)
	}
	if got := way("video"); !got.Denied {
		t.Errorf("got %+v", got)
	}
	if c, err := f.Control(t.Context(), "video"); err != nil || c.Allow == nil || len(c.Do) != 0 || c.ForPhones().Allow != nil {
		t.Errorf("got %+v, %v", c, err)
	}
	if err := f.Choose(t.Context(), "video", Choice{Kind: collect.UnitSystemd, Name: "mine", Own: true}); err != nil {
		t.Fatal(err)
	}
	if got := way("video"); got.Denied || !got.Own {
		t.Errorf("got %+v", got)
	}

	// All of that is there after a new start, also of an agent with fixes off.
	if err := f.Switch(t.Context(), false); err != nil {
		t.Fatal(err)
	}
	f, err := New(f.db, f.machines, h, h.latest, f.log)
	if err != nil {
		t.Fatal(err)
	}
	if k, ok := f.way("service:music", nil); !ok || k.Way.Name != "cache" {
		t.Errorf("got %+v", k)
	}
	if got, err := f.Log(t.Context(), "music", OwnLog); err != nil || got != "docker cache" {
		t.Errorf("got %q, %v", got, err)
	}
	// Back to finding out.
	if err := f.Choose(t.Context(), "music", Choice{}); err != nil {
		t.Fatal(err)
	}
	if _, ok := f.chosen["music"]; ok {
		t.Error("an empty choice is kept")
	}
	// What was deleted is forgotten with the next change.
	h.list.Services = slices.DeleteFunc(slices.Clone(h.list.Services), func(s services.Public) bool { return s.ID == "video" })
	if err := f.Set("films", AutoOn); err != nil {
		t.Fatal(err)
	}
	if len(f.chosen) != 1 || !f.chosen["films"].Auto || f.chosen["films"].Path != other {
		t.Errorf("got %+v", f.chosen)
	}
}

func TestControl(t *testing.T) {
	h := newHouse()
	f := h.fixer(t, true)
	if err := f.Choose(t.Context(), "music", Choice{Logs: []string{"/srv/music/log/", `C:\Music\app.log`}}); err != nil {
		t.Fatal(err)
	}
	c, err := f.Control(t.Context(), "music")
	if err != nil {
		t.Fatal(err)
	}
	if c.State != "running" || !slices.Equal(c.Do, []string{"restart", "stop"}) || !c.CanAuto || c.Kind != "docker" || c.Name != "tunes" {
		t.Errorf("got %+v", c)
	}
	if want := []LogName{{"own", "Container"}, {"0", "log"}, {"1", "app.log"}}; !slices.Equal(c.Logs, want) {
		t.Errorf("got %+v", c.Logs)
	}
	if p := c.ForPhones(); p.Choice != nil || p.Does != "" {
		t.Errorf("got %+v", p)
	}
	for log, want := range map[string]string{"own": "docker tunes", "1": `C:\Music\app.log`, "2": "", "-1": "", "x": ""} {
		if got, err := f.Log(t.Context(), "music", log); got != want || (err == nil) != (want != "") {
			t.Errorf("%s: %q, %v", log, got, err)
		}
	}
	f.saved.Ways["service:second"] = known{Machine: "pc", Way: collect.Way{Kind: collect.UnitDocker, Name: "tunes-1"}}
	f.saved.Ways["service:third"] = known{Machine: "pc", Way: collect.Way{Kind: collect.WayProgram, Name: "tunes", Path: "/opt/Tunes"}}
	o, err := f.Options(t.Context(), "music")
	if err != nil || len(o.Logs) != 0 || o.Programs[0].Fits {
		t.Errorf("got %+v, %v", o, err)
	}
	if want := []collect.Option{{Name: "tunes", Fits: true}, {Name: "other"}, {Name: "tunes-1"}}; !slices.Equal(o.Containers, want) {
		t.Errorf("got %+v", o.Containers)
	}
	h.stopped["tunes"] = true
	if c, _ = f.Control(t.Context(), "music"); c.State != "stopped" || !slices.Equal(c.Do, []string{"start"}) {
		t.Errorf("got %+v", c)
	}
	// The command that allows other things doesn't help with a program of someone else.
	f.saved.Allow["pc"] = "allow it"
	h.ways[7878] = collect.Way{Kind: collect.WayProgram, Name: "films", Path: "/films", Denied: true}
	if c, _ = f.Control(t.Context(), "films"); c.Allow != nil || !strings.Contains(c.Note, "another user") {
		t.Errorf("got %+v", c)
	}
	// Nothing is behind its port for a moment, which doesn't make it unknown.
	delete(h.ways, 7878)
	if c, _ = f.Control(t.Context(), "films"); c.Name != "films" {
		t.Errorf("got %+v", c)
	}
	delete(f.saved.Ways, "service:films")
	if c, _ = f.Control(t.Context(), "films"); c.Note != stillLooking {
		t.Errorf("got %+v", c)
	}
	f.started = f.started.Add(-time.Hour)
	if c, _ = f.Control(t.Context(), "films"); !strings.Contains(c.Note, "couldn't find out") {
		t.Errorf("got %+v", c)
	}
	h.runsErr = errors.New("no such object: tunes")
	if c, _ = f.Control(t.Context(), "music"); c.Note != "No such object: tunes" || len(c.Do) != 0 || c.CanAuto {
		t.Errorf("got %+v", c)
	}
	if c, _ = f.Control(t.Context(), "board"); !strings.Contains(c.Note, "can't run anything") {
		t.Errorf("got %+v", c)
	}
	if c, _ = f.Control(t.Context(), "late"); !strings.Contains(c.Note, "Choose it yourself") {
		t.Errorf("got %+v", c)
	}
	h.runsErr = nil
	if err := f.Switch(t.Context(), false); err != nil {
		t.Fatal(err)
	}
	if c, _ = f.Control(t.Context(), "late"); !strings.Contains(c.Note, "switch on fixes") || c.On {
		t.Errorf("got %+v", c)
	}
}

func TestDoing(t *testing.T) {
	h := newHouse()
	f := h.fixer(t, true)
	for what, want := range map[string]string{"stop": "Music is stopped", "restart": "Music answers again after a moment"} {
		if got, err := f.Do(t.Context(), "service:music", what, FromPhone); err != nil || got != want {
			t.Errorf("%s: %q, %v", what, got, err)
		}
	}
	if _, err := f.Do(t.Context(), "service:music", "rm", ""); !errors.Is(err, ErrUnknown) {
		t.Errorf("got %v", err)
	}
	h.startErr = collect.ErrRuns
	if got, err := f.Do(t.Context(), "service:music", "start", ""); err != nil || got != "Music runs already" {
		t.Errorf("got %q, %v", got, err)
	}
	h.startErr = errors.New("no")
	if _, err := f.Do(t.Context(), "service:music", "stop", ""); err == nil || err.Error() != "Music couldn't be stopped: no" {
		t.Errorf("got %v", err)
	}
	var said []string
	rows, err := f.db.Query(`SELECT kind || ': ' || text FROM events ORDER BY kind, text`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			t.Fatal(err)
		}
		said = append(said, s)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if want := []string{"fix: restarted by Argus, from a phone", "fix: started by Argus", "stopped: stopped by Argus, from a phone", "unfixed: couldn't be stopped by Argus"}; !slices.Equal(said, want) {
		t.Errorf("got %q", said)
	}
}

// status sets how a service was seen just now, failing since then.
func (h *house) status(id string, online, down bool, since time.Time) {
	h.mu.Lock()
	defer h.mu.Unlock()
	list := *h.list
	list.Services = slices.Clone(list.Services)
	for i := range list.Services {
		if s := &list.Services[i]; s.ID == id {
			s.Status = &services.Status{Online: online, Down: down, CheckedAt: time.Now(), FailedAt: since}
		}
	}
	h.list = &list
}

// wait lets d go by, with a look at every tick.
func wait(t *testing.T, f *Fixer, d time.Duration) {
	t.Helper()
	for range d / tick {
		time.Sleep(tick)
		f.watch(t.Context())
		synctest.Wait()
	}
}

func (h *house) starts() int { h.mu.Lock(); defer h.mu.Unlock(); return len(h.started) }

func TestStartingByItself(t *testing.T) {
	h := newHouse()
	f := h.fixer(t, true)
	synctest.Test(t, func(t *testing.T) {
		if err := f.Set("music", AutoOn); err != nil {
			t.Fatal(err)
		}
		wait(t, f, time.Minute)
		if h.starts() != 0 {
			t.Fatal("it is well")
		}
		// It stops: ten seconds later it is started, and answers.
		h.heals = func(x *home) { x.set("music", true); h.stopped["tunes"] = false }
		stop := func() {
			h.mu.Lock()
			h.stopped["tunes"] = true
			h.mu.Unlock()
			h.status("music", false, false, time.Now())
		}
		stop()
		wait(t, f, 5*time.Second)
		if h.starts() != 0 {
			t.Fatal("too early")
		}
		wait(t, f, 5*time.Second)
		if h.starts() != 1 {
			t.Fatalf("started %d times", h.starts())
		}

		// One that runs but doesn't answer has until it counts as down.
		h.status("music", true, false, time.Time{})
		wait(t, f, 11*time.Minute)
		h.status("music", false, false, time.Now())
		wait(t, f, 30*time.Second)
		if h.starts() != 1 {
			t.Fatal("it may just have been busy")
		}
		h.status("music", false, true, time.Now().Add(-time.Minute))
		wait(t, f, 15*time.Second)
		if h.starts() != 2 {
			t.Fatalf("started %d times", h.starts())
		}

		// Stopped by hand, it stays so, until it was well again.
		h.status("music", true, false, time.Time{})
		wait(t, f, 11*time.Minute)
		if _, err := f.Do(t.Context(), "service:music", collect.DoStop, ""); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Second)
		h.status("music", false, true, time.Now())
		wait(t, f, 5*time.Minute)
		if h.starts() != 2 {
			t.Fatal("somebody stopped it")
		}

		// What doesn't help is tried three times.
		h.status("music", true, false, time.Time{})
		wait(t, f, tick)
		h.mu.Lock()
		h.heals = nil
		h.mu.Unlock()
		stop()
		wait(t, f, time.Hour)
		if h.starts() != 5 {
			t.Fatalf("started %d times", h.starts())
		}
		if c, err := f.Control(t.Context(), "music"); err != nil || !c.GaveUp || !c.Auto {
			t.Errorf("got %+v, %v", c, err)
		}
		var n int
		if err := f.db.QueryRow(`SELECT COUNT(*) FROM events WHERE text LIKE '%leaves it alone'`).Scan(&n); err != nil || n != 1 {
			t.Errorf("said so %d times, %v", n, err)
		}
		// Somebody repairs it, and all begins anew.
		h.mu.Lock()
		h.heals = func(x *home) { x.set("music", true) }
		h.mu.Unlock()
		if _, err := f.Do(t.Context(), "service:music", "", ""); err != nil {
			t.Fatal(err)
		}
		if c, _ := f.Control(t.Context(), "music"); c.GaveUp {
			t.Error("it is well again")
		}
		// One that dies over and over is given up as well.
		before := h.starts()
		for range 20 {
			stop()
			wait(t, f, 5*time.Minute)
		}
		if got := h.starts() - before; got != maxTries {
			t.Errorf("started %d times", got)
		}

		if err := f.Set("music", AutoOff); err != nil {
			t.Fatal(err)
		}
		if len(f.watched) != 0 {
			t.Error("it is still watched")
		}
	})
}

// Argus ends no program by itself, and leaves one alone that updates itself.
func TestProgramsByThemselves(t *testing.T) {
	h := newHouse()
	f := h.fixer(t, true)
	synctest.Test(t, func(t *testing.T) {
		if err := f.Set("films", AutoOn); err != nil {
			t.Fatal(err)
		}
		wait(t, f, tick)
		h.status("films", false, true, time.Now().Add(-time.Hour))
		wait(t, f, 10*time.Minute)
		if h.starts() != 0 {
			t.Fatal("it still runs")
		}
		h.mu.Lock()
		h.stopped["Films.exe"], h.startErr = true, collect.ErrUpdating
		h.mu.Unlock()
		wait(t, f, 10*time.Minute)
		if h.starts() < 5 {
			t.Fatal("it looks again until the update is done")
		}
		if c, _ := f.Control(t.Context(), "films"); c.GaveUp {
			t.Error("an update is no failure")
		}
	})
}

func TestMatchingCompose(t *testing.T) {
	entries := []compose.Entry{
		{Name: "films", Container: "films2", Image: "x/films:1", Ports: []int{7879}},
		{Name: "tunnel", Container: "tunnel", Ports: []int{8080, 9696}, Behind: []string{"loader", "finder"}},
		{Name: "loader", Container: "loader"}, {Name: "finder", Container: "finder"},
		{Name: "hub", Container: "hub", Image: "x/hub", Unlisted: true},
		{Name: "chat", Container: "talk", Unlisted: true},
	}
	th := func(key, name string, port int) thing {
		return thing{key: key, name: name, port: port, names: []string{name}}
	}
	things := []thing{
		th("a", "Films", 7878), th("b", "Films 2", 7879), th("c", "Loader", 8080), th("d", "Something", 9696), th("e", "Hub", 8123), th("f", "Chat", 1), th("g", "Chat", 2),
	}
	want := map[string]string{"b": "films", "c": "loader", "e": "hub"}
	if got := match(entries, things); !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	things[6].container = "talk" // what listens there says it
	want["g"], want["f"] = "chat", "chat"
	got := match(entries, things)
	if got["g"] != "chat" {
		t.Errorf("got %v", got)
	}
}

func TestCompose(t *testing.T) {
	h := newHouse()
	f := h.fixer(t, true)
	file := ComposeFile{"pc", "/opt/home/compose.yaml"}
	h.files[file.Path] = `
services:
  tunes:
    container_name: tunes
    ports: ["${PORT}:4533"]
    volumes: ["./log:/log", "./music:/music"]
  films:
    ports: ["7878:7878"]
  spare:
    ports: ["1:1"]
`
	h.files["/opt/home/.env"] = "PORT=4533"
	if got := f.Composes(t.Context()); len(got.Machines) != 2 || got.Files[0] != file {
		t.Errorf("got %+v", got)
	}
	if err := f.Choose(t.Context(), "films", Choice{Kind: collect.UnitDocker, Name: "cache"}); err != nil {
		t.Fatal(err)
	}
	got, err := f.ReadCompose(t.Context(), file)
	if err != nil {
		t.Fatal(err)
	}
	want := []ComposeRow{
		{Entry: "films", Container: "home-films-1", Ports: []int{7878}, Logs: []string{}}, // it was set to something else by hand
		{Entry: "spare", Container: "home-spare-1", Ports: []int{1}, Logs: []string{}},
		{Entry: "tunes", Container: "tunes", Ports: []int{4533}, Logs: []string{"/opt/home/log/app.log"}, Service: "music"},
	}
	if !reflect.DeepEqual(got.Rows, want) || len(got.Services) != 3 {
		t.Errorf("got %+v", got)
	}
	for what, m := range map[string][]ComposeMatch{
		"twice": {{"tunes", "music"}, {"films", "music"}}, "an unknown entry": {{"none", "music"}}, "a service elsewhere": {{"tunes", "video"}},
	} {
		if err := f.UseCompose(t.Context(), file, m); err == nil {
			t.Errorf("%s was accepted", what)
		}
	}
	if err := f.Choose(t.Context(), "music", Choice{Auto: true, Logs: []string{"/a.log"}}); err != nil {
		t.Fatal(err)
	}
	if err := f.UseCompose(t.Context(), file, []ComposeMatch{{"tunes", "music"}, {"spare", "late"}}); err != nil {
		t.Fatal(err)
	}
	if got := f.chosen["music"]; !reflect.DeepEqual(got, Choice{Machine: "pc", Kind: "docker", Name: "tunes", Auto: true, Logs: []string{"/a.log", "/opt/home/log/app.log"}}) {
		t.Errorf("got %+v", got)
	}
	if got := f.chosen["late"].Name; got != "home-spare-1" {
		t.Errorf("got %q", got)
	}
	if got, err := f.ReadCompose(t.Context(), file); err != nil || !got.Rows[2].Set {
		t.Errorf("got %+v, %v", got, err)
	}
	if _, err := f.ReadCompose(t.Context(), ComposeFile{"pc", "/none"}); err == nil {
		t.Error("there is no such file")
	}
	if _, err := f.ReadCompose(t.Context(), ComposeFile{"moon", "/none"}); err == nil {
		t.Error("there is no such machine")
	}
}
