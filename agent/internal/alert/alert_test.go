package alert

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/lostb053/Argus100/agent/internal/data"
	"github.com/lostb053/Argus100/agent/internal/health"
	"github.com/lostb053/Argus100/agent/internal/watched"
)

type got struct {
	Path, Auth string
	Body       map[string]any
}

// receiver takes messages, unless it is broken.
type receiver struct {
	*httptest.Server
	mu     sync.Mutex
	broken bool
	got    []got
	answer string
}

func receive(t *testing.T) *receiver {
	t.Helper()
	r := &receiver{answer: "{}"}
	r.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		r.mu.Lock()
		defer r.mu.Unlock()
		if r.broken {
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"error":"no such topic"}`))
			return
		}
		g := got{Path: req.URL.Path, Auth: req.Header.Get("Authorization")}
		_ = json.NewDecoder(req.Body).Decode(&g.Body)
		r.got = append(r.got, g)
		_, _ = w.Write([]byte(r.answer))
	}))
	t.Cleanup(r.Close)
	return r
}

// take returns the messages since the last time.
func (r *receiver) take() []got {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := r.got
	r.got = nil
	return out
}

type world struct {
	t     *testing.T
	db    *data.DB
	s     *Sender
	scene Scene
	now   time.Time
}

func newWorld(t *testing.T) *world {
	t.Helper()
	db, err := data.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	w := &world{t: t, db: db, now: time.Unix(1_800_000_000, 0)}
	w.restart()
	w.set("pc:machine", health.OK, "")
	w.set("pc:disk:/", health.OK, "")
	w.set("service:tv", health.OK, "")
	return w
}

func (w *world) restart() {
	w.t.Helper()
	s, err := New(w.db, "nas", 30*time.Second, func() Scene { return w.scene }, slog.New(slog.DiscardHandler))
	if err != nil {
		w.t.Fatal(err)
	}
	s.now = func() time.Time { return w.now }
	w.s = s
	w.scene.Machines = []string{"pc"}
}

func (w *world) put(kind string, c Channel) {
	w.t.Helper()
	if err := w.s.Put(context.Background(), kind, c, false); err != nil {
		w.t.Fatal(err)
	}
}

// set changes how something is. With a problem, it is listed as one too.
func (w *world) set(key string, l health.Level, problem string) {
	w.drop(key)
	name, _, _ := strings.Cut(key, ":")
	w.scene.Eyes = append(w.scene.Eyes, watched.Item{Key: key, Name: key, Host: name, Level: l, Note: l.String()})
	if problem != "" {
		w.scene.Problems = append(w.scene.Problems, health.Problem{Key: key, Level: l, Text: problem})
	}
}

func (w *world) drop(key string) {
	var e []watched.Item
	for _, x := range w.scene.Eyes {
		if x.Key != key {
			e = append(e, x)
		}
	}
	var p []health.Problem
	for _, x := range w.scene.Problems {
		if x.Key != key && (key != "pc:machine" || x.Key != "pc:down") {
			p = append(p, x)
		}
	}
	w.scene.Eyes, w.scene.Problems = e, p
}

func (w *world) pass(d time.Duration) {
	for end := w.now.Add(d); w.now.Before(end); {
		w.now = w.now.Add(lookEvery)
		w.s.Look(context.Background())
	}
}

func titles(all []got) string {
	var out []string
	for _, g := range all {
		title, _ := g.Body["title"].(string)
		out = append(out, title)
	}
	return strings.Join(out, "|")
}

func (w *world) expect(r *receiver, want string) {
	w.t.Helper()
	if is := titles(r.take()); is != want {
		w.t.Errorf("sent %q, want %q", is, want)
	}
}

func TestNothingIsSentUntilSetUp(t *testing.T) {
	w := newWorld(t)
	for _, c := range w.s.List() {
		if c.On {
			t.Errorf("%s is on", c.Kind)
		}
	}
	w.set("service:tv", health.Crit, "TV is down")
	w.pass(5 * time.Minute)
	if len(w.s.told) > 0 {
		t.Error("somebody was told")
	}
}

func TestProblemsAreToldOnce(t *testing.T) {
	w, r := newWorld(t), receive(t)
	w.put(Webhook, Channel{On: true, URL: r.URL + "/hook"})
	w.set("service:tv", health.Crit, "TV is down")
	w.pass(5 * time.Minute)
	w.expect(r, "TV is down")
	w.restart()
	w.pass(5 * time.Minute)
	w.expect(r, "")
	w.set("service:tv", health.Unknown, "") // being checked again
	w.pass(time.Minute)
	w.expect(r, "")
	w.set("service:tv", health.OK, "")
	w.pass(time.Minute)
	w.expect(r, "Back to normal")
	w.set("service:tv", health.Crit, "TV is down")
	w.pass(time.Minute)
	w.expect(r, "TV is down")
}

func TestShortTroubleOfAMachineIsNoNews(t *testing.T) {
	w, r := newWorld(t), receive(t)
	w.put(Webhook, Channel{On: true, URL: r.URL})
	w.set("pc:disk:/", health.Crit, "pc / 91% full")
	w.pass(time.Minute)
	w.set("pc:disk:/", health.Warn, "")
	w.pass(5 * time.Minute)
	w.expect(r, "")
	w.set("pc:disk:/", health.Crit, "pc / 91% full")
	w.pass(2 * time.Minute)
	w.expect(r, "pc / 91% full")
}

func TestWhatIsOutOfSightIsNotWell(t *testing.T) {
	w, r := newWorld(t), receive(t)
	w.put(Webhook, Channel{On: true, URL: r.URL})
	w.set("pc:disk:/", health.Crit, "pc / 95% full")
	w.pass(2 * time.Minute)
	w.expect(r, "pc / 95% full")

	// The machine goes down, and its disk can't be seen.
	w.set("pc:disk:/", health.Unknown, "")
	w.set("pc:machine", health.Down, "")
	w.scene.Problems = append(w.scene.Problems, health.Problem{Key: "pc:down", Level: health.Down, Text: "pc not reporting"})
	w.pass(3 * time.Minute)
	w.expect(r, "pc not reporting")

	// Right after a restart nothing was read at all.
	eyesThen, problems := w.scene.Eyes, w.scene.Problems
	w.restart()
	w.scene = Scene{Machines: []string{"pc"}}
	w.pass(time.Minute)
	w.scene.Eyes, w.scene.Problems = eyesThen, problems
	w.pass(3 * time.Minute)
	w.expect(r, "")

	w.set("pc:machine", health.OK, "")
	w.set("pc:disk:/", health.Crit, "pc / 95% full")
	w.pass(3 * time.Minute)
	w.expect(r, "Back to normal") // the machine only
	w.drop("pc:disk:/")           // unplugged for good
	w.pass(3 * time.Minute)
	w.expect(r, "")
}

func TestFailuresAreTriedAgain(t *testing.T) {
	w, r := newWorld(t), receive(t)
	w.put(Webhook, Channel{On: true, URL: r.URL + "/secret"})
	r.broken = true
	w.set("service:tv", health.Crit, "TV is down")
	w.pass(3 * time.Minute)
	if why := w.s.List()[2].Error; why != "it answered 403: no such topic" {
		t.Errorf("error = %q", why)
	}
	r.broken = false
	w.pass(15 * time.Minute)
	w.expect(r, "TV is down")
	if why := w.s.List()[2].Error; why != "" {
		t.Errorf("error = %q", why)
	}
	r.Close()
	w.set("service:tv", health.OK, "")
	w.pass(time.Minute)
	if why := w.s.List()[2].Error; why == "" || strings.Contains(why, "secret") {
		t.Errorf("error = %q", why)
	}
}

func TestOneMessageForAll(t *testing.T) {
	w, r := newWorld(t), receive(t)
	w.put(Ntfy, Channel{On: true, Server: r.URL, Topic: "home", Token: "tk_1"})
	w.set("service:tv", health.Crit, "TV is down")
	w.set("service:pi", health.Crit, "Pi is down")
	w.pass(time.Minute)
	all := r.take()
	w.set("service:tv", health.OK, "")
	w.pass(time.Minute)
	w.set("service:tv", health.Crit, "TV is down")
	w.pass(time.Minute)
	if one := r.take(); len(one) != 2 || one[1].Body["message"] != "From the agent on nas" { // ntfy shows nonsense for an empty one
		t.Errorf("got %+v", one)
	}
	if len(all) != 1 || all[0].Body["title"] != "2 new problems" || all[0].Body["message"] != "TV is down\nPi is down" ||
		all[0].Body["topic"] != "home" || all[0].Body["priority"] != 4.0 || all[0].Auth != "Bearer tk_1" {
		t.Errorf("got %+v", all)
	}
}

func TestTokensStayHere(t *testing.T) {
	w, r := newWorld(t), receive(t)
	w.put(Ntfy, Channel{On: true, Server: r.URL, Topic: "home", Token: "tk_1"})
	if l := w.s.List()[0]; l.Token != "" || !l.HasToken {
		t.Errorf("list = %+v", l)
	}
	ctx := context.Background()
	if _, err := w.s.Test(ctx, Ntfy, Channel{Server: r.URL + "/", Topic: "home"}, false); err != nil {
		t.Fatal(err)
	}
	if _, err := w.s.Test(ctx, Ntfy, Channel{Server: r.URL, Topic: "home"}, true); err != nil {
		t.Fatal(err)
	}
	other := receive(t)
	if _, err := w.s.Test(ctx, Ntfy, Channel{Server: other.URL, Topic: "home"}, false); err != nil {
		t.Fatal(err)
	}
	if all := r.take(); all[0].Auth != "Bearer tk_1" || all[1].Auth != "" {
		t.Errorf("got %+v", all)
	}
	if all := other.take(); all[0].Auth != "" {
		t.Error("the token went to another server")
	}
}

func TestTelegram(t *testing.T) {
	w, r := newWorld(t), receive(t)
	telegramServer = r.URL
	t.Cleanup(func() { telegramServer = "https://api.telegram.org" })
	ctx, c := context.Background(), Channel{On: true, Token: "12:ab"}
	r.answer = `{"ok":true,"result":[]}`
	if err := w.s.Put(ctx, Telegram, c, false); err == nil {
		t.Error("it knew the chat")
	}
	r.answer = `{"result":[{"message":{"chat":{"id":7,"first_name":"Ann"}}},{"message":{"chat":{"id":8,"first_name":"Eve"}}}]}`
	if err := w.s.Put(ctx, Telegram, c, false); err == nil {
		t.Error("it picked one of two chats")
	}
	r.answer = `{"result":[{"message":{"chat":{"id":7,"first_name":"Ann"}}},{"edited_message":{}},{"message":{"chat":{"id":7,"first_name":"Ann"}}}]}`
	if who, err := w.s.Test(ctx, Telegram, c, false); err != nil || who != "Ann" {
		t.Errorf("%q, %v", who, err)
	}
	w.put(Telegram, c)
	r.take()
	w.set("service:tv", health.Crit, "TV is down")
	w.pass(time.Minute)
	if all := r.take(); len(all) != 1 || all[0].Path != "/bot12:ab/sendMessage" || all[0].Body["chat_id"] != "7" || all[0].Body["text"] != "TV is down" {
		t.Errorf("got %+v", all)
	}
}

func TestLongMessagesAreCut(t *testing.T) {
	m := Message{Title: "Many"}
	for range 100 {
		m.Lines = append(m.Lines, strings.Repeat("ä", 30))
	}
	if s := m.text(); len(s) > maxText || !strings.HasSuffix(s, " more") {
		t.Errorf("%d bytes, ends in %q", len(s), s[len(s)-20:])
	}
}

func TestSwitchingOffKeepsTheRest(t *testing.T) {
	w, r := newWorld(t), receive(t)
	w.put(Webhook, Channel{On: true, URL: r.URL})
	w.put(Webhook, Channel{On: false, URL: ""})
	w.set("service:tv", health.Crit, "TV is down")
	w.pass(time.Minute)
	w.expect(r, "")
	if l := w.s.List()[2]; l.On || l.URL != r.URL {
		t.Errorf("list = %+v", l)
	}
	w.put(Webhook, Channel{On: true, URL: r.URL})
	w.pass(time.Minute)
	w.expect(r, "TV is down")
}
