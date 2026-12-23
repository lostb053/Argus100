// Package backup saves everything the agent knows in one zip file, and puts it
// back.
//
// The zip holds argus.db (the services and the history, readable with any
// SQLite tool) and private.json: the saved keys and config.yaml, encrypted with
// a password.
package backup

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/lostb053/Argus100/agent/internal/data"
	"github.com/lostb053/Argus100/agent/internal/sealed"
)

const (
	format       = "argus-agent-backup"
	privateFile  = "private.json"
	configFile   = "config.yaml"
	maxPrivate   = 16 << 20
	maxDatabase  = 8 << 30
	minPassword  = 8
	pendingDir   = "restore"        // a restore that the next start puts in place
	previousDir  = "before-restore" // what it replaced
	formatNumber = 1
)

// envelope is private.json.
type envelope struct {
	Format    string    `json:"format"`
	Version   int       `json:"version"`
	Agent     string    `json:"agent"` // its version, for people
	CreatedAt time.Time `json:"createdAt"`
	sealed.Box
}

// private is what envelope holds.
type private struct {
	Config  string            `json:"config"`
	Secrets map[string][]byte `json:"secrets"`
	// Database is the SHA-256 of argus.db, so nobody can swap it.
	Database string `json:"database"`
}

// Write makes a backup. extra are secrets from outside the database, such as
// SSH keys in files, so it is complete on another computer too.
func Write(w io.Writer, db *data.DB, dir string, config []byte, extra map[string][]byte, agent, password string) error {
	if len([]rune(password)) < minPassword {
		return fmt.Errorf("the password needs at least %d characters", minPassword)
	}
	tmp, err := os.MkdirTemp(dir, "backup-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(tmp) }()
	copied := filepath.Join(tmp, data.File)
	if err := db.CopyTo(copied); err != nil {
		return fmt.Errorf("copy the database: %w", err)
	}
	sum, err := hashFile(copied)
	if err != nil {
		return err
	}
	secrets, err := db.Secrets()
	if err != nil {
		return err
	}
	for name, v := range extra {
		secrets[name] = v // the file is what is in use
	}
	delete(secrets, data.SecretWays) // on another computer, things run differently
	plain, err := json.Marshal(private{Config: string(config), Secrets: secrets, Database: sum})
	if err != nil {
		return err
	}
	e := envelope{Format: format, Version: formatNumber, Agent: agent, CreatedAt: time.Now().UTC().Truncate(time.Second)}
	if e.Box, err = sealed.Seal(plain, password); err != nil {
		return err
	}
	z := zip.NewWriter(w)
	f, err := z.CreateHeader(entry(privateFile))
	if err != nil {
		return err
	}
	if err := json.NewEncoder(f).Encode(e); err != nil {
		return err
	}
	if f, err = z.CreateHeader(entry(data.File)); err != nil {
		return err
	}
	if err := copyFile(f, copied); err != nil {
		return err
	}
	return z.Close()
}

func entry(name string) *zip.FileHeader {
	return &zip.FileHeader{Name: name, Method: zip.Deflate, Modified: time.Now()}
}

func copyFile(w io.Writer, path string) error {
	f, err := os.Open(path) //nolint:gosec // a file this package made
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	_, err = io.Copy(w, f)
	return err
}

func hashFile(path string) (string, error) {
	h := sha256.New()
	if err := copyFile(h, path); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

var errNotBackup = errors.New("that is not a backup of the agent")

// Stage checks a backup completely and leaves it in dir for the next start to
// put in place. Nothing in use is touched. config adapts the saved config.yaml
// to this computer and refuses one that would not work.
func Stage(r io.ReaderAt, size int64, dir, password string, config func(saved []byte) ([]byte, error)) error {
	z, err := zip.NewReader(r, size)
	if err != nil {
		return errNotBackup
	}
	raw, err := readFile(z, privateFile)
	if err != nil {
		return errNotBackup
	}
	var e envelope
	if err := json.Unmarshal(raw, &e); err != nil || e.Format != format {
		return errNotBackup
	}
	if e.Version > formatNumber {
		return errors.New("made by a newer version of the agent; update this one first")
	}
	plain, err := e.Open(password)
	if err != nil {
		return err
	}
	var p private
	if err := json.Unmarshal(plain, &p); err != nil {
		return errNotBackup
	}
	cfg, err := config([]byte(p.Config))
	if err != nil {
		return fmt.Errorf("the config in the backup: %w", err)
	}

	tmp, err := os.MkdirTemp(dir, "restoring-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(tmp) }() // gone already when all went well
	if err := unpackDatabase(z, tmp, p); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(tmp, configFile), cfg, 0o600); err != nil {
		return err
	}
	pending := filepath.Join(dir, pendingDir)
	if err := errors.Join(os.RemoveAll(pending), os.RemoveAll(filepath.Join(dir, previousDir))); err != nil {
		return err
	}
	return os.Rename(tmp, pending)
}

func readFile(z *zip.Reader, name string) ([]byte, error) {
	f, err := z.Open(name)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	b, err := io.ReadAll(io.LimitReader(f, maxPrivate+1))
	if err == nil && len(b) > maxPrivate {
		err = errNotBackup
	}
	return b, err
}

// unpackDatabase also encrypts the secrets for this computer and user.
func unpackDatabase(z *zip.Reader, dir string, p private) (err error) {
	src, err := z.Open(data.File)
	if err != nil {
		return errNotBackup
	}
	defer func() { _ = src.Close() }()
	path := filepath.Join(dir, data.File)
	dst, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600) //nolint:gosec // a fixed name in a new folder
	if err != nil {
		return err
	}
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(dst, h), io.LimitReader(src, maxDatabase+1))
	if err := errors.Join(err, dst.Close()); err != nil {
		return err
	}
	if n > maxDatabase || hex.EncodeToString(h.Sum(nil)) != p.Database {
		return errors.New("the database in the backup is damaged or was changed")
	}
	db, err := data.OpenExisting(dir)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, db.Close()) }()
	if err := db.Check(); err != nil {
		return err
	}
	for name, v := range p.Secrets {
		if err := db.SetSecret(db, name, v); err != nil {
			return err
		}
	}
	return nil
}

// Apply puts a staged restore in place. It runs before anything is opened, and
// does nothing when there is none. What it replaces goes to before-restore. It
// can be cut off anywhere and continues at the next start.
//
// configKept is set when config.yaml could not be replaced, as on Linux, where
// it belongs to root: the restored one then stays in dir.
func Apply(dir, configPath string) (done, configKept bool, err error) {
	pending, previous := filepath.Join(dir, pendingDir), filepath.Join(dir, previousDir)
	files, err := os.ReadDir(pending)
	if errors.Is(err, fs.ErrNotExist) {
		return false, false, nil
	}
	if err != nil {
		return false, false, err
	}
	if err := os.MkdirAll(previous, 0o700); err != nil {
		return false, false, err
	}
	// The database goes last: with its old -wal it would be damaged, so that
	// is out of the way first.
	for _, end := range []string{"-wal", "-shm"} {
		if exists(filepath.Join(pending, data.File)) {
			if err := moveAway(filepath.Join(dir, data.File+end), previous); err != nil {
				return false, false, err
			}
		}
	}
	for _, f := range files {
		from, to := filepath.Join(pending, f.Name()), filepath.Join(dir, f.Name())
		if f.Name() == configFile {
			if err := replaceConfig(from, configPath, previous); err != nil {
				configKept = true
				if err := os.Rename(from, filepath.Join(dir, "config-from-backup.yaml")); err != nil {
					return false, false, err
				}
			}
			continue
		}
		if err := moveAway(to, previous); err != nil {
			return false, false, err
		}
		if err := os.Rename(from, to); err != nil {
			return false, false, err
		}
	}
	return true, configKept, os.Remove(pending)
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func moveAway(path, folder string) error {
	err := os.Rename(path, filepath.Join(folder, filepath.Base(path)))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

// replaceConfig keeps a copy of the old config. It writes into the same file,
// which keeps its owner and mode.
func replaceConfig(from, to, previous string) error {
	fresh, err := os.ReadFile(from) //nolint:gosec // written by Stage
	if err != nil {
		return err
	}
	old, err := os.ReadFile(to) //nolint:gosec // the agent's own config
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(previous, configFile), old, 0o600); err != nil { //nolint:gosec // in the data folder
		return err
	}
	if err := os.WriteFile(to, fresh, 0o600); err != nil { //nolint:gosec // the agent's own config
		return err
	}
	return os.Remove(from)
}
