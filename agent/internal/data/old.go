package data

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// Up to version 1.0 the agent had three files instead of one.
const (
	oldServices    = "services.json"
	oldUptime      = "uptime.db"
	oldReliability = "reliability.db"

	// oldFolder keeps them after they were taken over.
	oldFolder = "before-1.1"
)

// Names of secrets.
const (
	SecretPairing    = "pairing"
	SecretTLSKey     = "tls-key"
	SecretService    = "service:"      // and the service's ID: its API key
	SecretMachineKey = "machine-key:"  // and a host's name in the config: its SSH private key
	SecretHostKey    = "machine-host:" // likewise: its line in known_hosts
	SecretWays       = "ways"          // how things run, for starting them again
	SecretChoices    = "choices"       // what people set about that; there may be passwords in the options of a program
	SecretAlerts     = "alerts"        // where alerts go, with the tokens for that
	SecretCustom     = "custom-fixes"  // the fixes that people wrote; there may be passwords in a script
)

// create makes the database under another name first, so it is either complete
// or not there.
func create(dir string) error {
	fresh := filepath.Join(dir, File+".new")
	for _, end := range []string{"", "-wal", "-shm"} {
		if err := os.Remove(fresh + end); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	d, err := openFile(dir, fresh)
	if err != nil {
		return err
	}
	if err := errors.Join(d.takeOver(), d.Close()); err != nil {
		return fmt.Errorf("moving to one database: %w", err)
	}
	return os.Rename(fresh, filepath.Join(dir, File))
}

func (d *DB) takeOver() error {
	for _, t := range []struct{ file, copy string }{
		{oldUptime, `INSERT INTO main.checks SELECT service, at, up, took_ms FROM old.checks`},
		{oldReliability, `INSERT INTO main.polls (id, host, source, at, took_ms, kind, error, reconnected) SELECT id, host, source, at, took_ms, kind, error, reconnected FROM old.polls`},
	} {
		if err := d.copyFrom(filepath.Join(d.dir, t.file), t.copy); err != nil {
			return fmt.Errorf("%s: %w", t.file, err)
		}
	}
	if err := d.takeOverServices(); err != nil {
		return fmt.Errorf("%s: %w", oldServices, err)
	}
	return nil
}

func (d *DB) copyFrom(path, query string) (err error) {
	if _, err := os.Stat(path); err != nil {
		return ignoreMissing(err)
	}
	ctx := context.Background()
	c, err := d.Conn(ctx) // an attached database belongs to one connection
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, c.Close()) }()
	if _, err := c.ExecContext(ctx, `ATTACH DATABASE ? AS old`, path); err != nil {
		return err
	}
	_, err = c.ExecContext(ctx, query)
	_, detach := c.ExecContext(ctx, `DETACH DATABASE old`)
	return errors.Join(err, detach)
}

func ignoreMissing(err error) error {
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

func (d *DB) takeOverServices() error {
	raw, err := os.ReadFile(filepath.Join(d.dir, oldServices))
	if err != nil {
		return ignoreMissing(err)
	}
	var f struct {
		Hosts []struct {
			ID, Name  string
			Addresses json.RawMessage
		}
		Services []struct {
			ID, Name, Type, Host, Scheme, Path string
			Port                               int
			KeepKey                            bool
		}
		ShareKeys bool
		Docker    []string
		Sealed    map[string]string
	}
	if err := json.Unmarshal(raw, &f); err != nil {
		return err
	}
	tx, err := d.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }() // does nothing after Commit
	for i, h := range f.Hosts {
		if _, err := tx.Exec(`INSERT INTO hosts (id, position, name, addresses) VALUES (?, ?, ?, ?)`, h.ID, i, h.Name, string(h.Addresses)); err != nil {
			return err
		}
	}
	for i, s := range f.Services {
		if _, err := tx.Exec(`INSERT INTO services (id, position, name, type, host, scheme, port, path, keep_key) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			s.ID, i, s.Name, s.Type, s.Host, s.Scheme, s.Port, s.Path, s.KeepKey); err != nil {
			return err
		}
	}
	for name, v := range map[string]any{SettingShareKeys: f.ShareKeys, SettingDocker: f.Docker} {
		if err := SetSetting(tx, name, v); err != nil {
			return err
		}
	}
	for name, v := range f.Sealed {
		sealed, err := base64.StdEncoding.DecodeString(v)
		if err != nil {
			return err
		}
		plain, err := unseal(sealed)
		if err != nil {
			return fmt.Errorf("the saved keys can't be read: %w", err)
		}
		if name == "pairing secret" {
			name = SecretPairing
		} else {
			name = SecretService + name
		}
		if err := d.SetSecret(tx, name, plain); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// putAwayOld moves the old files out of the way. They are kept, in case someone
// goes back to an old version.
func putAwayOld(dir string) error {
	for _, name := range []string{oldServices, oldUptime, oldReliability} {
		for _, end := range []string{"", "-wal", "-shm"} {
			from := filepath.Join(dir, name+end)
			if _, err := os.Stat(from); err != nil {
				continue
			}
			to := filepath.Join(dir, oldFolder)
			if err := os.MkdirAll(to, 0o700); err != nil {
				return err
			}
			if err := os.Rename(from, filepath.Join(to, name+end)); err != nil {
				return err
			}
		}
	}
	return nil
}
