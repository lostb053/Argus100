package services

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/lostb053/Argus100/agent/internal/data"
	"github.com/lostb053/Argus100/agent/internal/health"
)

const (
	checkEvery   = time.Minute
	checkTimeout = 10 * time.Second
	// downAfter is how many checks in a row must fail before a service counts
	// as down, so one lost packet is not an alert.
	downAfter = 2
	// downFor keeps extra checks after a change from adding up to an alert.
	downFor     = 30 * time.Second
	keepHistory = 30 * 24 * time.Hour
	buckets     = 24
)

// Status is how a service is doing.
type Status struct {
	Online bool `json:"online"`
	// Down is set once enough checks in a row have failed.
	Down      bool      `json:"down"`
	CheckedAt time.Time `json:"checkedAt"`
	HTTPCode  int       `json:"httpCode,omitempty"`
	LatencyMs int64     `json:"latencyMs,omitempty"`
	Via       string    `json:"via,omitempty"` // the address label it answered on
	Error     string    `json:"error,omitempty"`
	// Certificate says what is wrong with it, for one that answers all the same.
	Certificate string `json:"certificate,omitempty"`
	// FailedAt is when the first of the failed checks in a row was.
	FailedAt time.Time `json:"-"`
	failures int
}

// Uptime is the share of checks that succeeded, from 0 to 1. The fields match
// History.Summary in the Argus app; null means no data.
type Uptime struct {
	Day   *float64 `json:"day"`
	Week  *float64 `json:"week"`
	Month *float64 `json:"month"`
	// Buckets covers the last 24 hours, oldest first.
	Buckets []*float64 `json:"buckets"`
	// Levels say how good each of them is, so that everything shows the same colour.
	Levels []health.Level `json:"levels"`
}

// Monitor checks every service once a minute and keeps the history.
type Monitor struct {
	store  *Store
	db     *data.DB
	log    *slog.Logger
	client *http.Client
	// lax takes any certificate. It only ever asks for a front page, and never
	// sends a key.
	lax *http.Client
	now func() time.Time

	mu     sync.RWMutex
	status map[string]Status
	about  map[string]About
	pruned time.Time

	refresh chan struct{}
	changed chan struct{}
}

// NewMonitor returns a monitor that keeps its history in db.
func NewMonitor(store *Store, db *data.DB, log *slog.Logger) *Monitor {
	client, lax := newClient(nil), newClient(nil)
	// An answer is an answer: following a redirect could test another server.
	stay := func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	client.CheckRedirect, lax.CheckRedirect = stay, stay
	lax.Transport.(*http.Transport).TLSClientConfig = &tls.Config{InsecureSkipVerify: true} //nolint:gosec // see Monitor.lax
	return &Monitor{store: store, db: db, log: log, now: time.Now, status: map[string]Status{}, about: map[string]About{}, client: client, lax: lax,
		refresh: make(chan struct{}, 1), changed: make(chan struct{}, 1)}
}

func newClient(jar http.CookieJar) *http.Client {
	return &http.Client{
		Timeout: checkTimeout,
		Jar:     jar,
		Transport: &http.Transport{
			DialContext:           (&net.Dialer{Timeout: 4 * time.Second}).DialContext,
			TLSHandshakeTimeout:   4 * time.Second,
			ResponseHeaderTimeout: 6 * time.Second,
			MaxIdleConnsPerHost:   1,
			IdleConnTimeout:       90 * time.Second,
		},
	}
}

// Run checks every service each minute until ctx is cancelled.
func (m *Monitor) Run(ctx context.Context) {
	ticker := time.NewTicker(checkEvery)
	defer ticker.Stop()
	for {
		m.CheckAll(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		case <-m.refresh:
		}
	}
}

// Refresh has every service checked soon, for example after a change.
func (m *Monitor) Refresh() { signal(m.refresh) }

// Changed gets a value whenever a service went down or came back.
func (m *Monitor) Changed() <-chan struct{} { return m.changed }

func signal(c chan<- struct{}) {
	select {
	case c <- struct{}{}:
	default: // already due
	}
}

// CheckAll checks every service now.
func (m *Monitor) CheckAll(ctx context.Context) {
	d := m.store.snapshot()
	results := make([]Status, len(d.Services))
	var wg sync.WaitGroup
	limit := make(chan struct{}, 8)
	for i, s := range d.Services {
		wg.Go(func() {
			limit <- struct{}{}
			defer func() { <-limit }()
			var base string
			if results[i], base = m.check(ctx, s, d.host(s.Host)); results[i].Online && results[i].Certificate == "" {
				m.askAbout(ctx, s, base)
			}
			results[i] = s.judge(results[i])
		})
	}
	wg.Wait()
	if ctx.Err() != nil {
		return // shutting down: these failures mean nothing
	}
	m.record(d.Services, results)
}

func (d list) host(id string) *Host {
	if i := slices.IndexFunc(d.Hosts, func(h Host) bool { return h.ID == id }); i >= 0 {
		return &d.Hosts[i]
	}
	return nil
}

// judge counts an error of the server as not being up, unless that is how the
// service is meant to answer: a proxy still answers for one that has crashed.
// Anything else, such as asking for a login, shows that it runs.
func (s *Service) judge(st Status) Status {
	if st.Online && st.HTTPCode >= http.StatusInternalServerError && !s.AnyAnswer {
		st.Online, st.Error = false, strings.TrimSpace(fmt.Sprintf("error %d %s", st.HTTPCode, http.StatusText(st.HTTPCode)))
	}
	return st
}

// check asks for the service's front page. Any HTTP answer at all counts as
// online here; see judge. It also returns the base URL that answered.
func (m *Monitor) check(ctx context.Context, s Service, h *Host) (Status, string) {
	st := Status{CheckedAt: m.now(), Error: "no machine set"}
	if h == nil {
		return st, ""
	}
	for _, a := range h.Addresses {
		base := s.baseURL(a.Address)
		start := time.Now()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/", nil)
		if err != nil {
			st.Error = err.Error()
			continue
		}
		resp, err := m.client.Do(req)
		bad := ""
		var cert *tls.CertificateVerificationError
		if errors.As(err, &cert) {
			// Whether it can be trusted is one thing, whether it runs another.
			bad = Distrust(cert)
			start = time.Now()
			resp, err = m.lax.Do(req.Clone(ctx))
		}
		if err != nil {
			st.Error = shortError(err)
			continue
		}
		_, _ = io.CopyN(io.Discard, resp.Body, 64<<10) // lets the connection be reused
		_ = resp.Body.Close()
		st.Online, st.Error, st.HTTPCode, st.Certificate = true, "", resp.StatusCode, bad
		st.LatencyMs = time.Since(start).Milliseconds()
		if st.Via = a.Label; st.Via == "" {
			st.Via = a.Address
		}
		return st, base
	}
	return st, ""
}

// Distrust says in words what is wrong with a certificate: it "ran out" or it
// "can't be trusted".
func Distrust(err *tls.CertificateVerificationError) string {
	var invalid x509.CertificateInvalidError
	if errors.As(err, &invalid) && invalid.Reason == x509.Expired {
		return "ran out"
	}
	return "can't be trusted"
}

// Check checks one service now, out of its turn. That it is online counts at
// once; the rest is up to the next round. It is not part of the history.
func (m *Monitor) Check(ctx context.Context, id string) (online bool) {
	d := m.store.snapshot()
	i := slices.IndexFunc(d.Services, func(s Service) bool { return s.ID == id })
	if i < 0 {
		return false
	}
	st, _ := m.check(ctx, d.Services[i], d.host(d.Services[i].Host))
	st = d.Services[i].judge(st)
	if st.Online {
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.status[id].Down {
			signal(m.changed)
		}
		m.status[id] = st
	}
	return st.Online
}

func (m *Monitor) record(list []Service, results []Status) {
	m.mu.Lock()
	defer m.mu.Unlock()
	next := make(map[string]Status, len(list))
	for i, s := range list {
		st, prev := results[i], m.status[s.ID]
		if !st.Online {
			st.failures, st.FailedAt = prev.failures+1, prev.FailedAt
			if prev.failures == 0 {
				st.FailedAt = st.CheckedAt
			}
			st.Down = st.failures >= downAfter && st.CheckedAt.Sub(st.FailedAt) >= downFor
		}
		if st.Down != prev.Down {
			signal(m.changed)
			m.log.Info("service changed", "service", s.Name, "down", st.Down, "err", st.Error)
		}
		next[s.ID] = st
	}
	m.status = next
	if err := m.save(next); err != nil {
		m.log.Error("uptime write", "err", err)
	}
	if now := m.now(); now.Sub(m.pruned) > 24*time.Hour {
		m.pruned = now
		if _, err := m.db.Exec(`DELETE FROM checks WHERE at < ?`, now.Add(-keepHistory).Unix()); err != nil {
			m.log.Error("uptime prune", "err", err)
		}
	}
}

// save adds one round of checks, in one transaction to spare the disk.
func (m *Monitor) save(round map[string]Status) error {
	tx, err := m.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }() // does nothing after Commit
	for id, st := range round {
		if _, err := tx.Exec(`INSERT OR REPLACE INTO checks (service, at, up, took_ms) VALUES (?, ?, ?, ?)`,
			id, st.CheckedAt.Unix(), st.Online, st.LatencyMs); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// uptimes works out every service's uptime in one pass over the history.
func (m *Monitor) uptimes(ctx context.Context) (map[string]Uptime, error) {
	now := m.now()
	day, week := now.Add(-24*time.Hour).Unix(), now.Add(-7*24*time.Hour).Unix()
	const span = 24 * 3600 / buckets
	// Bucket -1 is anything older than a day.
	rows, err := m.db.QueryContext(ctx, `
		SELECT service, CASE WHEN at > ?1 THEN MIN((at - ?1 - 1) / ?2, ?3) ELSE -1 END AS bucket, at > ?4, COUNT(*), SUM(up)
		FROM checks WHERE at > ?5 GROUP BY 1, 2, 3`,
		day, span, buckets-1, week, now.Add(-keepHistory).Unix())
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	type sums struct{ day, week, month [2]int64 }
	totals := map[string]*sums{}
	out := map[string]Uptime{}
	for rows.Next() {
		var id string
		var bucket int
		var inWeek bool
		var n, up int64
		if err := rows.Scan(&id, &bucket, &inWeek, &n, &up); err != nil {
			return nil, err
		}
		t := totals[id]
		if t == nil {
			t = &sums{}
			totals[id] = t
			out[id] = Uptime{Buckets: make([]*float64, buckets)}
		}
		add := func(s *[2]int64) { s[0] += n; s[1] += up }
		add(&t.month)
		if inWeek {
			add(&t.week)
		}
		if bucket >= 0 {
			add(&t.day)
			out[id].Buckets[bucket] = ratio([2]int64{n, up})
		}
	}
	for id, t := range totals {
		u := out[id]
		u.Day, u.Week, u.Month = ratio(t.day), ratio(t.week), ratio(t.month)
		u.Levels = make([]health.Level, len(u.Buckets))
		for i, b := range u.Buckets {
			u.Levels[i] = health.ShareLevel(b)
		}
		out[id] = u
	}
	return out, rows.Err()
}

func ratio(s [2]int64) *float64 {
	if s[0] == 0 {
		return nil
	}
	r := float64(s[1]) / float64(s[0])
	return &r
}

// Public is a service as clients see it: without its key.
type Public struct {
	Service
	HasKey bool    `json:"hasKey"`
	Status *Status `json:"status,omitempty"`
	Uptime *Uptime `json:"uptime,omitempty"`
}

// List is the body of GET /v1/services.
type List struct {
	Hosts    []Host   `json:"hosts"`
	Services []Public `json:"services"`
	// KeysShared says whether GET /v1/keys has something to offer.
	KeysShared bool `json:"keysShared"`
}

// List returns the hosts and services with their state and uptime.
func (m *Monitor) List(ctx context.Context) (*List, error) {
	up, err := m.uptimes(ctx)
	if err != nil {
		return nil, err
	}
	l := m.Now()
	for i := range l.Services {
		if u, ok := up[l.Services[i].ID]; ok {
			l.Services[i].Uptime = &u
		}
	}
	return l, nil
}

// Now is List without the uptime, which takes a look through the history.
func (m *Monitor) Now() *List {
	d := m.store.snapshot()
	l := &List{Hosts: d.Hosts, Services: make([]Public, len(d.Services)), KeysShared: d.ShareKeys}
	if l.Hosts == nil {
		l.Hosts = []Host{}
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	for i, s := range d.Services {
		p := Public{Service: s, HasKey: UsableKey(s.APIKey)}
		p.APIKey = ""
		if st, ok := m.status[s.ID]; ok {
			p.Status = &st
		}
		l.Services[i] = p
	}
	return l
}

// Problems lists the services that are down.
func (m *Monitor) Problems() []health.Problem {
	d := m.store.snapshot()
	m.mu.RLock()
	defer m.mu.RUnlock()
	var out []health.Problem
	for _, s := range d.Services {
		if !m.status[s.ID].Down {
			continue
		}
		p := health.Problem{Key: "service:" + s.ID, Level: health.Crit, Text: s.Name + " is down"}
		if h := d.host(s.Host); h != nil {
			p.Host = h.Name
		}
		out = append(out, p)
	}
	return out
}
