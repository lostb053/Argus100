package config

import (
	"os"
	"path/filepath"
)

// Save replaces the config at path in one step, so that a power cut leaves the
// old one or the new one, but never half of it. It keeps the owner and the mode.
//
// Where that isn't possible, such as when the agent may change the file but not
// its folder, it writes into the file that is there.
func Save(path string, raw []byte) error {
	target, err := filepath.EvalSymlinks(path)
	if err != nil {
		return err
	}
	// What may not be written may not be replaced either.
	f, err := os.OpenFile(target, os.O_WRONLY, 0) //nolint:gosec // the agent's own config
	if err != nil {
		return err
	}
	old, err := f.Stat()
	_ = f.Close()
	if err != nil {
		return err
	}
	fresh := target + ".new"
	n, err := os.OpenFile(fresh, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600) //nolint:gosec // beside it
	if err != nil {
		return writeInto(target, raw)
	}
	defer func() { _ = os.Remove(fresh) }() // it is gone already if all went well
	if err := likeOld(n, old); err != nil {
		_ = n.Close()
		return writeInto(target, raw)
	}
	_, err = n.Write(raw)
	if err == nil {
		err = n.Sync()
	}
	if closed := n.Close(); err == nil {
		err = closed
	}
	if err != nil {
		return err // such as a full disk: the old one is still whole
	}
	if err := os.Rename(fresh, target); err != nil {
		return writeInto(target, raw)
	}
	return nil
}

func writeInto(path string, raw []byte) error {
	return os.WriteFile(path, raw, 0o600) //nolint:gosec // the agent's own config
}
