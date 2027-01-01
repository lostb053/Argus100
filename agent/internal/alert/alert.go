package alert

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/lostb053/Argus100/agent/internal/data"
	"github.com/lostb053/Argus100/agent/internal/health"
	"github.com/lostb053/Argus100/agent/internal/watched"
)

const (
	stateProblem = "problem"
	stateOK      = "ok"
	stateTest    = "test"
)

const (
	lookEvery = 15 * time.Second
	// firstRetry is how long to wait after a message could not be sent. It
	// doubles up to lastRetry.
	firstRetry = time.Minute
	lastRetry  = 15 * time.Minute
	// forgetAfter is how long something may be out of sight before its return is
	// not worth a message any more.
	forgetAfter = 24 * time.Hour
)

// ErrUnknown means there is no such channel.
var ErrUnknown = errors.New("there is no such way to send alerts")

// Scene is everything that alerts are about.
type Scene struct {
	Problems []health.Problem
	Eyes     []watched.Item
	// Doubtful are the keys of problems whose reason may turn out to be another
	// one, so they have to wait a little.
	Doubtful map[string]bool
	// Machines names all of them, also those that were not read yet.
	Machines []string
}

// told holds, by channel, the keys of the problems it was told about. The value
// is since when one is neither there nor known to be over, in Unix seconds, or 0.
// A restart must not forget it, or it would announce everything again.
type told map[string]map[string]int64

// Sender watches for problems and tells the channels that are on.
type Sender struct {
	db   *data.DB
	log  *slog.Logger
	name string
	look func() Scene
	// hold is how long a machine must be in trouble, or well again, to count.
	hold time.Duration
	now  func() time.Time
	send sender

	mu       sync.Mutex
	channels map[string]Channel
	told     told
	failed   map[string]failure

	// Only Run uses these.
	since map[string]time.Time // when each problem was first seen
	well  map[string]time.Time // when each problem told was first seen to be over
}

type failure struct {
	why   string
	wait  time.Duration
	until time.Time
}

// New returns a sender for the agent on the computer called name. A machine that
// is read every interval has to be in trouble for longer than one reading.
func New(db *data.DB, name string, interval time.Duration, look func() Scene, log *slog.Logger) (*Sender, error) {
	s := &Sender{
		db: db, log: log, name: name, look: look, now: time.Now, send: newSender(),
		hold:     max(time.Minute, 2*interval+lookEvery),
		channels: map[string]Channel{}, told: told{}, failed: map[string]failure{},
		since: map[string]time.Time{}, well: map[string]time.Time{},
	}
	raw, err := db.Secret(db, data.SecretAlerts)
	if err != nil && !errors.Is(err, data.ErrNoSecret) {
		return nil, err
	}
	if err == nil {
		if err := json.Unmarshal(raw, &s.channels); err != nil {
			return nil, err
		}
	}
	return s, data.Setting(db, data.SettingTold, &s.told)
}

// Public is a channel as it is shown: without its token.
type Public struct {
	Kind string `json:"kind"`
	Channel
	HasToken bool `json:"hasToken"`
	// Error is why the last message could not be sent, if so.
	Error string `json:"error,omitempty"`
}

// List returns all channels. A topic that wasn't chosen yet is one that nobody
// can guess, since it is all that protects what is sent to a public server.
func (s *Sender) List() []Public {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Public, len(Kinds))
	for i, k := range Kinds {
		c := s.channels[k]
		if k == Ntfy && c.Topic == "" {
			c.Server, c.Topic = NtfyServer, "argus-"+strings.ToLower(rand.Text()[:16])
		}
		out[i] = Public{Kind: k, Channel: c, HasToken: c.Token != "", Error: s.failed[k].why}
		out[i].Token = ""
	}
	return out
}

// complete checks c and fills in what it leaves out: the token that is saved, and
// the chat that somebody wrote to the bot in. It returns who that is with.
func (s *Sender) complete(ctx context.Context, kind string, c *Channel) (string, error) {
	s.mu.Lock()
	old := s.channels[kind]
	s.mu.Unlock()
	c.keepToken(kind, old)
	if err := c.tidy(kind); err != nil {
		return "", err
	}
	if kind != Telegram || c.Chat != "" {
		return "", nil
	}
	id, name, err := s.send.findChat(ctx, c.Token)
	c.Chat = id
	return name, err
}

// Put sets up a channel. An empty token keeps the saved one, unless noToken.
func (s *Sender) Put(ctx context.Context, kind string, c Channel, noToken bool) error {
	if !slices.Contains(Kinds, kind) {
		return ErrUnknown
	}
	if !c.On {
		return s.switchOff(kind, c, noToken)
	}
	if noToken {
		c.Token = ""
		if err := c.tidy(kind); err != nil {
			return err
		}
	} else if _, err := s.complete(ctx, kind, &c); err != nil {
		return err
	}
	return s.save(kind, c)
}

// switchOff keeps what was set up, for the next time. What is new and not
// complete is left out, so that it can always be switched off.
func (s *Sender) switchOff(kind string, c Channel, noToken bool) error {
	s.mu.Lock()
	old := s.channels[kind]
	s.mu.Unlock()
	if !noToken {
		c.keepToken(kind, old)
	}
	if c.tidy(kind) != nil {
		c = old
	}
	c.On = false
	return s.save(kind, c)
}

func (s *Sender) save(kind string, c Channel) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := maps.Clone(s.channels)
	next[kind] = c
	raw, err := json.Marshal(next)
	if err != nil {
		return err
	}
	if err := s.db.SetSecret(s.db, data.SecretAlerts, raw); err != nil {
		return err
	}
	s.channels = next
	delete(s.failed, kind)
	if !c.On { // the next time, it hears about everything there is then
		delete(s.told, kind)
		return data.SetSetting(s.db, data.SettingTold, s.told)
	}
	return nil
}

// Test sends a message through c without saving it, and says where it went.
func (s *Sender) Test(ctx context.Context, kind string, c Channel, noToken bool) (chat string, err error) {
	if !slices.Contains(Kinds, kind) {
		return "", ErrUnknown
	}
	if noToken {
		c.Token = ""
		err = c.tidy(kind)
	} else {
		chat, err = s.complete(ctx, kind, &c)
	}
	if err != nil {
		return "", err
	}
	return chat, s.send.send(ctx, kind, c, Message{
		State: stateTest, Level: health.OK, Title: "Argus can reach you here",
		Lines: []string{"This is a test from the agent on " + s.name + "."}, Agent: s.name, At: s.now(),
	})
}

// Run looks for problems until ctx is cancelled.
func (s *Sender) Run(ctx context.Context) {
	ticker := time.NewTicker(lookEvery)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		s.Look(ctx)
	}
}

// Look tells every channel what it doesn't know yet.
func (s *Sender) Look(ctx context.Context) {
	now, scene := s.now(), s.look()
	due := s.due(scene, now)
	s.mu.Lock()
	on := map[string]Channel{}
	for k, c := range s.channels {
		if c.On && !now.Before(s.failed[k].until) {
			on[k] = c
		}
	}
	s.mu.Unlock()
	over := s.over(scene, now)
	var wg sync.WaitGroup
	for k, c := range on {
		wg.Go(func() { s.tell(ctx, k, c, due, over, now) })
	}
	wg.Wait()
}

// own reports whether a problem is only listed once it was looked into twice:
// services and checks see to that themselves.
func own(key string) bool {
	return strings.HasPrefix(key, "service:") || strings.HasPrefix(key, "check:")
}

// due returns the problems that have lasted long enough.
func (s *Sender) due(scene Scene, now time.Time) []health.Problem {
	since := make(map[string]time.Time, len(scene.Problems))
	var out []health.Problem
	for _, p := range scene.Problems {
		first, ok := s.since[p.Key]
		if !ok {
			first = now
		}
		since[p.Key] = first
		if own(p.Key) && !scene.Doubtful[p.Key] || now.Sub(first) >= s.hold {
			out = append(out, p)
		}
	}
	s.since = since
	return out
}

// verdict is what became of a problem that is not listed any more.
type verdict struct {
	kind int
	line string
}

const (
	unclear = iota // nothing can be said yet, such as while its machine is down
	unseen         // nobody watches it any more
	wellNow
)

// over judges what was told and is not a problem any more. That alone doesn't
// make it well: a disk of a machine that is down is not listed either.
func (s *Sender) over(scene Scene, now time.Time) map[string]verdict {
	there, seen := map[string]bool{}, map[string]watched.Item{}
	for _, p := range scene.Problems {
		there[p.Key] = true
	}
	for _, e := range scene.Eyes {
		seen[e.Key] = e
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	well, out := map[string]time.Time{}, map[string]verdict{}
	for _, list := range s.told {
		for key := range list {
			if there[key] {
				continue
			}
			e, ok := seen[itemOf(key)]
			switch {
			case !ok && !scene.readable(key, seen):
				out[key] = verdict{kind: unclear}
			case !ok:
				out[key] = verdict{kind: unseen}
			case e.Level == health.Unknown || own(key) && e.Level != health.OK:
				out[key] = verdict{kind: unclear}
			default:
				first, ok := s.well[key]
				if !ok {
					first = now
				}
				well[key] = first
				v := verdict{kind: unclear, line: line(e)}
				if own(key) || now.Sub(first) >= s.hold {
					v.kind = wellNow
				}
				out[key] = v
			}
		}
	}
	s.well = well
	return out
}

// readable reports whether what is on the machine that key is about would be
// seen if it were there. Right after a start, no machine was read yet.
func (s Scene) readable(key string, seen map[string]watched.Item) bool {
	if own(key) {
		return true
	}
	for _, m := range s.Machines {
		if strings.HasPrefix(key, m+":") {
			e, ok := seen[m+":"+watched.KindMachine]
			return ok && e.Level != health.Unknown && e.Level != health.Down
		}
	}
	return true // it was removed
}

// itemOf returns the key of the item that sees the problem with this key.
func itemOf(key string) string {
	for _, end := range []string{":down", ":mem", ":unread:units", ":unread:drives"} {
		if host, ok := strings.CutSuffix(key, end); ok && !own(key) && !strings.Contains(host, ":") {
			return host + ":" + watched.KindMachine
		}
	}
	return strings.TrimSuffix(key, ":soon")
}

func line(e watched.Item) string {
	name := e.Name
	if e.Host != "" && e.Host != e.Name {
		name += " on " + e.Host
	}
	return name + ": " + e.Note
}

// tell sends one message with everything that is new to this channel, and only
// remembers it once it was sent.
func (s *Sender) tell(ctx context.Context, kind string, c Channel, due []health.Problem, over map[string]verdict, now time.Time) {
	s.mu.Lock()
	before := s.told[kind]
	s.mu.Unlock()
	next := maps.Clone(before)
	if next == nil {
		next = map[string]int64{}
	}
	m := Message{Agent: s.name, At: now}
	var fresh, back []string
	for _, p := range due {
		if _, ok := next[p.Key]; !ok {
			fresh = append(fresh, p.Text)
			m.Level = max(m.Level, p.Level)
		}
		next[p.Key] = 0
	}
	for _, key := range slices.Sorted(maps.Keys(before)) {
		v, gone := over[key]
		switch since := next[key]; {
		case !gone:
		case v.kind == wellNow:
			back = append(back, v.line)
			delete(next, key)
		case v.kind == unseen, since > 0 && now.Unix()-since > int64(forgetAfter.Seconds()):
			delete(next, key)
		case since == 0:
			next[key] = now.Unix()
		}
	}
	if len(fresh)+len(back) > 0 {
		m.State, m.Title, m.Lines = words(fresh, back)
		if m.State == stateOK {
			m.Level = health.OK
		}
		if err := s.send.send(ctx, kind, c, m); err != nil {
			s.fail(ctx, kind, err, now)
			return
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.failed, kind)
	if !s.channels[kind].On || maps.Equal(before, next) {
		return // switched off meanwhile, or nothing to remember
	}
	s.told[kind] = next
	if err := data.SetSetting(s.db, data.SettingTold, s.told); err != nil {
		s.log.Error("remembering alerts", "err", err)
	}
}

func (s *Sender) fail(ctx context.Context, kind string, err error, now time.Time) {
	if ctx.Err() != nil {
		return // shutting down
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	wait := min(max(firstRetry, 2*s.failed[kind].wait), lastRetry)
	s.failed[kind] = failure{why: err.Error(), wait: wait, until: now.Add(wait)}
	s.log.Warn("an alert could not be sent", "through", kind, "err", err, "again in", wait)
}

// words puts what is new and what is well again into a message.
func words(fresh, back []string) (state, title string, lines []string) {
	state = stateProblem
	switch {
	case len(fresh) == 1:
		title = fresh[0]
	case len(fresh) > 1:
		title, lines = fmt.Sprintf("%d new problems", len(fresh)), slices.Clone(fresh)
	case len(back) == 1:
		return stateOK, "Back to normal", back
	default:
		return stateOK, fmt.Sprintf("%d things are back to normal", len(back)), back
	}
	for _, b := range back {
		lines = append(lines, "Back to normal: "+b)
	}
	return state, title, lines
}
