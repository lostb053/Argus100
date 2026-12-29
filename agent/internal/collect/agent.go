package collect

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/lostb053/Argus100/agent/internal/pin"
)

// SourceAgent marks data read from another argus-agent running on the host.
const SourceAgent = "agent"

// maxAgentAnswer bounds how much of another agent's answer is read.
const maxAgentAnswer = 4 << 20

// Agent collects a host's metrics from an argus-agent running on it.
type Agent struct {
	url, token string
	client     *http.Client

	mu     sync.Mutex
	latest *Snapshot
}

// NewAgent returns a collector for the agent at baseURL, e.g. "https://server:7780".
// A token that the agent there made for this one names its certificate too, and
// is only ever sent encrypted.
func NewAgent(baseURL, token string) *Agent {
	token, fingerprint := pin.Split(token)
	transport := &http.Transport{
		DialContext:     (&net.Dialer{Timeout: 5 * time.Second}).DialContext,
		MaxIdleConns:    1,
		IdleConnTimeout: 2 * time.Minute,
	}
	if fingerprint != "" {
		transport.TLSClientConfig = pin.To(fingerprint)
		if rest, ok := strings.CutPrefix(baseURL, "http://"); ok {
			baseURL = "https://" + rest
		}
	}
	return &Agent{
		url:   strings.TrimRight(baseURL, "/") + "/v1/status",
		token: token,
		client: &http.Client{
			// Never follow a redirect: it could send the token elsewhere.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
			Transport:     transport,
		},
	}
}

// Source implements Collector.
func (*Agent) Source() string { return SourceAgent }

// Close implements Collector.
func (a *Agent) Close() error {
	a.client.CloseIdleConnections()
	return nil
}

// Collect implements Collector.
func (a *Agent) Collect(ctx context.Context) (*Snapshot, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+a.token)
	resp, err := a.client.Do(req)
	if err != nil {
		var op *net.OpError
		if errors.As(err, &op) && op.Op == "dial" {
			return nil, &stageError{stageDial, op}
		}
		return nil, fmt.Errorf("agent: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusUnauthorized:
		return nil, &stageError{stageAuth, errors.New("the agent refused the token")}
	case http.StatusForbidden:
		return nil, &stageError{stageAuth, errors.New("the agent there takes this token only over HTTPS; make one there with: argus-agent access agent NAME")}
	default:
		return nil, fmt.Errorf("agent: HTTP %d", resp.StatusCode)
	}
	var status struct {
		Hosts []Snapshot `json:"hosts"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxAgentAnswer)).Decode(&status); err != nil {
		return nil, fmt.Errorf("agent: unreadable answer: %w", err)
	}
	for i := range status.Hosts {
		s := &status.Hosts[i]
		if s.Source != SourceLocal {
			continue // something that agent reads elsewhere
		}
		if !s.OK {
			return nil, fmt.Errorf("agent: %s", s.Error)
		}
		a.mu.Lock()
		a.latest = s
		a.mu.Unlock()
		c := *s
		return &c, nil
	}
	return nil, errors.New("agent: it does not report its own machine (mode: local)")
}

// last returns what the agent last reported.
func (a *Agent) last() (Snapshot, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.latest == nil {
		return Snapshot{}, errors.New("agent: nothing reported yet")
	}
	return *a.latest, nil
}

// ReadDrives implements DriveReader with what the agent last reported.
func (a *Agent) ReadDrives(context.Context) ([]Drive, error) {
	s, err := a.last()
	if err == nil && s.DrivesError != "" {
		err = errors.New(s.DrivesError)
	}
	return slices.Clone(s.Drives), err
}

// ReadUnits implements UnitReader with what the agent last reported.
func (a *Agent) ReadUnits(context.Context) ([]Unit, error) {
	s, err := a.last()
	if err == nil && s.UnitsError != "" {
		err = errors.New(s.UnitsError)
	}
	return slices.Clone(s.Units), err
}
