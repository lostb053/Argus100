// Package data is the agent's one database, argus.db: the hosts and services,
// their history, the reliability log, the settings, and the encrypted secrets.
package data

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"

	_ "modernc.org/sqlite" // pure Go driver, so the builds stay free of cgo
)

// File is the database's name in the data folder.
const File = "argus.db"

// version is the layout below. A database from a newer agent is refused.
const version = 1

const schema = `
CREATE TABLE IF NOT EXISTS hosts (
	id        TEXT    PRIMARY KEY,
	position  INTEGER NOT NULL,
	name      TEXT    NOT NULL,
	addresses TEXT    NOT NULL -- JSON
) WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS services (
	id       TEXT    PRIMARY KEY,
	position INTEGER NOT NULL,
	name     TEXT    NOT NULL,
	type     TEXT    NOT NULL,
	host     TEXT    NOT NULL,
	scheme   TEXT    NOT NULL,
	port     INTEGER NOT NULL,
	path     TEXT    NOT NULL,
	keep_key INTEGER NOT NULL -- its key is not shared with Argus
) WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS settings (
	name  TEXT PRIMARY KEY,
	value BLOB NOT NULL
) WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS secrets (
	name  TEXT PRIMARY KEY,
	value BLOB NOT NULL -- a nonce, then the secret encrypted with AES-256-GCM
) WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS checks (
	service TEXT    NOT NULL,
	at      INTEGER NOT NULL, -- Unix seconds
	up      INTEGER NOT NULL,
	took_ms INTEGER NOT NULL,
	PRIMARY KEY (service, at)
) WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS polls (
	id          INTEGER PRIMARY KEY,
	host        TEXT    NOT NULL,
	source      TEXT    NOT NULL,
	at          INTEGER NOT NULL, -- Unix milliseconds
	took_ms     INTEGER NOT NULL,
	kind        TEXT    NOT NULL, -- why it failed; empty when it succeeded
	error       TEXT    NOT NULL,
	reconnected INTEGER NOT NULL,
	cpu         REAL, -- percent; missing when it failed
	memory      REAL
);
CREATE INDEX IF NOT EXISTS polls_host_at ON polls (host, source, at);
CREATE INDEX IF NOT EXISTS polls_at ON polls (at);`

// added is what came later. An older agent doesn't look at it, so the version
// stays the same and going back to one keeps working.
const added = `
CREATE TABLE IF NOT EXISTS check_days (
	service TEXT    NOT NULL,
	day     INTEGER NOT NULL, -- days since 1970, in UTC; only those that are over
	checks  INTEGER NOT NULL,
	up      INTEGER NOT NULL, -- how many of them succeeded
	PRIMARY KEY (service, day)
) WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS disk_use (
	host  TEXT    NOT NULL,
	mount TEXT    NOT NULL,
	at    INTEGER NOT NULL, -- Unix seconds, the start of the hour
	used  INTEGER NOT NULL,
	size  INTEGER NOT NULL, -- what can be used at most
	PRIMARY KEY (host, mount, at)
) WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS drive_wear (
	drive TEXT    NOT NULL,
	at    INTEGER NOT NULL, -- Unix seconds, when the number was first seen
	bad   INTEGER NOT NULL, -- replaced sectors
	PRIMARY KEY (drive, at)
) WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS eye_log (
	key   TEXT    NOT NULL,
	at    INTEGER NOT NULL, -- Unix seconds; it was like this from then on
	kind  TEXT    NOT NULL,
	name  TEXT    NOT NULL,
	host  TEXT    NOT NULL,
	level TEXT    NOT NULL, -- "gone" when it was not watched
	note  TEXT    NOT NULL,
	PRIMARY KEY (key, at)
) WITHOUT ROWID;
CREATE INDEX IF NOT EXISTS eye_log_at ON eye_log (at);
CREATE TABLE IF NOT EXISTS events (
	id   INTEGER PRIMARY KEY,
	at   INTEGER NOT NULL, -- Unix seconds
	key  TEXT    NOT NULL, -- of the item it happened to
	kind TEXT    NOT NULL, -- such as "restart"; see package watched
	name TEXT    NOT NULL,
	host TEXT    NOT NULL,
	text TEXT    NOT NULL
);
CREATE INDEX IF NOT EXISTS events_at ON events (at);
CREATE TABLE IF NOT EXISTS facts (
	name  TEXT PRIMARY KEY,
	value TEXT NOT NULL -- as it was when last seen; another one is an event
) WITHOUT ROWID;
CREATE TABLE IF NOT EXISTS awake (
	since INTEGER PRIMARY KEY, -- Unix seconds
	until INTEGER NOT NULL -- the agent was running all the time in between
);`

const (
	keySetting = "key"
	keyBytes   = 32
)

var (
	// ErrLocked means the secrets were encrypted by another user.
	ErrLocked = errors.New("the saved keys can only be opened by the user who runs the agent")
	// ErrNoSecret means there is no secret with that name.
	ErrNoSecret = errors.New("no such secret")

	errNoKey = errors.New("no key")
)

// DB is the open database.
type DB struct {
	*sql.DB
	dir    string
	box    cipher.AEAD
	boxErr error // why box is missing
}

// Open opens the database in dir, or creates it, taking over what older
// versions kept in separate files.
func Open(dir string) (*DB, error) {
	path := filepath.Join(dir, File)
	if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
		if err := create(dir); err != nil {
			return nil, err
		}
	} else if err != nil {
		return nil, err
	}
	if err := putAwayOld(dir); err != nil {
		return nil, err
	}
	return openFile(dir, path)
}

// OpenExisting is Open for a look from outside the agent: it creates nothing,
// and returns nil when there is no database yet.
func OpenExisting(dir string) (*DB, error) {
	path := filepath.Join(dir, File)
	if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	return openFile(dir, path)
}

func openFile(dir, path string) (*DB, error) {
	// Created here, so it is never readable for others.
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600) //nolint:gosec // a fixed name in the data folder
	if err != nil {
		return nil, err
	}
	if err := f.Close(); err != nil {
		return nil, err
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	// As a URI, so characters such as "!" or "#" in the folder name are safe.
	p := filepath.ToSlash(abs)
	if p[0] != '/' {
		p = "/" + p // C:/dir becomes file:///C:/dir
	}
	u := url.URL{Scheme: "file", Path: p, RawQuery: "_txlock=immediate&_pragma=busy_timeout(10000)&_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)"}
	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		return nil, err
	}
	// More than one, so a long report doesn't hold up the checks.
	db.SetMaxOpenConns(4)
	d := &DB{DB: db, dir: dir}
	if err := d.prepare(); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("%s: %w", filepath.Base(path), err)
	}
	return d, nil
}

func (d *DB) prepare() error {
	var v int
	if err := d.QueryRow(`PRAGMA user_version`).Scan(&v); err != nil {
		return err
	}
	if v > version {
		return errors.New("made by a newer version of the agent; update this one")
	}
	if v < version {
		if _, err := d.Exec(schema + fmt.Sprintf("\nPRAGMA user_version = %d;", version)); err != nil {
			return err
		}
	}
	if _, err := d.Exec(added); err != nil {
		return err
	}
	return d.unlock()
}

// unlock reads the key of the secrets, or makes one for a new database.
func (d *DB) unlock() error {
	key, err := d.readKey()
	if errors.Is(err, errNoKey) {
		var n int
		if err := d.QueryRow(`SELECT COUNT(*) FROM secrets`).Scan(&n); err != nil {
			return err
		}
		if n > 0 { // a new key would only hide that they are lost
			d.boxErr = errors.New("the key of the saved secrets is missing")
			return nil
		}
		key = make([]byte, keyBytes)
		_, _ = rand.Read(key) // never fails
		err = d.writeKey(key)
	}
	if err == nil {
		d.box, err = newBox(key)
	}
	if errors.Is(err, ErrLocked) {
		d.boxErr = err
		return nil
	}
	return err
}

func newBox(key []byte) (cipher.AEAD, error) {
	if len(key) != keyBytes {
		return nil, errors.New("the key of the saved secrets is damaged")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

// Queryer is a database or a transaction.
type Queryer interface {
	Exec(query string, args ...any) (sql.Result, error)
	Query(query string, args ...any) (*sql.Rows, error)
	QueryRow(query string, args ...any) *sql.Row
}

// Secret returns a saved secret, or ErrNoSecret.
func (d *DB) Secret(q Queryer, name string) ([]byte, error) {
	var sealed []byte
	err := q.QueryRow(`SELECT value FROM secrets WHERE name = ?`, name).Scan(&sealed)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNoSecret
	}
	if err != nil {
		return nil, err
	}
	if d.box == nil {
		return nil, d.boxErr
	}
	n := d.box.NonceSize()
	if len(sealed) < n {
		return nil, fmt.Errorf("secret %q is damaged", name)
	}
	// The name is part of it, so one secret can't be passed off as another.
	plain, err := d.box.Open(nil, sealed[:n], sealed[n:], []byte(name))
	if err != nil {
		return nil, fmt.Errorf("secret %q is damaged", name)
	}
	return plain, nil
}

// SetSecret saves a secret.
func (d *DB) SetSecret(q Queryer, name string, value []byte) error {
	if d.box == nil {
		return d.boxErr
	}
	nonce := make([]byte, d.box.NonceSize())
	_, _ = rand.Read(nonce)
	_, err := q.Exec(`INSERT OR REPLACE INTO secrets (name, value) VALUES (?, ?)`, name, d.box.Seal(nonce, nonce, value, []byte(name)))
	return err
}

// DeleteSecret removes a secret, if it is there.
func (d *DB) DeleteSecret(q Queryer, name string) error {
	_, err := q.Exec(`DELETE FROM secrets WHERE name = ?`, name)
	return err
}

// Secrets returns all of them, for a backup.
func (d *DB) Secrets() (map[string][]byte, error) {
	names, err := Column(d, `SELECT name FROM secrets`)
	if err != nil {
		return nil, err
	}
	out := make(map[string][]byte, len(names))
	for _, n := range names {
		if out[n], err = d.Secret(d, n); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// Column returns the only column of a query.
func Column(q Queryer, query string, args ...any) ([]string, error) {
	rows, err := q.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// CopyTo writes a copy to path, without the secrets and their key.
func (d *DB) CopyTo(path string) (err error) {
	if _, err := d.Exec(`VACUUM INTO ?`, path); err != nil {
		return err
	}
	c, err := sql.Open("sqlite", path)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, c.Close()) }()
	c.SetMaxOpenConns(1)
	// The last one leaves no trace of the others in the file.
	for _, q := range []string{`PRAGMA journal_mode = DELETE`, `DELETE FROM secrets`, `DELETE FROM settings WHERE name = '` + keySetting + `'`, `VACUUM`} {
		if _, err := c.Exec(q); err != nil {
			return err
		}
	}
	return nil
}

// Check reads the whole database and reports damage.
func (d *DB) Check() error {
	found, err := Column(d, `PRAGMA quick_check(1)`)
	if err == nil && (len(found) != 1 || found[0] != "ok") {
		err = errors.New("the database is damaged")
	}
	return err
}
