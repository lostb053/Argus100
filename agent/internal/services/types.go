// Package services keeps the list of services to watch, checks them, and keeps
// their uptime history. The list has the same shape as the Argus app's config,
// so the app can take it over as it is.
package services

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"slices"
	"strings"
)

// Address is one way to reach a host. The lowest priority is tried first.
type Address struct {
	Label    string `json:"label"`
	Address  string `json:"address"`
	Priority int    `json:"priority"`
	// SSID makes the Argus app prefer this address on that Wi-Fi. The agent
	// itself ignores it.
	SSID string `json:"ssid,omitempty"`
}

// Host is a machine that services run on.
type Host struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Addresses []Address `json:"addresses"`
}

// Service is something with a web address that should be up.
type Service struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Type   string `json:"type"`
	Host   string `json:"host"` // a Host's ID
	Scheme string `json:"scheme"`
	Port   int    `json:"port"`
	Path   string `json:"path"`
	// APIKey never leaves the agent in plain text; see Public.
	APIKey string `json:"apiKey,omitempty"`
	// KeepKey excludes the key from sharing with Argus.
	KeepKey bool `json:"keepKey,omitempty"`
	// AnyAnswer counts errors of the server itself, such as 502, as being up.
	AnyAnswer bool `json:"anyAnswer,omitempty"`
}

// Type is a kind of service the Argus app knows.
type Type struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	// KeyHint says what its API key is. Empty means it has none.
	KeyHint string `json:"keyHint,omitempty"`
	// Port and Path are the ones it has when freshly installed.
	Port int    `json:"port,omitempty"`
	Path string `json:"path,omitempty"`
	// ProxyPath is where it usually lives when set up behind a reverse proxy.
	ProxyPath string `json:"-"`
	// Shared means much other software uses this port as well.
	Shared bool `json:"-"`
	// Fetch means the agent can read the key from the service itself.
	Fetch bool `json:"fetch,omitempty"`
}

const (
	userPass = "username:password"
	apiKey   = "API key"
)

// Types mirrors ServiceType in the Argus app, except for the agent itself.
var Types = []Type{
	{ID: "generic", Label: "Generic (online check only)"},
	{ID: "sonarr", Label: "Sonarr", KeyHint: apiKey, Port: 8989, ProxyPath: "/sonarr", Fetch: true},
	{ID: "radarr", Label: "Radarr", KeyHint: apiKey, Port: 7878, ProxyPath: "/radarr", Fetch: true},
	{ID: "prowlarr", Label: "Prowlarr", KeyHint: apiKey, Port: 9696, ProxyPath: "/prowlarr", Fetch: true},
	{ID: "sabnzbd", Label: "SABnzbd", KeyHint: apiKey, Port: 8080, Path: "/sabnzbd", Fetch: true},
	{ID: "jellyfin", Label: "Jellyfin", KeyHint: apiKey, Port: 8096, Fetch: true},
	{ID: "vaultwarden", Label: "Vaultwarden", Port: 8000, Shared: true},
	{ID: "adguard", Label: "AdGuard Home", KeyHint: userPass, Port: 3000, Fetch: true},
	{ID: "navidrome", Label: "Navidrome", KeyHint: userPass, Port: 4533, Fetch: true},
	{ID: "thelounge", Label: "The Lounge", Port: 9000},
	{ID: "statistarr", Label: "Statistarr", Port: 9797},
	{ID: "trilium", Label: "Trilium", Port: 8080},
	{ID: "authelia", Label: "Authelia", Port: 9091},
	{ID: "olivetin", Label: "OliveTin", Port: 1337},
	{ID: "filebrowser", Label: "File Browser", Port: 8080},
	{ID: "notifiarr", Label: "Notifiarr", Port: 5454, ProxyPath: "/notifiarr"},
	{ID: "aria2", Label: "Aria2", KeyHint: "RPC secret", Port: 6800, Path: "/jsonrpc"},
}

func typeByID(id string) (Type, bool) {
	i := slices.IndexFunc(Types, func(t Type) bool { return t.ID == id })
	if i < 0 {
		return Type{}, false
	}
	return Types[i], true
}

// TypeNames returns what software of this type is called.
func TypeNames(id string) []string {
	t, ok := typeByID(id)
	if !ok || t.ID == Types[0].ID { // the generic one
		return nil
	}
	return []string{t.ID, t.Label}
}

// UsableKey reports whether k is a real key, not blank or a masked "********".
func UsableKey(k string) bool { return strings.Trim(k, "* ") != "" }

var idPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,40}$`)

func (h *Host) normalize() error {
	h.Name = strings.TrimSpace(h.Name)
	if !idPattern.MatchString(h.ID) {
		return errors.New("the machine needs a valid id")
	}
	if h.Name == "" {
		return errors.New("the machine needs a name")
	}
	var kept []Address
	for _, a := range h.Addresses {
		a.Address, a.Label = strings.TrimSpace(a.Address), strings.TrimSpace(a.Label)
		if a.Address == "" {
			continue
		}
		if !validHostname(a.Address) {
			return fmt.Errorf("%q is not an IP address or host name", a.Address)
		}
		kept = append(kept, a)
	}
	if len(kept) == 0 {
		return errors.New("the machine needs an address")
	}
	slices.SortStableFunc(kept, func(a, b Address) int { return a.Priority - b.Priority })
	h.Addresses = kept
	return nil
}

var hostname = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9._-]*[A-Za-z0-9])?$`)

func validHostname(s string) bool { return net.ParseIP(s) != nil || hostname.MatchString(s) }

func (s *Service) normalize() error {
	s.Name, s.Path, s.APIKey = strings.TrimSpace(s.Name), strings.TrimRight(strings.TrimSpace(s.Path), "/"), strings.TrimSpace(s.APIKey)
	if s.Scheme == "" {
		s.Scheme = "http"
	}
	if s.Path != "" && !strings.HasPrefix(s.Path, "/") {
		s.Path = "/" + s.Path
	}
	_, known := typeByID(s.Type)
	switch {
	case !idPattern.MatchString(s.ID):
		return errors.New("the service needs a valid id")
	case s.Name == "":
		return errors.New("the service needs a name")
	case !known:
		return fmt.Errorf("unknown service type %q", s.Type)
	case s.Scheme != "http" && s.Scheme != "https":
		return errors.New("the scheme must be http or https")
	case s.Port < 1 || s.Port > 65535:
		return errors.New("the port must be between 1 and 65535")
	}
	if _, err := url.Parse("http://x" + s.Path); err != nil || strings.ContainsAny(s.Path, "?#") {
		return fmt.Errorf("%q is not a path", s.Path)
	}
	return nil
}

// baseURL is the service's address on one of its host's addresses.
func (s *Service) baseURL(address string) string {
	return s.Scheme + "://" + net.JoinHostPort(address, fmt.Sprint(s.Port)) + s.Path
}
