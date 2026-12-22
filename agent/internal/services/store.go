package services

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"
)

// ErrNotFound means there is no host or service with that ID.
var ErrNotFound = errors.New("not found")

// secretBytes is the size of the pairing secret.
const secretBytes = 32

// data is what the file holds.
type data struct {
	Hosts    []Host    `json:"hosts"`
	Services []Service `json:"services"`
	// ShareKeys lets paired Argus apps read the API keys.
	ShareKeys bool `json:"shareKeys"`
	// Docker names the hosts whose containers are listed.
	Docker []string `json:"docker"`
	// Secret encrypts shared keys. It only leaves the agent in the pairing code.
	Secret []byte `json:"secret"`
}

// file is data as stored: the parts that are secret are sealed for this user
// on Windows, and protected by the file's mode elsewhere.
type file struct {
	Version  int               `json:"version"`
	Hosts    []Host            `json:"hosts"`
	Services []Service         `json:"services"`
	Share    bool              `json:"shareKeys"`
	Docker   []string          `json:"docker,omitempty"`
	Sealed   map[string]string `json:"sealed"`
}

// secretName is the pairing secret's entry in file.Sealed; the others are service IDs.
const secretName = "pairing secret"

// Store is the saved list of hosts and services.
type Store struct {
	path string
	mu   sync.RWMutex
	d    data
}

// OpenStore reads the list at path. A missing file is an empty list.
func OpenStore(path string) (*Store, error) {
	s := &Store{path: path}
	raw, err := os.ReadFile(path) //nolint:gosec // a fixed name in the agent's data folder
	switch {
	case errors.Is(err, os.ErrNotExist):
		s.d.Secret = newSecret()
		return s, nil
	case err != nil:
		return nil, err
	}
	var f file
	if err := json.Unmarshal(raw, &f); err != nil {
		return nil, fmt.Errorf("%s: %w", filepath.Base(path), err)
	}
	s.d = data{Hosts: f.Hosts, Services: f.Services, ShareKeys: f.Share, Docker: f.Docker}
	for i := range s.d.Services {
		if v, ok := f.Sealed[s.d.Services[i].ID]; ok {
			key, err := openSealed(v)
			if err != nil {
				return nil, fmt.Errorf("key of %s: %w", s.d.Services[i].Name, err)
			}
			s.d.Services[i].APIKey = string(key)
		}
	}
	if s.d.Secret, err = openSealed(f.Sealed[secretName]); err != nil || len(s.d.Secret) != secretBytes {
		return nil, fmt.Errorf("pairing secret unreadable: %w", err)
	}
	return s, nil
}

func newSecret() []byte {
	b := make([]byte, secretBytes)
	_, _ = rand.Read(b) // never fails
	return b
}

func openSealed(v string) ([]byte, error) {
	raw, err := base64.StdEncoding.DecodeString(v)
	if err != nil {
		return nil, err
	}
	return unseal(raw)
}

// save writes d to disk, through a temporary file so a crash can't truncate it.
func (s *Store) save(d data) error {
	f := file{Version: 1, Hosts: d.Hosts, Services: slices.Clone(d.Services), Share: d.ShareKeys, Docker: d.Docker, Sealed: map[string]string{}}
	put := func(name string, v []byte) error {
		b, err := seal(v)
		f.Sealed[name] = base64.StdEncoding.EncodeToString(b)
		return err
	}
	if err := put(secretName, d.Secret); err != nil {
		return err
	}
	for i := range f.Services {
		if k := f.Services[i].APIKey; k != "" {
			if err := put(f.Services[i].ID, []byte(k)); err != nil {
				return err
			}
			f.Services[i].APIKey = ""
		}
	}
	raw, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

func (d data) clone() data {
	d.Hosts, d.Services, d.Docker = slices.Clone(d.Hosts), slices.Clone(d.Services), slices.Clone(d.Docker)
	return d
}

// change applies f to a copy and keeps it only once it is saved.
func (s *Store) change(f func(d *data) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	d := s.d.clone()
	if err := f(&d); err != nil {
		return err
	}
	if err := s.save(d); err != nil {
		return err
	}
	s.d = d
	return nil
}

func (s *Store) snapshot() data {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.d.clone()
}

func upsert[T any](list []T, item T, same func(T) bool) []T {
	if i := slices.IndexFunc(list, same); i >= 0 {
		list[i] = item
		return list
	}
	return append(list, item)
}

// PutHost adds or replaces a host.
func (s *Store) PutHost(h Host) error {
	if err := h.normalize(); err != nil {
		return err
	}
	return s.change(func(d *data) error {
		d.Hosts = upsert(d.Hosts, h, func(x Host) bool { return x.ID == h.ID })
		return nil
	})
}

// DeleteHost removes a host that no service uses.
func (s *Store) DeleteHost(id string) error {
	return s.change(func(d *data) error {
		if i := slices.IndexFunc(d.Services, func(x Service) bool { return x.Host == id }); i >= 0 {
			return fmt.Errorf("%s still runs on it", d.Services[i].Name)
		}
		n := len(d.Hosts)
		if d.Hosts = slices.DeleteFunc(d.Hosts, func(x Host) bool { return x.ID == id }); len(d.Hosts) == n {
			return ErrNotFound
		}
		return nil
	})
}

// PutService adds or replaces a service. With keepOldKey, its API key stays.
func (s *Store) PutService(v Service, keepOldKey bool) error {
	if err := v.normalize(); err != nil {
		return err
	}
	return s.change(func(d *data) error {
		if !slices.ContainsFunc(d.Hosts, func(h Host) bool { return h.ID == v.Host }) {
			return errors.New("choose a host")
		}
		same := func(x Service) bool { return x.ID == v.ID }
		if i := slices.IndexFunc(d.Services, same); i >= 0 && keepOldKey {
			v.APIKey = d.Services[i].APIKey
		}
		d.Services = upsert(d.Services, v, same)
		return nil
	})
}

// Arrange sorts hosts and services by the given IDs. Those not named keep
// their order, after the others.
func (s *Store) Arrange(hosts, services []string) error {
	return s.change(func(d *data) error {
		arrange(d.Hosts, hosts, func(h Host) string { return h.ID })
		arrange(d.Services, services, func(v Service) string { return v.ID })
		return nil
	})
}

func arrange[T any](list []T, ids []string, id func(T) string) {
	at := func(x T) int {
		if i := slices.Index(ids, id(x)); i >= 0 {
			return i
		}
		return len(ids)
	}
	slices.SortStableFunc(list, func(a, b T) int { return at(a) - at(b) })
}

// DeleteService removes a service.
func (s *Store) DeleteService(id string) error {
	return s.change(func(d *data) error {
		n := len(d.Services)
		if d.Services = slices.DeleteFunc(d.Services, func(x Service) bool { return x.ID == id }); len(d.Services) == n {
			return ErrNotFound
		}
		return nil
	})
}

// setKeys stores keys by service ID.
func (s *Store) setKeys(keys map[string]string) error {
	if len(keys) == 0 {
		return nil
	}
	return s.change(func(d *data) error {
		for i := range d.Services {
			if k, ok := keys[d.Services[i].ID]; ok {
				d.Services[i].APIKey = k
			}
		}
		return nil
	})
}

// Import adds hosts and services, replacing those with the same ID. It is all
// or nothing.
func (s *Store) Import(hosts []Host, services []Service) error {
	return s.change(func(d *data) error {
		for _, h := range hosts {
			if err := h.normalize(); err != nil {
				return fmt.Errorf("host %q: %w", h.Name, err)
			}
			d.Hosts = upsert(d.Hosts, h, func(x Host) bool { return x.ID == h.ID })
		}
		for _, v := range services {
			if err := v.normalize(); err != nil {
				return fmt.Errorf("service %q: %w", v.Name, err)
			}
			if !slices.ContainsFunc(d.Hosts, func(h Host) bool { return h.ID == v.Host }) {
				return fmt.Errorf("service %q: its host is missing", v.Name)
			}
			d.Services = upsert(d.Services, v, func(x Service) bool { return x.ID == v.ID })
		}
		return nil
	})
}

// SetSharing switches the sharing of API keys on or off.
func (s *Store) SetSharing(on bool) error {
	return s.change(func(d *data) error { d.ShareKeys = on; return nil })
}

// Docker names the hosts whose containers are listed.
func (s *Store) Docker() []string {
	return s.snapshot().Docker
}

// SetDocker switches the listing of one host's containers on or off.
func (s *Store) SetDocker(host string, on bool) error {
	return s.change(func(d *data) error {
		d.Docker = slices.DeleteFunc(d.Docker, func(h string) bool { return h == host })
		if on {
			d.Docker = append(d.Docker, host)
		}
		return nil
	})
}

// ResetSecret makes a new pairing secret: apps paired before can no longer
// read the keys.
func (s *Store) ResetSecret() error {
	return s.change(func(d *data) error { d.Secret = newSecret(); return nil })
}

// PairingSecret returns the secret for the pairing code, saving it first if it
// is new, so a code never outlives its secret.
func (s *Store) PairingSecret() ([]byte, error) {
	if _, err := os.Stat(s.path); errors.Is(err, os.ErrNotExist) {
		if err := s.change(func(*data) error { return nil }); err != nil {
			return nil, err
		}
	}
	return s.snapshot().Secret, nil
}
