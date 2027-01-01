// Package client asks the agent that runs on this computer.
package client

import (
	"bytes"
	"context"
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

// Client talks to the agent running on this machine.
type Client struct {
	Base  string // such as "http://127.0.0.1:7780"
	token string
	HTTP  *http.Client
}

// New returns a client for the agent with this config.
func New(cfg *config.Config) *Client {
	return &Client{Base: "http://" + localAddress(cfg.Listen), token: cfg.Token, HTTP: &http.Client{Timeout: 15 * time.Minute}}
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

func (c *Client) send(method, path, kind string, body io.Reader) (*http.Response, error) {
	req, err := http.NewRequestWithContext(context.Background(), method, c.Base+path, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	if kind != "" {
		req.Header.Set("Content-Type", kind)
	}
	res, err := c.HTTP.Do(req)
	if errors.Is(err, syscall.ECONNREFUSED) || errors.Is(err, syscall.Errno(10061)) { // the second is Windows'
		return nil, fmt.Errorf("no agent is running at %s", c.Base)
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

// Do sends in as JSON, unless it is nil, and reads the answer into out.
func (c *Client) Do(method, path string, in, out any) error {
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

// Status asks how everything is.
func (c *Client) Status() (api.Status, error) {
	var st api.Status
	return st, c.Do("GET", "/v1/status", nil, &st)
}

// Catalog is the answer of GET /v1/services.
type Catalog struct {
	Hosts    []services.Host
	Services []services.Public
}

// List asks for the services and where they run.
func (c *Client) List() (Catalog, error) {
	var l Catalog
	return l, c.Do("GET", "/v1/services", nil, &l)
}

// HostName returns the name of the host with this ID, or the ID itself.
func (l Catalog) HostName(id string) string {
	if i := slices.IndexFunc(l.Hosts, func(h services.Host) bool { return h.ID == id }); i >= 0 {
		return l.Hosts[i].Name
	}
	return id
}

// Host finds a host by its name or ID.
func (l Catalog) Host(name string) (services.Host, error) {
	return ByName(l.Hosts, name, func(h services.Host) (string, string) { return h.ID, h.Name })
}

// ByName finds an item by its name in any case, or by its ID.
func ByName[T any](items []T, want string, names func(T) (id, name string)) (T, error) {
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

// Download saves the answer in a new file only its owner can read.
func (c *Client) Download(path string, in any, to string) (int64, error) {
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

// Upload streams the file, which may be large.
func (c *Client) Upload(path string, file io.Reader, password string) error {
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
