// Package config loads and checks the agent's YAML config file.
package config

import (
	"bytes"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// TokenEnv overrides the token in the file, so it can be kept out of it.
const TokenEnv = "ARGUS_AGENT_TOKEN" //nolint:gosec // the name of a variable, not a credential

// DefaultPort is the agent's default listening port.
const DefaultPort = 7780

// Modes a host can be collected in.
const (
	ModeLocal = "local"
	ModeSSH   = "ssh"
	ModeAgent = "agent" // from an argus-agent running on the host
	ModeBoth  = "both"  // over SSH and from its agent, to compare the two
)

// Config is the whole config file.
type Config struct {
	Listen   []string      `yaml:"listen"`
	Token    string        `yaml:"token"`
	Interval time.Duration `yaml:"interval"`
	Timeout  time.Duration `yaml:"timeout"`
	// DataDir holds the database. Empty means the config file's folder.
	DataDir string `yaml:"data_dir"`
	Hosts   []Host `yaml:"hosts"`
}

// Folder is where the database is, for a config read from path.
func (c *Config) Folder(path string) string {
	if c.DataDir != "" {
		return c.DataDir
	}
	return filepath.Dir(path)
}

// Exists reports whether there is a file at path, or may be one.
func Exists(path string) bool {
	_, err := os.Stat(path)
	return !errors.Is(err, os.ErrNotExist)
}

// Host is one machine to report on.
type Host struct {
	Name string `yaml:"name"`
	Mode string `yaml:"mode"`
	SSH  *SSH   `yaml:"ssh"`
	// Agent holds connection details for modes agent and both.
	Agent *Agent `yaml:"agent"`
	// Watch names containers and services that should always be running.
	Watch []string `yaml:"watch"`
	// Docker lists the host's containers, whatever the switch on the page says.
	Docker bool `yaml:"docker"`
}

// watchName keeps names safe to pass to a shell and free of option dashes.
var watchName = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_@.:$-]*$`)

// Agent says how to reach another argus-agent.
type Agent struct {
	URL   string `yaml:"url"`
	Token string `yaml:"token"`
}

// SSH holds connection details for modes ssh and both.
type SSH struct {
	Address string `yaml:"address"`
	User    string `yaml:"user"`
	// Key is a file. Empty means the key was saved in the agent's database.
	Key        string `yaml:"key,omitempty"`
	KnownHosts string `yaml:"known_hosts,omitempty"`
}

// Load reads, defaults and validates the config at path.
func Load(path string) (*Config, error) {
	raw, err := os.ReadFile(path) //nolint:gosec // the path the operator passed with -config
	if err != nil {
		return nil, err
	}
	return Parse(raw)
}

// Parse decodes and validates a config document. Unknown keys are errors, so a
// typo does not silently fall back to a default.
func Parse(raw []byte) (*Config, error) {
	var c Config
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true)
	if err := dec.Decode(&c); err != nil {
		return nil, fmt.Errorf("config: %w", err)
	}
	if v := strings.TrimSpace(os.Getenv(TokenEnv)); v != "" {
		c.Token = v
	}
	c.applyDefaults()
	if err := c.validate(); err != nil {
		return nil, fmt.Errorf("config: %w", err)
	}
	return &c, nil
}

func (c *Config) applyDefaults() {
	if len(c.Listen) == 0 {
		c.Listen = []string{fmt.Sprintf("127.0.0.1:%d", DefaultPort)}
	}
	if c.Interval == 0 {
		c.Interval = 30 * time.Second
	}
	if c.Timeout == 0 {
		c.Timeout = 20 * time.Second
	}
	home, _ := os.UserHomeDir()
	for i := range c.Hosts {
		s := c.Hosts[i].SSH
		if s == nil {
			continue
		}
		if s.Address != "" && !strings.Contains(s.Address, ":") {
			s.Address += ":22"
		}
		if s.KnownHosts == "" && home != "" {
			s.KnownHosts = filepath.Join(home, ".ssh", "known_hosts")
		}
	}
}

func (c *Config) validate() error {
	var errs []error
	if len(c.Token) < 16 {
		errs = append(errs, fmt.Errorf("token must be at least 16 characters (set it in the file or in %s)", TokenEnv))
	}
	for _, l := range c.Listen {
		if _, _, err := net.SplitHostPort(l); err != nil {
			errs = append(errs, fmt.Errorf("listen %q: %w", l, err))
		}
	}
	if c.Interval < 5*time.Second {
		errs = append(errs, errors.New("interval must be at least 5s"))
	}
	if c.Timeout <= 0 || c.Timeout > c.Interval {
		errs = append(errs, errors.New("timeout must be positive and no longer than interval"))
	}
	if len(c.Hosts) == 0 {
		errs = append(errs, errors.New("no hosts configured"))
	}
	names := map[string]bool{}
	locals := 0
	for i, h := range c.Hosts {
		where := fmt.Sprintf("hosts[%d]", i)
		if h.Name == "" {
			errs = append(errs, fmt.Errorf("%s: name is required", where))
		} else if names[h.Name] {
			errs = append(errs, fmt.Errorf("%s: duplicate name %q", where, h.Name))
		}
		names[h.Name] = true
		switch h.Mode {
		case ModeLocal:
			locals++
		case ModeSSH, ModeAgent, ModeBoth:
		default:
			errs = append(errs, fmt.Errorf("%s: mode must be %s, %s, %s or %s", where, ModeLocal, ModeSSH, ModeAgent, ModeBoth))
			continue
		}
		if err := h.validateRoutes(); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", where, err))
		}
	}
	if locals > 1 {
		errs = append(errs, errors.New("only one host can be mode local"))
	}
	return errors.Join(errs...)
}

// UsesSSH reports whether the host is read over SSH.
func (h Host) UsesSSH() bool { return h.Mode == ModeSSH || h.Mode == ModeBoth }

// UsesAgent reports whether the host is read from an agent running on it.
func (h Host) UsesAgent() bool { return h.Mode == ModeAgent || h.Mode == ModeBoth }

// validateRoutes checks that exactly the settings the mode needs are there.
func (h Host) validateRoutes() error {
	var errs []error
	if h.Mode == ModeAgent && len(h.Watch) > 0 {
		errs = append(errs, errors.New("with mode agent, put watch in that agent's own config"))
	}
	for _, w := range h.Watch {
		if !watchName.MatchString(w) {
			errs = append(errs, fmt.Errorf("watch: %q is not a container or service name", w))
		}
	}
	switch s := h.SSH; {
	case !h.UsesSSH() && s != nil:
		errs = append(errs, fmt.Errorf("ssh settings given, but the mode is %s", h.Mode))
	case h.UsesSSH() && (s == nil || s.Address == "" || s.User == ""):
		errs = append(errs, fmt.Errorf("mode %s needs ssh.address and ssh.user", h.Mode))
	}
	switch a := h.Agent; {
	case !h.UsesAgent() && a != nil:
		errs = append(errs, fmt.Errorf("agent settings given, but the mode is %s", h.Mode))
	case h.UsesAgent() && (a == nil || a.Token == ""):
		errs = append(errs, fmt.Errorf("mode %s needs agent.url and agent.token", h.Mode))
	case h.UsesAgent():
		if u, err := url.Parse(a.URL); err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
			errs = append(errs, fmt.Errorf("agent.url %q is not an http(s) address", a.URL))
		}
	}
	return errors.Join(errs...)
}
