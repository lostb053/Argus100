//go:build !windows

package services

import "errors"

// Outside Windows there is no key store that works without a desktop session,
// so the file's mode (0600) protects its secrets.
func seal(b []byte) ([]byte, error) { return b, nil }

func unseal(b []byte) ([]byte, error) {
	if len(b) == 0 {
		return nil, errors.New("empty")
	}
	return b, nil
}
