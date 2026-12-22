package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/lostb053/Argus100/agent/internal/api"
	"github.com/lostb053/Argus100/agent/internal/config"
	"github.com/lostb053/Argus100/agent/internal/services"
)

// client talks to the agent running on this machine.
type client struct {
	base  string
	token string
	http  *http.Client
}

func newClient(cfg *config.Config) *client {
	return &client{base: "http://" + localAddress(cfg.Listen), token: cfg.Token, http: &http.Client{Timeout: 15 * time.Minute}}
}

// localAddress picks the loopback address if the agent listens there.
func localAddress(listen []string) string {
	pick := ""
	for _, l := range listen {
		host, port, err := net.SplitHostPort(l)
		if err != nil {
			continue
		}
		ip := net.ParseIP(host)
		if host == "" || (ip != nil && (ip.IsUnspecified() || ip.IsLoopback())) {
			if ip == nil || ip.IsUnspecified() {
				host = "127.0.0.1"
			}
			return net.JoinHostPort(host, port)
		}
		if pick == "" {
			pick = l
		}
	}
	return pick
}

func (c *client) send(method, path, kind string, body io.Reader) (*http.Response, error) {
	req, err := http.NewRequestWithContext(context.Background(), method, c.base+path, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	if kind != "" {
		req.Header.Set("Content-Type", kind)
	}
	res, err := c.http.Do(req)
	if errors.Is(err, syscall.ECONNREFUSED) || errors.Is(err, syscall.Errno(10061)) { // the second is Windows'
		return nil, fmt.Errorf("no agent is running at %s", c.base)
	}
	if err != nil {
		return nil, err
	}
	if res.StatusCode < 300 {
		return res, nil
	}
	defer func() { _ = res.Body.Close() }()
	var in struct{ Error string }
	if json.NewDecoder(io.LimitReader(res.Body, 64<<10)).Decode(&in) != nil || in.Error == "" {
		in.Error = "the agent answered " + res.Status
	}
	return nil, errors.New(in.Error)
}

// do sends in as JSON, unless it is nil, and reads the answer into out.
func (c *client) do(method, path string, in, out any) error {
	var body io.Reader
	kind := ""
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body, kind = bytes.NewReader(b), "application/json"
	}
	res, err := c.send(method, (&url.URL{Path: path}).EscapedPath(), kind, body)
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	if out == nil {
		return nil
	}
	return json.NewDecoder(res.Body).Decode(out)
}

func (c *client) status() (api.Status, error) {
	var st api.Status
	return st, c.do("GET", "/v1/status", nil, &st)
}

// catalog is the answer of GET /v1/services.
type catalog struct {
	Hosts    []services.Host
	Services []services.Public
}

func (c *client) list() (catalog, error) {
	var l catalog
	return l, c.do("GET", "/v1/services", nil, &l)
}

func (l catalog) hostName(id string) string {
	if i := slices.IndexFunc(l.Hosts, func(h services.Host) bool { return h.ID == id }); i >= 0 {
		return l.Hosts[i].Name
	}
	return id
}

func (l catalog) host(name string) (services.Host, error) {
	return byName(l.Hosts, name, func(h services.Host) (string, string) { return h.ID, h.Name })
}

// byName finds an item by its name in any case, or by its ID.
func byName[T any](items []T, want string, names func(T) (id, name string)) (T, error) {
	var found []T
	for _, x := range items {
		id, name := names(x)
		if id == want {
			return x, nil
		}
		if strings.EqualFold(name, want) {
			found = append(found, x)
		}
	}
	var none T
	switch len(found) {
	case 0:
		return none, fmt.Errorf("there is no %q", want)
	case 1:
		return found[0], nil
	}
	ids := make([]string, len(found))
	for i, x := range found {
		ids[i], _ = names(x)
	}
	return none, fmt.Errorf("several are called %q; use an ID: %s", want, strings.Join(ids, ", "))
}

func newID() string {
	b := make([]byte, 5)
	_, _ = rand.Read(b) // never fails
	return hex.EncodeToString(b)
}

// download saves the answer in a new file only its owner can read.
func (c *client) download(path string, in any, to string) (int64, error) {
	b, err := json.Marshal(in)
	if err != nil {
		return 0, err
	}
	res, err := c.send("POST", path, "application/json", bytes.NewReader(b))
	if err != nil {
		return 0, err
	}
	defer func() { _ = res.Body.Close() }()
	f, err := os.OpenFile(to, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600) //nolint:gosec // the file the user named
	if err != nil {
		return 0, err
	}
	n, err := io.Copy(f, res.Body)
	if err = errors.Join(err, f.Close()); err != nil {
		_ = os.Remove(to)
	}
	return n, err
}

// upload streams the file, which may be large.
func (c *client) upload(path string, file io.Reader, password string) error {
	r, w := io.Pipe()
	form := multipart.NewWriter(w)
	go func() {
		err := form.WriteField("password", password)
		if err == nil {
			var part io.Writer
			if part, err = form.CreateFormFile("file", "backup.zip"); err == nil {
				_, err = io.Copy(part, file)
			}
		}
		w.CloseWithError(errors.Join(err, form.Close()))
	}()
	res, err := c.send("POST", path, form.FormDataContentType(), r)
	if err != nil {
		return err
	}
	return res.Body.Close()
}
