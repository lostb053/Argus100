package data

import (
	"database/sql"
	"errors"
	"unsafe"

	"golang.org/x/sys/windows"
)

// seal encrypts b with DPAPI: only this Windows user on this PC can read it.
func seal(b []byte) ([]byte, error) {
	return dpapi(b, func(in, out *windows.DataBlob) error {
		return windows.CryptProtectData(in, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, out)
	})
}

func unseal(b []byte) ([]byte, error) {
	return dpapi(b, func(in, out *windows.DataBlob) error {
		return windows.CryptUnprotectData(in, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, out)
	})
}

func dpapi(b []byte, f func(in, out *windows.DataBlob) error) ([]byte, error) {
	if len(b) == 0 {
		return nil, errors.New("empty")
	}
	in := windows.DataBlob{Size: uint32(len(b)), Data: &b[0]} //nolint:gosec // a key, far below 4 GB
	var out windows.DataBlob
	if err := f(&in, &out); err != nil {
		return nil, err
	}
	defer func() { _, _ = windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data))) }() //nolint:gosec // how DPAPI hands over memory
	return append([]byte(nil), unsafe.Slice(out.Data, out.Size)...), nil                  //nolint:gosec // likewise
}

// On Windows the key is in the database, encrypted for the user who runs the
// agent, so neither the file nor another user gives the secrets away.

func (d *DB) readKey() ([]byte, error) {
	var sealed []byte
	err := d.QueryRow(`SELECT value FROM settings WHERE name = ?`, keySetting).Scan(&sealed)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errNoKey
	}
	if err != nil {
		return nil, err
	}
	key, err := unseal(sealed)
	if err != nil {
		return nil, ErrLocked
	}
	return key, nil
}

func (d *DB) writeKey(key []byte) error {
	sealed, err := seal(key)
	if err != nil {
		return err
	}
	_, err = d.Exec(`INSERT OR REPLACE INTO settings (name, value) VALUES (?, ?)`, keySetting, sealed)
	return err
}
