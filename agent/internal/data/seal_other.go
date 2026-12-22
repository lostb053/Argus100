//go:build !windows

package data

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
)

// Outside Windows there is no key store that works without a desktop session.
// The key is in a file of its own that only the agent's user can read, so a
// copy of the database alone gives nothing away.

const keyFile = "argus.key"

// The file format before the database had its secrets in plain text there,
// protected by the file's mode.
func unseal(b []byte) ([]byte, error) {
	if len(b) == 0 {
		return nil, errors.New("empty")
	}
	return b, nil
}

func (d *DB) readKey() ([]byte, error) {
	b, err := os.ReadFile(filepath.Join(d.dir, keyFile))
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil, errNoKey
	case errors.Is(err, fs.ErrPermission):
		return nil, ErrLocked
	}
	return b, err
}

func (d *DB) writeKey(key []byte) error {
	return os.WriteFile(filepath.Join(d.dir, keyFile), key, 0o600)
}
