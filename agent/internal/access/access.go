// Package access knows who may read and change the agent: every phone, browser
// and other agent has a login of its own, which can be taken away again.
package access

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/lostb053/Argus100/agent/internal/data"
	"github.com/lostb053/Argus100/agent/internal/health"
)

// Kind is what a login is for.
type Kind string

// The kinds of logins.
const (
	Phone   Kind = "phone"
	Browser Kind = "browser"
	Agent   Kind = "agent" // another agent, or a script: it only reads
	// Shared is the one login that all phones had up to version 1.6: the token in
	// the config, used from another computer.
	Shared Kind = "shared"
	// Owner is that token on the agent's own computer.
	Owner Kind = "owner"
)

const (
	// connected is how long after its last request someone still counts as here.
	connected = 90 * time.Second
	// codeFor is how long a code can be used.
	codeFor = 10 * time.Minute
	// typedTries is how often a code that is typed can be guessed at.
	typedTries = 20
	// saveEvery bounds how often it is saved who was last seen.
	saveEvery = 5 * time.Minute
	// newFor is how long a login is news.
	newFor = 24 * time.Hour

	secretPrefix  = "login:" // + ID: what a phone signs with, and what opens the keys for it
	maxLogins     = 100
	maxName       = 60
	forgottenKept = 50
)

// Errors that are shown to people.
var (
	ErrUnknown = errors.New("there is no such login")
	ErrCode    = errors.New("that is wrong, or no longer good; codes last ten minutes and let one in")
	ErrToken   = errors.New("missing or wrong token")
	ErrMany    = errors.New("too many wrong tokens from this address; try again in a few minutes")
	ErrPlain   = errors.New("this address may only connect encrypted, with https")
	ErrNoData  = errors.New("the agent can't open its data; see its log")
)

// Login is one phone, browser or agent.
type Login struct {
	ID     string    `json:"id"`
	Name   string    `json:"name"`
	Kind   Kind      `json:"kind"`
	Paired time.Time `json:"paired"`
	// Manage is whether it may change things, and not only read.
	Manage bool      `json:"manage"`
	Seen   time.Time `json:"seen,omitzero"`
	From   string    `json:"from,omitempty"`
	// Key is the public SSH key of a phone, in the form of authorized_keys.
	Key string `json:"key,omitempty"`
	// Keyed are the machines that let it in with that key.
	Keyed []string `json:"keyed,omitempty"`
	// Hash is the SHA-256 of its token.
	Hash []byte `json:"hash,omitempty"`
	// Told is whether somebody has seen that it is new.
	Told bool `json:"told,omitempty"`
}

// Public is a login as others get to see it.
type Public struct {
	Login
	// Now is whether it was here in the last minute.
	Now bool `json:"now"`
	// Twice is where else it is used at the same time.
	Twice string `json:"twice,omitempty"`
}

// settings is what is saved.
type settings struct {
	Logins []Login `json:"logins"`
	// Shared is whether the one login of version 1.6 and before still works.
	Shared     bool      `json:"shared"`
	SharedSeen time.Time `json:"sharedSeen,omitzero"`
	SharedFrom string    `json:"sharedFrom,omitempty"`
	// Plain are the addresses that may connect without encryption.
	Plain []string `json:"plain"`
	// Forgotten are the tokens that were taken away. Who still tries one isn't guessing.
	Forgotten [][]byte `json:"forgotten,omitempty"`
	// Certificate is one of somebody's own, for browsers.
	Certificate Files `json:"certificate"`
}

type code struct {
	hash  []byte
	kind  Kind
	until time.Time
	typed bool
	tries int
}

// Keeper knows all logins.
type Keeper struct {
	db    *data.DB
	log   *slog.Logger
	token string
	now   func() time.Time

	certs certificates

	mu      sync.Mutex
	s       settings
	plain   []span
	codes   []code
	wrong   map[netip.Addr]*wrong
	moves   map[string]*moves
	savedAt time.Time
	secrets map[string][]byte

	// Removed is told about a login that is gone. Set it before serving.
	Removed func(Login)
}

// Open reads the logins. Open it before the services, which make the pairing
// secret: that there is one already tells an old database from a new one. db may
// be nil, and then only the agent's own computer gets in.
func Open(db *data.DB, token string, log *slog.Logger) (*Keeper, error) {
	k := &Keeper{db: db, log: log, token: token, now: time.Now, wrong: map[netip.Addr]*wrong{}, moves: map[string]*moves{}, secrets: map[string][]byte{}, Removed: func(Login) {}}
	if db == nil {
		return k, k.certs.open(nil)
	}
	var was *settings
	if err := data.Setting(db, data.SettingAccess, &was); err != nil {
		return nil, err
	}
	if was == nil {
		_, err := db.Secret(db, data.SecretPairing)
		was = &settings{Shared: err == nil}
		if err := data.SetSetting(db, data.SettingAccess, was); err != nil {
			return nil, err
		}
	}
	k.s = *was
	var err error
	if k.plain, err = spans(k.s.Plain); err != nil {
		log.Error("the addresses that may connect without encryption can't be read", "err", err)
	}
	if err := k.certs.open(db); err != nil {
		return nil, err
	}
	k.certs.files = k.s.Certificate
	return k, nil
}

// save writes s, and uses it from then on.
func (k *Keeper) save(s settings) error {
	if k.db == nil {
		return ErrNoData
	}
	if err := data.SetSetting(k.db, data.SettingAccess, s); err != nil {
		return err
	}
	k.s, k.savedAt = s, k.now()
	return nil
}

func hashOf(token string) []byte {
	h := sha256.Sum256([]byte(token))
	return h[:]
}

func newToken() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b) // never fails
	return base64.RawURLEncoding.EncodeToString(b)
}

// Code makes a code that is good once, for a phone or a browser. One that is
// typed by hand is shorter, and gone after a few wrong tries.
func (k *Keeper) Code(kind Kind, typed bool) (string, time.Time, error) {
	if k.db == nil {
		return "", time.Time{}, ErrNoData
	}
	c := rand.Text()
	if typed {
		c = c[:8]
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	now := k.now()
	k.codes = slices.DeleteFunc(k.codes, func(o code) bool { return now.After(o.until) || o.typed && typed && o.kind == kind })
	until := now.Add(codeFor)
	k.codes = append(k.codes, code{hash: hashOf(c), kind: kind, until: until, typed: typed})
	if typed {
		c = c[:4] + "-" + c[4:]
	}
	return c, until, nil
}

// use takes a code, or says that it isn't one. The caller holds the lock.
func (k *Keeper) use(text string, kind Kind) bool {
	now := k.now()
	text = strings.ToUpper(strings.NewReplacer("-", "", " ", "").Replace(text))
	k.codes = slices.DeleteFunc(k.codes, func(c code) bool { return now.After(c.until) || c.tries >= typedTries })
	i := slices.IndexFunc(k.codes, func(c code) bool { return c.kind == kind && hmac.Equal(c.hash, hashOf(text)) })
	if i < 0 {
		for j := range k.codes {
			if k.codes[j].typed {
				k.codes[j].tries++
			}
		}
		return false
	}
	k.codes = slices.Delete(k.codes, i, i+1)
	return true
}

// Entry is what a new login gets to know, once.
type Entry struct {
	ID     string `json:"id"`
	Token  string `json:"token"`
	Secret []byte `json:"secret,omitempty"`
	Manage bool   `json:"manage"`
}

// Enter gives whoever has a code, or the agent's token for a browser, a login of
// its own. A browser may change things only with a code.
func (k *Keeper) Enter(v Visit, kind Kind, name, with, key string) (Entry, Login, error) {
	if kind != Phone && kind != Browser {
		return Entry{}, Login{}, ErrCode
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.db == nil {
		return Entry{}, Login{}, ErrNoData
	}
	if !v.Private {
		return Entry{}, Login{}, ErrPlain
	}
	if !v.Here && k.blocked(v.From) {
		return Entry{}, Login{}, ErrMany
	}
	byToken := kind == Browser && hmac.Equal([]byte(with), []byte(k.token))
	if !byToken && !k.use(with, kind) {
		k.miss(v.From)
		return Entry{}, Login{}, ErrCode
	}
	return k.add(Login{Name: name, Kind: kind, Manage: kind == Browser && !byToken, Key: key, Seen: k.now(), From: v.From.String()})
}

// ForAgent makes a login for another agent or a script. It only reads.
func (k *Keeper) ForAgent(name string) (Entry, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.db == nil {
		return Entry{}, ErrNoData
	}
	e, _, err := k.add(Login{Name: name, Kind: Agent, Told: true})
	return e, err
}

func (k *Keeper) add(l Login) (Entry, Login, error) {
	if len(k.s.Logins) >= maxLogins {
		return Entry{}, l, errors.New("there are too many logins; remove some first")
	}
	id := make([]byte, 5)
	_, _ = rand.Read(id) // never fails
	l.ID, l.Paired, l.Name = hex.EncodeToString(id), k.now(), k.free(l.Name, l.Kind)
	e := Entry{ID: l.ID, Token: newToken(), Manage: l.Manage}
	l.Hash = hashOf(e.Token)
	if l.Kind == Phone {
		e.Secret = make([]byte, 32)
		_, _ = rand.Read(e.Secret) // never fails
		if err := k.db.SetSecret(k.db, secretPrefix+l.ID, e.Secret); err != nil {
			return Entry{}, l, err
		}
		k.secrets[l.ID] = e.Secret
	}
	s := k.s
	s.Logins = append(slices.Clone(s.Logins), l)
	if err := k.save(s); err != nil {
		return Entry{}, l, err
	}
	k.log.Info("a new login", "kind", l.Kind, "name", l.Name, "from", l.From)
	return e, l, nil
}

// free tidies a name, and adds a number to one that is taken.
func (k *Keeper) free(name string, kind Kind) string {
	name = strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		if r < ' ' || r == 0x7f {
			return ' '
		}
		return r
	}, name)), " ")
	if r := []rune(name); len(r) > maxName {
		name = strings.TrimSpace(string(r[:maxName]))
	}
	if name == "" {
		name = "A " + string(kind)
	}
	taken := func(n string) bool {
		return slices.ContainsFunc(k.s.Logins, func(l Login) bool { return strings.EqualFold(l.Name, n) })
	}
	out := name
	for i := 2; taken(out); i++ {
		out = fmt.Sprintf("%s (%d)", name, i)
	}
	return out
}

// List returns the logins, those here now first and then by when they were seen.
func (k *Keeper) List() []Public {
	k.mu.Lock()
	defer k.mu.Unlock()
	now := k.now()
	out := make([]Public, len(k.s.Logins))
	for i, l := range k.s.Logins {
		out[i] = Public{Login: l, Now: now.Sub(l.Seen) < connected, Twice: k.moves[l.ID].twice(now)}
		out[i].Hash, out[i].Told = nil, false
	}
	slices.SortStableFunc(out, func(a, b Public) int { return b.Seen.Compare(a.Seen) })
	return out
}

// SharedState is how the login of version 1.6 and before is doing.
type SharedState struct {
	On   bool      `json:"on"`
	Seen time.Time `json:"seen,omitzero"`
	From string    `json:"from,omitempty"`
	Now  bool      `json:"now"`
}

// Shared says so.
func (k *Keeper) Shared() SharedState {
	k.mu.Lock()
	defer k.mu.Unlock()
	return SharedState{On: k.s.Shared, Seen: k.s.SharedSeen, From: k.s.SharedFrom, Now: k.s.Shared && k.now().Sub(k.s.SharedSeen) < connected}
}

// SetShared switches it.
func (k *Keeper) SetShared(on bool) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	s := k.s
	s.Shared = on
	return k.save(s)
}

// Plain lists the addresses that may connect without encryption.
func (k *Keeper) Plain() []string {
	k.mu.Lock()
	defer k.mu.Unlock()
	return append([]string{}, k.s.Plain...)
}

// SetPlain replaces them: single ones, ranges such as 192.168.1.10-20, and
// networks such as 192.168.1.0/24.
func (k *Keeper) SetPlain(list []string) error {
	clean := []string{}
	for _, a := range list {
		if a = strings.TrimSpace(a); a != "" && !slices.Contains(clean, a) {
			clean = append(clean, a)
		}
	}
	parsed, err := spans(clean)
	if err != nil {
		return err
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	s := k.s
	s.Plain = clean
	if err := k.save(s); err != nil {
		return err
	}
	k.plain = parsed
	return nil
}

func (k *Keeper) change(id string, edit func(*Login)) error {
	i := slices.IndexFunc(k.s.Logins, func(l Login) bool { return l.ID == id })
	if i < 0 {
		return ErrUnknown
	}
	s := k.s
	s.Logins = slices.Clone(s.Logins)
	edit(&s.Logins[i])
	return k.save(s)
}

// Rename gives a login another name.
func (k *Keeper) Rename(id, name string) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.change(id, func(l *Login) {
		if strings.EqualFold(l.Name, strings.TrimSpace(name)) {
			l.Name = strings.TrimSpace(name)
			return
		}
		l.Name = k.free(name, l.Kind)
	})
}

// SetKey notes the public SSH key of a phone, once it was looked at.
func (k *Keeper) SetKey(id, key string) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.change(id, func(l *Login) { l.Key = key })
}

// SetKeyed notes the machines that let a phone in with it.
func (k *Keeper) SetKeyed(id string, machines []string) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	if i := slices.IndexFunc(k.s.Logins, func(l Login) bool { return l.ID == id }); i >= 0 && slices.Equal(k.s.Logins[i].Keyed, machines) {
		return nil
	}
	return k.change(id, func(l *Login) { l.Keyed = machines })
}

// Remove takes a login away. It stops working at once.
func (k *Keeper) Remove(id string) error {
	k.mu.Lock()
	i := slices.IndexFunc(k.s.Logins, func(l Login) bool { return l.ID == id })
	if i < 0 {
		k.mu.Unlock()
		return ErrUnknown
	}
	gone, s := k.s.Logins[i], k.s
	s.Logins = slices.Delete(slices.Clone(s.Logins), i, i+1)
	s.Forgotten = append(slices.Clone(s.Forgotten), gone.Hash)
	s.Forgotten = s.Forgotten[max(0, len(s.Forgotten)-forgottenKept):]
	err := k.save(s)
	if err == nil {
		delete(k.moves, id)
		delete(k.secrets, id)
		err = k.db.DeleteSecret(k.db, secretPrefix+id)
	}
	k.mu.Unlock()
	if err != nil {
		return err
	}
	k.log.Info("a login was removed", "kind", gone.Kind, "name", gone.Name)
	k.Removed(gone)
	return nil
}

// Secret is what a phone signs with, and what the keys for it are encrypted
// with. It is only ever sent once, over an encrypted connection.
func (k *Keeper) Secret(l Login) []byte {
	k.mu.Lock()
	defer k.mu.Unlock()
	if b, ok := k.secrets[l.ID]; ok {
		return b
	}
	if k.db == nil {
		return nil
	}
	name := secretPrefix + l.ID
	switch l.Kind {
	case Phone:
	case Shared:
		name = data.SecretPairing
	default:
		return nil
	}
	b, err := k.db.Secret(k.db, name)
	if err != nil {
		k.log.Error("the secret of a login can't be read", "name", l.Name, "err", err)
		return nil
	}
	if l.Kind == Phone { // the shared one can be made anew
		k.secrets[l.ID] = b
	}
	return b
}

// Flush saves who was seen when.
func (k *Keeper) Flush() {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.db != nil {
		if err := k.save(k.s); err != nil {
			k.log.Warn("saving who was here", "err", err)
		}
	}
}

// Problems are the logins to look at.
func (k *Keeper) Problems() []health.Problem {
	if k == nil {
		return nil
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	now := k.now()
	var out []health.Problem
	add := func(key, text string) {
		out = append(out, health.Problem{Key: "access:" + key, Level: health.Warn, Text: text, Dismiss: true})
	}
	for _, l := range k.s.Logins {
		if !l.Told && now.Sub(l.Paired) < newFor {
			add("new:"+l.ID, fmt.Sprintf("A new %s was paired: %s, from %s", l.Kind, l.Name, l.From))
		}
		if m := k.moves[l.ID]; m.twice(now) != "" {
			add("twice:"+l.ID, fmt.Sprintf("The login of %s is used from two addresses at once, %s and %s", l.Name, l.From, m.twice(now)))
		}
	}
	addrs := make([]netip.Addr, 0, len(k.wrong))
	for a, w := range k.wrong {
		if w.loud(now) {
			addrs = append(addrs, a)
		}
	}
	slices.SortFunc(addrs, netip.Addr.Compare)
	for _, a := range addrs {
		add("wrong:"+a.String(), fmt.Sprintf("%s tried %d wrong tokens", a, k.wrong[a].all))
	}
	return out
}

// Dismiss takes a problem away that somebody has seen.
func (k *Keeper) Dismiss(key string) (bool, error) {
	if k == nil {
		return false, nil
	}
	rest, ok := strings.CutPrefix(key, "access:")
	if !ok {
		return false, nil
	}
	what, of, _ := strings.Cut(rest, ":")
	k.mu.Lock()
	defer k.mu.Unlock()
	switch what {
	case "new":
		if err := k.change(of, func(l *Login) { l.Told = true }); err != nil {
			return false, nil //nolint:nilerr // it is gone already
		}
	case "twice":
		delete(k.moves, of)
	case "wrong":
		a, err := netip.ParseAddr(of)
		if err != nil || k.wrong[a] == nil {
			return false, nil //nolint:nilerr // there is no such address
		}
		k.wrong[a].seen = true
	default:
		return false, nil
	}
	return true, nil
}

// MarshalJSON leaves out nothing; it only keeps an empty list from being null.
func (s settings) MarshalJSON() ([]byte, error) {
	type plain settings
	if s.Logins == nil {
		s.Logins = []Login{}
	}
	if s.Plain == nil {
		s.Plain = []string{}
	}
	return json.Marshal(plain(s))
}
