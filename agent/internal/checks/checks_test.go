package checks

import (
	"context"
	"crypto/x509"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/lostb053/Argus100/agent/internal/collect"
	"github.com/lostb053/Argus100/agent/internal/data"
	"github.com/lostb053/Argus100/agent/internal/health"
	"github.com/lostb053/Argus100/agent/internal/watched"
)

const (
	loginForm = `<html><head><title>Photos</title></head><form><input name=user><input name="pass" type="password"></form>`
	openPage  = `<html><head><title>Photos by the author</title></head><body>holiday.jpg</body>`
)

// site is a web server whose answer can change.
type site struct {
	*httptest.Server
	answer http.HandlerFunc
	seen   []string
}

func newSite(t *testing.T, answer http.HandlerFunc) *site {
	t.Helper()
	s := &site{answer: answer}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.seen = append(s.seen, r.URL.Path)
		if r.Header.Get("Authorization") != "" {
			t.Error("a stranger has nothing to show")
		}
		s.answer(w, r)
	}))
	t.Cleanup(s.Close)
	return s
}

func page(code int, text string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.WriteHeader(code)
		_, _ = fmt.Fprint(w, text)
	}
}

// from answers the first path with one thing and any other with another.
func from(path string, first, other http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == path {
			first(w, r)
		} else {
			other(w, r)
		}
	}
}

func to(address string) http.HandlerFunc {
	return http.RedirectHandler(address, http.StatusFound).ServeHTTP
}

func TestKnock(t *testing.T) {
	portal := newSite(t, page(http.StatusOK, openPage))
	// The same server under another name, as a login for all of them would have.
	other := strings.Replace(portal.URL, "127.0.0.1", "localhost", 1)
	bots := func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Cf-Mitigated", "challenge")
		w.WriteHeader(http.StatusForbidden)
	}
	for name, c := range map[string]struct {
		answer http.HandlerFunc
		by     string
		code   int
		err    error
	}{
		"open":               {page(200, openPage), "", 200, nil},
		"unauthorized":       {page(401, ""), "127.0.0.1", 401, nil},
		"forbidden":          {page(403, "no"), "", 403, nil},
		"forbidden, login":   {page(403, loginForm), "127.0.0.1", 403, nil},
		"password field":     {page(200, loginForm), "127.0.0.1", 200, nil},
		"title":              {page(200, "<title lang=en>Sign in - Photos</title>"), "127.0.0.1", 200, nil},
		"own login page":     {to("/Account/Login?next=/"), "127.0.0.1", 302, nil},
		"login in the page":  {to("/web/#/login"), "127.0.0.1", 302, nil},
		"login for all":      {to(other + "/authelia/?rd=x"), "localhost", 302, nil},
		"another start page": {from("/", to("/authors"), page(200, openPage)), "", 200, nil},
		"later on":           {from("/", to("/start"), to("/oauth2/start")), "127.0.0.1", 302, nil},
		"broken":             {page(502, "Bad Gateway"), "", 502, nil},
		"in circles":         {to("/again"), "", 302, errLoops},
		"bots":               {bots, "", 403, errBots},
	} {
		t.Run(name, func(t *testing.T) {
			r, err := knock(t.Context(), newSite(t, c.answer).URL)
			if !errors.Is(err, c.err) || r.by != c.by || r.code != c.code {
				t.Errorf("got %q, HTTP %d, %v; want %q, HTTP %d, %v", r.by, r.code, err, c.by, c.code, c.err)
			}
		})
	}
	if len(portal.seen) > 0 {
		t.Error("it went on to the login page, where it has nothing to do")
	}
}

func TestLeadsToLogin(t *testing.T) {
	for _, c := range []struct {
		from, to string
		want     bool
	}{
		{"http://auth.example.com/files", "https://auth.example.com/files", false},
		{"https://files.example.com/", "https://auth.example.com/?rd=https://files.example.com/", true},
		{"https://files.example.com/", "https://files.example.com/users/sign_in", true},
		{"https://files.example.com/", "https://files.example.com/login.html", true},
		{"https://files.example.com/", "https://www.example.com/blogin", false},
		{"https://files.example.com/", "https://me.cloudflareaccess.com/cdn-cgi/access/login/files.example.com", true},
	} {
		a, b := httptest.NewRequest(http.MethodGet, c.from, nil).URL, httptest.NewRequest(http.MethodGet, c.to, nil).URL
		if got := leadsToLogin(a, b); got != c.want {
			t.Errorf("%s to %s: got %v", c.from, c.to, got)
		}
	}
}

// folder is a machine whose folders have the newest file f.
type folder struct {
	f     *collect.File
	err   error
	looks int
}

func (d *folder) Newest(context.Context, string, time.Time) (*collect.File, error) {
	d.looks++
	return d.f, d.err
}

type test struct {
	*Checker
	db  *data.DB
	dir *folder
	at  time.Time
}

func newTest(t *testing.T) *test {
	t.Helper()
	db, err := data.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	x := &test{db: db, dir: &folder{}, at: time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)}
	x.start(t)
	return x
}

// start starts anew with what is saved.
func (x *test) start(t *testing.T) {
	t.Helper()
	w, err := newAt(x.db, []Machine{{Name: "server", Folders: x.dir}}, slog.New(slog.DiscardHandler), func() time.Time { return x.at })
	if err != nil {
		t.Fatal(err)
	}
	x.Checker = w
}

// pass lets time go by, doing what is due every minute.
func (x *test) pass(t *testing.T, d time.Duration) {
	t.Helper()
	for end := x.at.Add(d); x.at.Before(end); {
		x.at = x.at.Add(time.Minute)
		for _, c := range x.due() {
			x.look(t.Context(), c)
		}
	}
}

func (x *test) want(t *testing.T, when string, level health.Level, note string) {
	t.Helper()
	if e := x.Items()[0]; e.Level != level || e.Note != note {
		t.Errorf("%s: got %v %q, want %v %q", when, e.Level, e.Note, level, note)
	}
	if n := len(x.Problems()); n > 0 != (level > health.OK) {
		t.Errorf("%s: %d problems", when, n)
	}
}

func TestLoginCheck(t *testing.T) {
	x := newTest(t)
	s := newSite(t, page(200, openPage))
	c := Check{ID: "a", Kind: watched.KindLogin, URL: s.URL}
	if err := x.Put(t.Context(), c); err == nil || !strings.Contains(err.Error(), "nobody asks for a login") {
		t.Fatalf("an open address: got %v", err)
	}
	s.answer = page(502, "")
	if err := x.Put(t.Context(), c); err == nil || !strings.Contains(err.Error(), "HTTP 502") {
		t.Fatalf("a broken one: got %v", err)
	}
	portal := strings.Replace(s.URL, "127.0.0.1", "localhost", 1)
	s.answer = to(portal + "/auth")
	if err := x.Put(t.Context(), c); err != nil {
		t.Fatal(err)
	}
	if got := x.List()[0]; got.Name != "127.0.0.1" || got.By != "localhost" {
		t.Errorf("got %+v", got)
	}
	x.want(t, "as set up", health.OK, "behind a login")

	s.seen = nil
	x.pass(t, 10*time.Minute)
	if len(s.seen) != 1 {
		t.Errorf("looked %d times in ten minutes", len(s.seen))
	}
	s.answer = page(200, openPage)
	x.pass(t, 10*time.Minute)
	x.want(t, "seen open once", health.OK, "behind a login")
	x.pass(t, time.Minute)
	x.want(t, "seen open twice", health.Crit, "is open to everyone, without a login")
	if p := x.Problems()[0]; p.Key != "check:a" || p.Text != "127.0.0.1 is open to everyone, without a login" {
		t.Errorf("got problem %+v", p)
	}
	s.answer = page(401, "")
	x.pass(t, 2*time.Minute)
	x.want(t, "its own login only", health.Warn, "is behind another login than before: 127.0.0.1")
	s.answer = to(portal + "/auth")
	x.pass(t, time.Minute)
	x.want(t, "back", health.OK, "behind a login")

	s.answer = page(502, "")
	x.pass(t, 15*time.Minute)
	x.want(t, "broken", health.Unknown, "is out of reach: HTTP 502")
	x.pass(t, 30*time.Minute)
	x.want(t, "broken for long", health.Warn, "is out of reach: HTTP 502")
	s.answer = to(portal + "/auth")
	x.pass(t, time.Minute)
	x.want(t, "mended", health.OK, "behind a login")

	x.start(t)
	x.want(t, "started again", health.Unknown, "not checked yet")
	x.pass(t, time.Minute)
	x.want(t, "a minute later", health.OK, "behind a login")
	s.Close()
	x.pass(t, 2*time.Hour)
	x.want(t, "gone", health.Warn, "is out of reach: no connection")
}

func TestBackupCheck(t *testing.T) {
	const hour = time.Hour
	x := newTest(t)
	file := func(age time.Duration) *collect.File { return &collect.File{Name: "a.zip", Modified: x.at.Add(-age)} }
	c := Check{ID: "b", Kind: watched.KindBackup, Host: "nowhere", Path: "/srv/backup/", Hours: 24}
	if err := x.Put(t.Context(), c); err == nil {
		t.Error("took a machine that can't be looked into")
	}
	c.Host = "server"
	x.dir.err = collect.ErrNoFolder
	if err := x.Put(t.Context(), c); !errors.Is(err, collect.ErrNoFolder) {
		t.Errorf("no folder: got %v", err)
	}
	x.dir.err, x.dir.f = nil, file(6*hour)
	if err := x.Put(t.Context(), c); err != nil {
		t.Fatal(err)
	}
	if got := x.List()[0]; got.Name != "backup" || *got.Newest != *x.dir.f {
		t.Errorf("got %+v", got)
	}
	x.want(t, "as set up", health.OK, "up to date")

	// A day and a quarter after that file, the next one is overdue.
	x.dir.looks = 0
	x.pass(t, 23*hour)
	if x.dir.looks != 0 {
		t.Errorf("woke the drive %d times before anything could be late", x.dir.looks)
	}
	x.start(t)
	x.want(t, "started again", health.OK, "up to date")
	x.dir.f = file(5 * hour)
	x.pass(t, 2*hour)
	if x.dir.looks != 1 {
		t.Errorf("looked %d times", x.dir.looks)
	}
	x.want(t, "the next one came", health.OK, "up to date")
	x.pass(t, 24*hour)
	x.want(t, "the one after that didn't", health.Warn, "has not changed for 1 day")
	x.pass(t, 24*hour)
	x.want(t, "nor did another", health.Crit, "has not changed for 2 days")
	x.dir.f = file(0)
	x.pass(t, hour)
	x.want(t, "a new one", health.OK, "up to date")

	x.dir.f, x.dir.err = nil, collect.ErrNoFolder
	x.pass(t, 31*hour)
	x.want(t, "unplugged", health.Warn, "is out of reach: there is no such folder")
	x.dir.err = nil
	x.pass(t, 11*time.Minute)
	x.want(t, "emptied", health.Warn, "is empty")
	x.dir.f, x.dir.err = file(100*hour), collect.ErrTooMany
	x.pass(t, 50*time.Minute)
	x.want(t, "too much to look through", health.Warn, "is out of reach: there are too many files to look through")
	x.dir.f, x.dir.err = nil, context.DeadlineExceeded // from SSH
	x.pass(t, 31*time.Minute)
	x.want(t, "its machine is off", health.Unknown, "is out of reach like its machine")
}

func TestLateness(t *testing.T) {
	const day = 24 * time.Hour
	for hours, want := range map[int]time.Duration{1: 2 * time.Hour, 24: 30 * time.Hour, 7 * 24: 7*day + 42*time.Hour, 31 * 24: 35 * day} {
		if got := (Check{Hours: hours}).late(); got != want {
			t.Errorf("every %d hours: late after %v, want %v", hours, got, want)
		}
	}
}

func TestCertificateRunsOut(t *testing.T) {
	now := time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)
	const day = 24 * time.Hour
	for _, c := range []struct {
		lasts, left time.Duration
		want        string
	}{
		{90 * day, 29 * day, "behind a login"}, // renewed at 30 days
		{90 * day, 13*day + time.Hour, "has a certificate that runs out in 13 days"},
		{6 * day, 2 * day, "behind a login"},
		{6 * day, 5 * time.Hour, "has a certificate that runs out in 5 hours"},
		{398 * day, 20 * day, "behind a login"},
	} {
		cert := &x509.Certificate{NotBefore: now.Add(c.left - c.lasts), NotAfter: now.Add(c.left)}
		f := Check{By: "a"}.judgeReply(reply{by: "a", code: 401, cert: cert}, nil, now)
		if f.note != c.want || f.level != health.Warn == (c.want != "behind a login") {
			t.Errorf("%v of %v left: got %v %q, want %q", c.left, c.lasts, f.level, f.note, c.want)
		}
	}
}

func TestBadCertificate(t *testing.T) {
	s := httptest.NewTLSServer(page(401, ""))
	t.Cleanup(s.Close)
	s.Config.ErrorLog = slog.NewLogLogger(slog.DiscardHandler, slog.LevelError)
	r, err := knock(t.Context(), s.URL)
	if f := (Check{By: "127.0.0.1"}).judgeReply(r, err, time.Now()); f.level != health.Warn || f.note != "has a certificate that can't be trusted" {
		t.Errorf("got %v %q", f.level, f.note)
	}
	if err := refuse(r, err); err == nil || !strings.Contains(err.Error(), "its certificate can't be trusted (x509: ") {
		t.Errorf("got %v", err)
	}
}

func TestTidy(t *testing.T) {
	login := Check{ID: "a", Kind: watched.KindLogin, URL: "photos.example.com/x", Path: "/left/over", Newest: &collect.File{}}
	if err := login.tidy(); err != nil {
		t.Fatal(err)
	}
	if want := (Check{ID: "a", Kind: watched.KindLogin, Name: "photos.example.com", URL: "https://photos.example.com/x"}); login != want {
		t.Errorf("got %+v", login)
	}
	for _, c := range []Check{
		{Kind: watched.KindLogin, URL: "https://a"},
		{ID: "a", Kind: "other"},
		{ID: "a", Kind: watched.KindLogin},
		{ID: "a", Kind: watched.KindLogin, URL: "ftp://a"},
		{ID: "a", Kind: watched.KindLogin, URL: "https://me:secret@example.com"},
		{ID: "a", Kind: watched.KindBackup, Path: "backup", Hours: 24},
		{ID: "a", Kind: watched.KindBackup, Path: "/backup"},
		{ID: "a", Kind: watched.KindBackup, Path: "/backup", Hours: maxHours + 1},
	} {
		if err := c.tidy(); err == nil {
			t.Errorf("took %+v", c)
		}
	}
}

func TestPutAndDelete(t *testing.T) {
	x := newTest(t)
	x.dir.f = &collect.File{Name: "a.zip", Modified: x.at}
	for _, id := range []string{"a", "b", "a"} {
		if err := x.Put(t.Context(), Check{ID: id, Kind: watched.KindBackup, Host: "server", Path: "/srv", Hours: 24}); err != nil {
			t.Fatal(err)
		}
	}
	x.start(t)
	ids := func() []string {
		var out []string
		for _, c := range x.List() {
			out = append(out, c.ID)
		}
		return out
	}
	if got := ids(); !slices.Equal(got, []string{"a", "b"}) {
		t.Errorf("saved %v", got)
	}
	if err := x.Look(t.Context(), "b"); err != nil || x.List()[1].CheckedAt != x.at {
		t.Errorf("looking now: %v, %+v", err, x.List()[1])
	}
	if err := errors.Join(x.Delete("a"), x.Delete("b")); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(x.Delete("a"), ErrNotFound) || !errors.Is(x.Look(t.Context(), "a"), ErrNotFound) {
		t.Error("it is still there")
	}
	if x.start(t); len(x.List()) != 0 || len(x.Items()) != 0 {
		t.Error("deleting was not saved")
	}
}

func TestForbiddenSaysNothing(t *testing.T) {
	r := reply{code: 403}
	if f := (Check{By: "a"}).judgeReply(r, nil, time.Now()); f.level != health.Unknown || !strings.Contains(f.note, "can't be told") {
		t.Errorf("got %v %q", f.level, f.note)
	}
	if err := refuse(r, nil); err == nil || !strings.Contains(err.Error(), "403") {
		t.Errorf("got %v", err)
	}
}

func TestCutShort(t *testing.T) {
	x := newTest(t)
	x.dir.f = &collect.File{Name: "db-2026-01-01.gz", Modified: x.at.Add(-time.Hour), Size: 4 << 20}
	if err := x.Put(t.Context(), Check{ID: "a", Kind: watched.KindBackup, Host: "server", Path: "/srv", Hours: 24}); err != nil {
		t.Fatal(err)
	}
	look := func(name string, age time.Duration, size int64) Public {
		t.Helper()
		x.at = x.at.Add(24 * time.Hour)
		x.dir.f = &collect.File{Name: name, Modified: x.at.Add(-age), Size: size}
		if err := x.Look(t.Context(), "a"); err != nil {
			t.Fatal(err)
		}
		return x.List()[0]
	}
	for _, c := range []struct {
		name string
		age  time.Duration
		size int64
		want health.Level
	}{
		{"db-2026-01-02.gz", time.Hour, 3 << 20, health.OK},
		{"db-2026-01-03.gz", time.Minute, 5, health.OK}, // still being written
		{"db-2026-01-04.gz", time.Hour, 5, health.Warn},
		{"db-2026-01-05.gz", time.Hour, 6, health.Warn}, // as small as the one before
		{"changes-2026-01-06.gz", time.Hour, 5, health.OK},
		{"db-2026-01-07.gz", time.Hour, 3 << 20, health.OK},
	} {
		if got := look(c.name, c.age, c.size); got.Level != c.want {
			t.Errorf("%s: %v %q, want %v", c.name, got.Level, got.Note, c.want)
		}
	}
	look("db-2026-01-08.gz", time.Hour, 5)
	x.start(t)
	if err := x.Look(t.Context(), "a"); err != nil || x.List()[0].Level != health.Warn {
		t.Errorf("forgotten after a restart: %v %+v", err, x.List()[0])
	}
	if err := x.Put(t.Context(), x.List()[0].Check); err != nil || x.List()[0].Level != health.OK {
		t.Errorf("saved again: %v %+v", err, x.List()[0])
	}
}
