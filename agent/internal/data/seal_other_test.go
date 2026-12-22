//go:build !windows

package data

func seal(b []byte) ([]byte, error) { return b, nil }
