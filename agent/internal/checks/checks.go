// Package checks looks after what goes wrong without a sound: an address that no
// longer asks for a login, and a backup that no longer changes.
package checks

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/lostb053/Argus100/agent/internal/collect"
	"github.com/lostb053/Argus100/agent/internal/data"
	"github.com/lostb053/Argus100/agent/internal/health"
	"github.com/lostb053/Argus100/agent/internal/watched"
)

// Check is one thing to look after.
type Check struct {
	ID   string `json:"id"`
	Kind string `json:"kind"` // watched.KindLogin or watched.KindBackup
	Name string `json:"name"`

	// URL is the address that has to ask for a login. By is the host that did
	// when the check was set up: it may be a login in front of several services.
	URL string `json:"url,omitempty"`
	By  string `json:"by,omitempty"`

	// Path is the folder of the backup, on the machine Host. A new backup comes
	// at least every so many Hours.
	Host  string `json:"host,omitempty"`
	Path  string `json:"path,omitempty"`
	Hours int    `json:"hours,omitempty"`
	// Newest is a file from the last time the folder was looked into.
	Newest *collect.File `json:"newest,omitempty"`
	// Whole is the last one that was as big as its kind should be. It shows when
	// a later one is cut short.
	Whole *collect.File `json:"whole,omitempty"`
}

// maxHours is about a year.
const maxHours = 366 * 24

// Public is a check with how it is.
type Public struct {
	Check
	Level     health.Level `json:"level"`
	Note      string       `json:"note"`
	CheckedAt time.Time    `json:"checkedAt,omitzero"`
}

// Machine is one whose folders the agent can look into.
type Machine struct {
	Name string `json:"name"`
	// Local means it is the agent's own computer.
	Local   bool                 `json:"local,omitempty"`
	Folders collect.FolderReader `json:"-"`
}

// Checker does the checks. They are kept with the settings.
type Checker struct {
	db  *data.DB
	log *slog.Logger
	now func() time.Time
	// machines are those a backup can be on.
	machines []Machine

	mu     sync.Mutex
	checks []Check
	states map[string]*state
}

// New returns the checks saved in db.
func New(db *data.DB, machines []Machine, log *slog.Logger) (*Checker, error) {
	return newAt(db, machines, log, time.Now)
}

func newAt(db *data.DB, machines []Machine, log *slog.Logger, now func() time.Time) (*Checker, error) {
	w := &Checker{db: db, log: log, now: now, machines: machines, states: map[string]*state{}}
	if err := data.Setting(db, data.SettingChecks, &w.checks); err != nil {
		return nil, err
	}
	for _, c := range w.checks {
		w.states[c.ID] = remembered(c, w.now())
	}
	return w, nil
}

// Machines returns those a backup can be on.
func (w *Checker) Machines() []Machine { return w.machines }

func (w *Checker) folders(machine string) collect.FolderReader {
	for _, m := range w.machines {
		if m.Name == machine {
			return m.Folders
		}
	}
	return nil
}

// List returns every check with how it is.
func (w *Checker) List() []Public {
	w.mu.Lock()
	defer w.mu.Unlock()
	out := make([]Public, len(w.checks))
	for i, c := range w.checks {
		s := w.states[c.ID]
		out[i] = Public{Check: c, Level: s.level, Note: s.note, CheckedAt: s.at}
	}
	return out
}

func key(id string) string { return "check:" + id }

// Items returns one for each check.
func (w *Checker) Items() []watched.Item {
	list := w.List()
	out := make([]watched.Item, len(list))
	for i, c := range list {
		out[i] = watched.Item{Key: key(c.ID), Kind: c.Kind, Name: c.Name, Host: c.Host, Level: c.Level, Note: c.Note}
	}
	return out
}

// Problems lists what needs attention.
func (w *Checker) Problems() []health.Problem {
	var out []health.Problem
	for _, c := range w.List() {
		if c.Level > health.OK {
			out = append(out, health.Problem{Key: key(c.ID), Host: c.Host, Level: c.Level, Text: c.Name + " " + c.Note})
		}
	}
	return out
}

// ErrNotFound means there is no check with that ID.
var ErrNotFound = errors.New("no such check")

// Put adds or changes a check, unless it can't work: what doesn't ask for a
// login now can't stop doing so.
func (w *Checker) Put(ctx context.Context, c Check) error {
	if err := c.tidy(); err != nil {
		return err
	}
	var f finding
	switch c.Kind {
	case watched.KindLogin:
		r, err := knock(ctx, c.URL)
		if err := refuse(r, err); err != nil {
			return err
		}
		c.By = r.by
		f = c.judgeReply(r, nil, w.now())
	case watched.KindBackup:
		dir := w.folders(c.Host)
		if dir == nil {
			return fmt.Errorf("the agent can't look into the folders of %q", c.Host)
		}
		found, err := dir.Newest(ctx, c.Path, c.enough(w.now()))
		if err != nil && found == nil {
			return fmt.Errorf("%s: %w", c.Path, err)
		}
		c.Newest, c.Whole = found, nil // this is how big they are now
		f = c.judgeFile(found, err, w.now())
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	next := slices.Clone(w.checks)
	if i := index(next, c.ID); i >= 0 {
		next[i] = c
	} else {
		next = append(next, c)
	}
	if err := w.save(next); err != nil {
		return err
	}
	s := &state{}
	s.settle(f, w.now())
	if f.level > health.OK {
		s.settle(f, w.now()) // whoever asked for it wants to know now
	}
	w.states[c.ID] = s
	return nil
}

// refuse says why an address can't be checked for a login.
func refuse(r reply, err error) error {
	switch {
	case errors.Is(err, errBots):
		return errors.New("a check against bots answers there, so it can't be seen whether people are asked for a login")
	case err != nil:
		return fmt.Errorf("there is no answer: %s", short(err))
	case r.by != "":
		return nil
	case r.code == http.StatusForbidden:
		return errors.New("it refuses visitors with HTTP 403, so it can't be told whether it asks for a login. Take an address that shows its login, or answers with HTTP 401")
	case r.code/100 == 2:
		return errors.New("nobody asks for a login there. If the page only shows its login once it has loaded, take an address that nobody gets to see without one, such as one that answers with HTTP 401")
	}
	return fmt.Errorf("it answers with HTTP %d instead of a login", r.code)
}

// Delete removes a check.
func (w *Checker) Delete(id string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	i := index(w.checks, id)
	if i < 0 {
		return ErrNotFound
	}
	if err := w.save(slices.Delete(slices.Clone(w.checks), i, i+1)); err != nil {
		return err
	}
	delete(w.states, id)
	return nil
}

func index(list []Check, id string) int {
	return slices.IndexFunc(list, func(c Check) bool { return c.ID == id })
}

// save makes next the list, unless it can't be saved.
func (w *Checker) save(next []Check) error {
	if err := data.SetSetting(w.db, data.SettingChecks, next); err != nil {
		return err
	}
	w.checks = next
	return nil
}

// tidy completes and checks what was entered.
func (c *Check) tidy() error {
	c.Name, c.URL, c.Path = strings.TrimSpace(c.Name), strings.TrimSpace(c.URL), strings.TrimSpace(c.Path)
	switch {
	case c.ID == "" || len(c.ID) > 64:
		return errors.New("the check needs an ID")
	case c.Kind == watched.KindLogin:
		return c.tidyLogin()
	case c.Kind == watched.KindBackup:
		return c.tidyBackup()
	}
	return fmt.Errorf("unknown kind of check %q", c.Kind)
}

func (c *Check) tidyLogin() error {
	if c.URL != "" && !strings.Contains(c.URL, "://") {
		c.URL = "https://" + c.URL
	}
	u, err := url.Parse(c.URL)
	switch {
	case err != nil || u.Hostname() == "" || u.Scheme != "http" && u.Scheme != "https":
		return errors.New("enter an address such as https://photos.example.com")
	case u.User != nil:
		return errors.New("leave the login out of the address: the check comes as a stranger")
	}
	if c.Name == "" {
		c.Name = u.Hostname()
	}
	*c = Check{ID: c.ID, Kind: c.Kind, Name: c.Name, URL: c.URL}
	return nil
}

func (c *Check) tidyBackup() error {
	switch {
	case !strings.HasPrefix(c.Path, "/") && !filepath.IsAbs(c.Path):
		return errors.New("enter the whole path of the folder")
	case c.Hours < 1 || c.Hours > maxHours:
		return errors.New("say how often a new backup comes, from once an hour to once a year")
	}
	if c.Name == "" {
		folder := strings.TrimRight(c.Path, `/\`)
		c.Name = cmp.Or(folder[strings.LastIndexAny(folder, `/\`)+1:], c.Path)
	}
	*c = Check{ID: c.ID, Kind: c.Kind, Name: c.Name, Host: c.Host, Path: c.Path, Hours: c.Hours}
	return nil
}
