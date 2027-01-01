package services

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sync"

	"github.com/lostb053/Argus100/agent/internal/data"
)

// ErrNotFound means there is no host or service with that ID.
var ErrNotFound = errors.New("not found")

// secretBytes is the size of the pairing secret.
const secretBytes = 32

// list is everything that can be changed.
type list struct {
	Hosts    []Host
	Services []Service
	// ShareKeys lets paired Argus apps read the API keys, and log in over SSH.
	ShareKeys bool
	// Docker names the hosts whose containers are listed.
	Docker []string
	// Secret encrypts shared keys. It only leaves the agent in the pairing code.
	Secret []byte
}

// Store is the saved list of hosts and services.
type Store struct {
	db *data.DB
	mu sync.RWMutex
	d  list
}

// OpenStore reads the list from db.
func OpenStore(db *data.DB) (*Store, error) {
	s := &Store{db: db}
	var err error
	if s.d, err = load(db); err != nil {
		return nil, err
	}
	s.d.Secret, err = db.Secret(db, data.SecretPairing)
	if errors.Is(err, data.ErrNoSecret) {
		err = s.ResetSecret()
	}
	if err != nil {
		return nil, err
	}
	return s, nil
}

func load(db *data.DB) (list, error) {
	var d list
	var anyAnswer []string
	err := errors.Join(data.Setting(db, data.SettingShareKeys, &d.ShareKeys), data.Setting(db, data.SettingDocker, &d.Docker),
		data.Setting(db, data.SettingAnyAnswer, &anyAnswer))
	if err != nil {
		return d, err
	}
	hosts, err := db.Query(`SELECT id, name, addresses FROM hosts ORDER BY position`)
	if err != nil {
		return d, err
	}
	defer func() { _ = hosts.Close() }()
	for hosts.Next() {
		var h Host
		var addresses []byte
		if err := hosts.Scan(&h.ID, &h.Name, &addresses); err != nil {
			return d, err
		}
		if err := json.Unmarshal(addresses, &h.Addresses); err != nil {
			return d, fmt.Errorf("addresses of %s: %w", h.Name, err)
		}
		d.Hosts = append(d.Hosts, h)
	}
	if err := hosts.Err(); err != nil {
		return d, err
	}
	rows, err := db.Query(`SELECT id, name, type, host, scheme, port, path, keep_key FROM services ORDER BY position`)
	if err != nil {
		return d, err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var v Service
		if err := rows.Scan(&v.ID, &v.Name, &v.Type, &v.Host, &v.Scheme, &v.Port, &v.Path, &v.KeepKey); err != nil {
			return d, err
		}
		key, err := db.Secret(db, data.SecretService+v.ID)
		if err != nil && !errors.Is(err, data.ErrNoSecret) {
			return d, fmt.Errorf("key of %s: %w", v.Name, err)
		}
		v.APIKey, v.AnyAnswer = string(key), slices.Contains(anyAnswer, v.ID)
		d.Services = append(d.Services, v)
	}
	return d, rows.Err()
}

func newSecret() []byte {
	b := make([]byte, secretBytes)
	_, _ = rand.Read(b) // never fails
	return b
}

// save writes d in one transaction. The lists are short, so they are simply
// written again; secrets only when they changed.
func (s *Store) save(d list) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }() // does nothing after Commit
	for _, q := range []string{`DELETE FROM hosts`, `DELETE FROM services`} {
		if _, err := tx.Exec(q); err != nil {
			return err
		}
	}
	for i, h := range d.Hosts {
		addresses, err := json.Marshal(h.Addresses)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(`INSERT INTO hosts (id, position, name, addresses) VALUES (?, ?, ?, ?)`, h.ID, i, h.Name, string(addresses)); err != nil {
			return err
		}
	}
	anyAnswer := []string{}
	for i, v := range d.Services {
		if v.AnyAnswer {
			anyAnswer = append(anyAnswer, v.ID)
		}
		if _, err := tx.Exec(`INSERT INTO services (id, position, name, type, host, scheme, port, path, keep_key) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			v.ID, i, v.Name, v.Type, v.Host, v.Scheme, v.Port, v.Path, v.KeepKey); err != nil {
			return err
		}
	}
	err = errors.Join(data.SetSetting(tx, data.SettingShareKeys, d.ShareKeys), data.SetSetting(tx, data.SettingDocker, d.Docker),
		data.SetSetting(tx, data.SettingAnyAnswer, anyAnswer))
	if err != nil {
		return err
	}
	old, now := s.d.secrets(), d.secrets()
	for name := range old {
		if _, ok := now[name]; !ok {
			if err := s.db.DeleteSecret(tx, name); err != nil {
				return err
			}
		}
	}
	for name, v := range now {
		if old[name] != v {
			if err := s.db.SetSecret(tx, name, []byte(v)); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}

// secrets are the parts of d that are saved encrypted.
func (d list) secrets() map[string]string {
	out := map[string]string{}
	if len(d.Secret) > 0 {
		out[data.SecretPairing] = string(d.Secret)
	}
	for _, v := range d.Services {
		if v.APIKey != "" {
			out[data.SecretService+v.ID] = v.APIKey
		}
	}
	return out
}

func (d list) clone() list {
	d.Hosts, d.Services, d.Docker = slices.Clone(d.Hosts), slices.Clone(d.Services), slices.Clone(d.Docker)
	return d
}

// change applies f to a copy and keeps it only once it is saved.
func (s *Store) change(f func(d *list) error) error {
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

func (s *Store) snapshot() list {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.d.clone()
}

func upsert[T any](items []T, item T, same func(T) bool) []T {
	if i := slices.IndexFunc(items, same); i >= 0 {
		items[i] = item
		return items
	}
	return append(items, item)
}

// Hosts returns the machines that services run on.
func (s *Store) Hosts() []Host { return s.snapshot().Hosts }

// PutHost adds or replaces a host.
func (s *Store) PutHost(h Host) error {
	if err := h.normalize(); err != nil {
		return err
	}
	return s.change(func(d *list) error {
		d.Hosts = upsert(d.Hosts, h, func(x Host) bool { return x.ID == h.ID })
		return nil
	})
}

// DeleteHost removes a host that no service uses.
func (s *Store) DeleteHost(id string) error {
	return s.change(func(d *list) error {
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
	return s.change(func(d *list) error {
		if !slices.ContainsFunc(d.Hosts, func(h Host) bool { return h.ID == v.Host }) {
			return errors.New("choose a machine")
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
	return s.change(func(d *list) error {
		arrange(d.Hosts, hosts, func(h Host) string { return h.ID })
		arrange(d.Services, services, func(v Service) string { return v.ID })
		return nil
	})
}

func arrange[T any](items []T, ids []string, id func(T) string) {
	at := func(x T) int {
		if i := slices.Index(ids, id(x)); i >= 0 {
			return i
		}
		return len(ids)
	}
	slices.SortStableFunc(items, func(a, b T) int { return at(a) - at(b) })
}

// DeleteService removes a service.
func (s *Store) DeleteService(id string) error {
	return s.change(func(d *list) error {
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
	return s.change(func(d *list) error {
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
	return s.change(func(d *list) error {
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
				return fmt.Errorf("service %q: its machine is missing", v.Name)
			}
			d.Services = upsert(d.Services, v, func(x Service) bool { return x.ID == v.ID })
		}
		return nil
	})
}

// Sharing is whether phones get the API keys and may log in over SSH.
func (s *Store) Sharing() bool { return s.snapshot().ShareKeys }

// SetSharing switches the sharing of API keys on or off.
func (s *Store) SetSharing(on bool) error {
	return s.change(func(d *list) error { d.ShareKeys = on; return nil })
}

// Docker names the hosts whose containers are listed.
func (s *Store) Docker() []string {
	return s.snapshot().Docker
}

// SetDocker switches the listing of one host's containers on or off.
func (s *Store) SetDocker(host string, on bool) error {
	return s.change(func(d *list) error {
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
	return s.change(func(d *list) error { d.Secret = newSecret(); return nil })
}

// PairingSecret returns the secret for the pairing code.
func (s *Store) PairingSecret() []byte { return s.snapshot().Secret }
