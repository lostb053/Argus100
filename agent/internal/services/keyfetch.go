package services

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
)

// KeyResult says how fetching one service's key went.
type KeyResult struct {
	Service string `json:"service"`
	Name    string `json:"name"`
	Found   bool   `json:"found"`
	Message string `json:"message"`
}

// FetchKeys reads API keys straight out of the services: from their config
// files on this machine, or from their web pages, first without logging in and
// then with the given login. The login is not stored, except for AdGuard Home
// and Navidrome, whose key it is. Without a list of IDs in only, all of them
// get to see it.
func (m *Monitor) FetchKeys(ctx context.Context, user, pass string, onlyMissing bool, only []string) ([]KeyResult, error) {
	d := m.store.snapshot()
	var targets []Service
	for _, s := range d.Services {
		if t, _ := typeByID(s.Type); t.Fetch && (!onlyMissing || !UsableKey(s.APIKey)) && (only == nil || slices.Contains(only, s.ID)) {
			targets = append(targets, s)
		}
	}
	results := make([]KeyResult, len(targets))
	keys := make([]string, len(targets))
	bases := make([]string, len(targets))
	var wg sync.WaitGroup
	for i, s := range targets {
		wg.Go(func() {
			results[i] = KeyResult{Service: s.ID, Name: s.Name}
			keys[i], bases[i], results[i].Message = m.fetchKey(ctx, s, d.host(s.Host), user, pass)
		})
	}
	wg.Wait()
	m.keysFromProwlarr(ctx, d, targets, keys, results)
	found := map[string]string{}
	for i, k := range keys {
		if results[i].Found = UsableKey(k); results[i].Found {
			found[targets[i].ID] = k
		}
	}
	return results, m.store.setKeys(found)
}

func (m *Monitor) fetchKey(ctx context.Context, s Service, h *Host, user, pass string) (key, base, message string) {
	if h != nil && isThisMachine(*h) {
		if k := localKey(s); UsableKey(k) {
			return k, "", "read from its config file"
		}
	}
	st, base := m.check(ctx, s, h)
	if !st.Online {
		return "", "", "offline right now"
	}
	jar, _ := cookiejar.New(nil) // never fails without options
	f := &fetcher{ctx: ctx, base: base, user: user, pass: pass, client: keyClient(jar)}
	defer f.client.CloseIdleConnections()
	key, err := f.fetch(s.Type)
	switch {
	case err != nil:
		return "", base, shortError(err)
	case UsableKey(key):
		return key, base, "key saved"
	case user == "":
		return "", base, "needs a login"
	}
	return "", base, "the login did not work"
}

// keysFromProwlarr fills in Sonarr and Radarr keys that were not found:
// Prowlarr knows the keys of the apps it syncs to.
func (m *Monitor) keysFromProwlarr(ctx context.Context, d list, targets []Service, keys []string, results []KeyResult) {
	var missing []int
	fresh := map[string]string{}
	for i, s := range targets {
		if UsableKey(keys[i]) {
			fresh[s.ID] = keys[i]
		} else if s.Type == "sonarr" || s.Type == "radarr" {
			missing = append(missing, i)
		}
	}
	if len(missing) == 0 {
		return
	}
	for _, p := range d.Services {
		key := p.APIKey
		if k := fresh[p.ID]; k != "" {
			key = k
		}
		if p.Type != "prowlarr" || !UsableKey(key) {
			continue
		}
		st, base := m.check(ctx, p, d.host(p.Host))
		if !st.Online {
			continue
		}
		known := prowlarrApps(&fetcher{ctx: ctx, base: base, client: keyClient(nil)}, key)
		for _, i := range missing {
			if k := known[strconv.Itoa(targets[i].Port)+targets[i].Path]; UsableKey(k) {
				keys[i], results[i].Message = k, "key saved (from Prowlarr)"
			}
		}
	}
}

// errElsewhere means that a service answered with a redirect to another computer.
var errElsewhere = errors.New("it redirects to another address, which must not get the login or key")

// keyClient sends logins and keys, so it follows a redirect only on the same
// computer, and never from HTTPS to plain HTTP.
func keyClient(jar http.CookieJar) *http.Client {
	c := newClient(jar)
	c.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		last := via[len(via)-1].URL
		if !strings.EqualFold(req.URL.Hostname(), last.Hostname()) || last.Scheme == "https" && req.URL.Scheme != "https" {
			return errElsewhere
		}
		if len(via) >= 10 {
			return errors.New("it redirects in circles")
		}
		return nil
	}
	return c
}

// fetcher talks to one service, keeping its session cookies.
type fetcher struct {
	ctx              context.Context //nolint:containedctx // lives for one fetch only
	base, user, pass string
	client           *http.Client
}

// maxPage bounds how much of a page is read.
const maxPage = 4 << 20

func (f *fetcher) do(method, path string, body io.Reader, headers map[string]string) (int, string, error) {
	req, err := http.NewRequestWithContext(f.ctx, method, f.base+path, body)
	if err != nil {
		return 0, "", err
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := f.client.Do(req)
	if err != nil {
		return 0, "", err
	}
	defer func() { _ = resp.Body.Close() }()
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxPage))
	return resp.StatusCode, string(b), err
}

func (f *fetcher) postForm(path string, form url.Values) error {
	_, _, err := f.do(http.MethodPost, path, strings.NewReader(form.Encode()), map[string]string{"Content-Type": "application/x-www-form-urlencoded"})
	return err
}

func (f *fetcher) fetch(kind string) (string, error) {
	switch kind {
	case "sonarr", "radarr", "prowlarr":
		return f.arr()
	case "sabnzbd":
		return f.sab()
	case "jellyfin":
		return f.jellyfin()
	case "adguard":
		return f.login("/control/status", func(code int, _ string) bool { return code == http.StatusOK })
	case "navidrome":
		return f.navidrome()
	}
	return "", nil
}

var arrKey = regexp.MustCompile(`apiKey["']?\s*[:=]\s*["']([A-Za-z0-9]{20,})["']`)

// arr reads the key that Sonarr, Radarr and Prowlarr hand to their web page.
func (f *fetcher) arr() (string, error) {
	read := func() (string, error) {
		for _, p := range []string{"/initialize.json", "/initialize.js"} {
			code, body, err := f.do(http.MethodGet, p, nil, nil)
			if err != nil {
				return "", err
			}
			if m := arrKey.FindStringSubmatch(body); code == http.StatusOK && m != nil {
				return m[1], nil
			}
		}
		return "", nil
	}
	if k, err := read(); k != "" || err != nil || f.user == "" {
		return k, err
	}
	if err := f.postForm("/login?returnUrl=%2F", url.Values{"username": {f.user}, "password": {f.pass}, "rememberMe": {"true"}}); err != nil {
		return "", err
	}
	if k, err := read(); k != "" || err != nil {
		return k, err
	}
	// Newer versions leave the key out of that page; the settings still have it.
	for _, v := range []string{"v3", "v1"} {
		code, body, err := f.do(http.MethodGet, "/api/"+v+"/config/host", nil, map[string]string{"X-Requested-With": "XMLHttpRequest"})
		if err != nil {
			return "", err
		}
		var c struct{ APIKey string }
		if code == http.StatusOK && json.Unmarshal([]byte(body), &c) == nil && c.APIKey != "" {
			return c.APIKey, nil
		}
	}
	return "", nil
}

var sabKeys = []*regexp.Regexp{
	regexp.MustCompile(`id=["']apikey(?:_display)?["'][^>]*value=["']([a-f0-9]{32})["']`),
	regexp.MustCompile(`value=["']([a-f0-9]{32})["'][^>]*id=["']apikey(?:_display)?["']`),
	regexp.MustCompile(`name=["']apikey["'][^>]*value=["']([a-f0-9]{32})["']`),
}

// sab reads the key SABnzbd shows under Config > General.
func (f *fetcher) sab() (string, error) {
	read := func() (string, error) {
		code, body, err := f.do(http.MethodGet, "/config/general/", nil, nil)
		if err != nil || code != http.StatusOK {
			return "", err
		}
		for _, re := range sabKeys {
			if m := re.FindStringSubmatch(body); m != nil {
				return m[1], nil
			}
		}
		return "", nil
	}
	if k, err := read(); k != "" || err != nil || f.user == "" {
		return k, err
	}
	// No trailing slash: a redirect would turn the POST into a GET.
	if err := f.postForm("/login", url.Values{"username": {f.user}, "password": {f.pass}, "remember_me": {"1"}}); err != nil {
		return "", err
	}
	return read()
}

// jellyfin logs in, then reuses or creates an API key named "Argus".
func (f *fetcher) jellyfin() (string, error) {
	if f.user == "" {
		return "", nil
	}
	login, err := json.Marshal(map[string]string{"Username": f.user, "Pw": f.pass})
	if err != nil {
		return "", err
	}
	code, body, err := f.do(http.MethodPost, "/Users/AuthenticateByName", bytes.NewReader(login), map[string]string{
		"Content-Type":  "application/json",
		"Authorization": `MediaBrowser Client="Argus", Device="argus-agent", DeviceId="argus-agent", Version="1"`,
	})
	if err != nil || code != http.StatusOK {
		return "", err
	}
	var session struct{ AccessToken string }
	if err := json.Unmarshal([]byte(body), &session); err != nil || session.AccessToken == "" {
		return "", err
	}
	// Jellyfin 12 no longer takes X-Emby-Token by default.
	auth := map[string]string{"Authorization": `MediaBrowser Token="` + session.AccessToken + `"`}
	existing := func() (string, error) {
		code, body, err := f.do(http.MethodGet, "/Auth/Keys", nil, auth)
		if err != nil {
			return "", err
		}
		if code != http.StatusOK {
			return "", errors.New("needs an administrator's login")
		}
		var list struct {
			Items []struct{ AppName, AccessToken string }
		}
		if err := json.Unmarshal([]byte(body), &list); err != nil {
			return "", err
		}
		for _, k := range list.Items {
			if k.AppName == "Argus" {
				return k.AccessToken, nil
			}
		}
		return "", nil
	}
	if k, err := existing(); k != "" || err != nil {
		return k, err
	}
	if _, _, err := f.do(http.MethodPost, "/Auth/Keys?app=Argus", nil, auth); err != nil {
		return "", err
	}
	return existing()
}

// login checks a login that is itself the key.
func (f *fetcher) login(path string, ok func(code int, body string) bool) (string, error) {
	if f.user == "" {
		return "", nil
	}
	req, err := http.NewRequestWithContext(f.ctx, http.MethodGet, f.base+path, nil)
	if err != nil {
		return "", err
	}
	req.SetBasicAuth(f.user, f.pass)
	resp, err := f.client.Do(req)
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, maxPage))
	if !ok(resp.StatusCode, string(b)) {
		return "", nil
	}
	return f.user + ":" + f.pass, nil
}

func (f *fetcher) navidrome() (string, error) {
	q := url.Values{"u": {f.user}, "p": {"enc:" + fmt.Sprintf("%x", f.pass)}, "v": {"1.16.1"}, "c": {"argus-agent"}, "f": {"json"}}
	return f.login("/rest/ping.view?"+q.Encode(), func(code int, body string) bool {
		var r struct {
			Response struct{ Status string } `json:"subsonic-response"`
		}
		return code == http.StatusOK && json.Unmarshal([]byte(body), &r) == nil && r.Response.Status == "ok"
	})
}

// prowlarrApps returns the keys Prowlarr has for its apps, by port and path.
func prowlarrApps(f *fetcher, key string) map[string]string {
	out := map[string]string{}
	code, body, err := f.do(http.MethodGet, "/api/v1/applications", nil, map[string]string{"X-Api-Key": key})
	if err != nil || code != http.StatusOK {
		return out
	}
	var apps []struct {
		Fields []struct {
			Name  string
			Value any
		}
	}
	if json.Unmarshal([]byte(body), &apps) != nil {
		return out
	}
	for _, a := range apps {
		v := map[string]string{}
		for _, field := range a.Fields {
			if s, ok := field.Value.(string); ok {
				v[field.Name] = s
			}
		}
		if u, err := url.Parse(v["baseUrl"]); err == nil && u.Port() != "" {
			out[u.Port()+strings.TrimRight(u.Path, "/")] = v["apiKey"]
		}
	}
	return out
}

// shortError drops the URL from an HTTP error: it may hold a login.
func shortError(err error) string {
	var ue *url.Error
	if errors.As(err, &ue) {
		err = ue.Err
	}
	return err.Error()
}
