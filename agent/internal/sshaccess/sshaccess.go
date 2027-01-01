// Package sshaccess has the machines let in the phones that were paired, each with
// an SSH key of its own, and only for as long as it is paired.
package sshaccess

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/lostb053/Argus100/agent/internal/collect"
	"github.com/lostb053/Argus100/agent/internal/data"
)

const (
	// again is how often machines are tried that couldn't be reached.
	again   = 15 * time.Minute
	timeout = 30 * time.Second
)

// ErrKey means that something is no public key.
var ErrKey = errors.New("that is no public SSH key")

// Clean returns the type and the key itself of a line like those in
// authorized_keys. Options and comments are left out: they could do more.
func Clean(line string) (string, error) {
	key, _, options, rest, err := ssh.ParseAuthorizedKey([]byte(line))
	if err != nil || len(options) > 0 || len(rest) > 0 {
		return "", ErrKey
	}
	return strings.TrimSpace(string(ssh.MarshalAuthorizedKey(key))), nil
}

// Phone is one that machines should let in with its Key.
type Phone struct{ ID, Name, Key string }

// Machine is one that the agent logs in to.
type Machine struct {
	Name string
	Keys collect.KeyWriter
}

// Trouble is a machine that doesn't let a phone in yet.
type Trouble struct {
	Machine string `json:"machine"`
	// Phone is the ID of its login.
	Phone string `json:"phone"`
	Error string `json:"error"`
	// Line can be added to authorized_keys there by hand.
	Line string `json:"line"`
}

// Keeper sees to it.
type Keeper struct {
	db       *data.DB
	machines []Machine
	want     func() []Phone
	// tell hears where a phone is let in, whenever that changes.
	tell func(id string, machines []string)
	log  *slog.Logger
	kick chan struct{}

	mu sync.Mutex
	// in is the key of every phone by machine and ID.
	in      map[string]map[string]string
	trouble []Trouble
}

// Open reads where phones are let in already.
func Open(db *data.DB, machines []Machine, want func() []Phone, tell func(string, []string), log *slog.Logger) (*Keeper, error) {
	k := &Keeper{db: db, machines: machines, want: want, tell: tell, log: log, kick: make(chan struct{}, 1), in: map[string]map[string]string{}}
	if err := data.Setting(db, data.SettingDoors, &k.in); err != nil {
		return nil, err
	}
	return k, nil
}

// Changed has it look again, such as after a phone was paired or removed.
func (k *Keeper) Changed() {
	if k == nil {
		return
	}
	select {
	case k.kick <- struct{}{}:
	default:
	}
}

// Trouble is where phones aren't let in, and why.
func (k *Keeper) Trouble() []Trouble {
	if k == nil {
		return []Trouble{}
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	return append([]Trouble{}, k.trouble...)
}

// Run keeps the machines up to date until ctx ends.
func (k *Keeper) Run(ctx context.Context) {
	tick := time.NewTicker(again)
	defer tick.Stop()
	for {
		k.look(ctx)
		select {
		case <-ctx.Done():
			return
		case <-k.kick:
		case <-tick.C:
		}
	}
}

func mark(id string) string { return "argus-phone:" + id + " " }

func line(p Phone) string {
	name := strings.Map(func(r rune) rune {
		if r < ' ' || r == 0x7f {
			return ' '
		}
		return r
	}, p.Name)
	return p.Key + " " + mark(p.ID) + name
}

// look changes what has to be changed, on all machines at the same time.
func (k *Keeper) look(ctx context.Context) {
	phones := k.want()
	var wg sync.WaitGroup
	found := make([][]Trouble, len(k.machines))
	for i, m := range k.machines {
		wg.Go(func() { found[i] = k.visit(ctx, m, phones) })
	}
	wg.Wait()
	if ctx.Err() != nil {
		return
	}
	k.mu.Lock()
	k.trouble = slices.Concat(found...)
	where := map[string][]string{}
	for _, m := range k.machines {
		for id := range k.in[m.Name] {
			where[id] = append(where[id], m.Name)
		}
	}
	k.mu.Unlock()
	for _, p := range phones {
		k.tell(p.ID, where[p.ID])
	}
}

func (k *Keeper) visit(ctx context.Context, m Machine, phones []Phone) []Trouble {
	k.mu.Lock()
	has := maps.Clone(k.in[m.Name])
	k.mu.Unlock()
	var marks, lines []string
	var fresh []Phone
	next := map[string]string{}
	for _, p := range phones {
		next[p.ID] = p.Key
		if has[p.ID] != p.Key {
			marks, lines, fresh = append(marks, mark(p.ID)), append(lines, line(p)), append(fresh, p)
		}
	}
	for id := range has {
		if _, ok := next[id]; !ok {
			marks = append(marks, mark(id))
		}
	}
	if len(marks) == 0 {
		return nil
	}
	slices.Sort(marks)
	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	if err := m.Keys.WriteKeys(cctx, marks, lines); err != nil {
		if ctx.Err() == nil {
			k.log.Warn("the SSH keys of phones can't be changed", "machine", m.Name, "err", err)
		}
		out := make([]Trouble, len(fresh))
		for i, p := range fresh {
			out[i] = Trouble{Machine: m.Name, Phone: p.ID, Error: err.Error(), Line: line(p)}
		}
		return out
	}
	k.log.Info("changed which phones a machine lets in", "machine", m.Name, "new", len(fresh), "gone", len(marks)-len(fresh))
	k.mu.Lock()
	defer k.mu.Unlock()
	k.in[m.Name] = next
	if err := data.SetSetting(k.db, data.SettingDoors, k.in); err != nil {
		k.log.Error("remembering which phones a machine lets in", "err", fmt.Errorf("%s: %w", m.Name, err))
	}
	return nil
}
