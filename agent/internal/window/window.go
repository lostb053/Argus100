// Package window opens the Windows app that shows and manages the agent. It is
// a program of its own, in desktop/, which only runs while it is open. Release
// builds carry it, so there is still one file to download and to update.
package window

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

const (
	program = "Argus Agent.exe"
	folder  = "window"
	maxFile = 200 << 20

	// The window reads these: other users can see a program's arguments.
	envURL = "ARGUS_AGENT_PAGE"
	envLog = "ARGUS_AGENT_LOG"
)

// Open shows the window, or brings it to the front. Without one, as in a build
// from source, the page opens in the browser.
func Open(dir, pageURL, logFile string) {
	exe, err := unpack(dir, embedded)
	if err == nil && exe != "" {
		cmd := exec.Command(exe) //nolint:gosec // our own program
		cmd.Env = append(os.Environ(), envURL+"="+pageURL, envLog+"="+logFile)
		if err = cmd.Start(); err == nil {
			_ = cmd.Process.Release()
			return
		}
	}
	if err != nil {
		slog.Error("opening the window; using the browser", "err", err)
	}
	if err := browse(pageURL); err != nil {
		slog.Error("opening the browser", "err", err)
	}
}

// unpack puts the window's files in a folder of their own in dir, unless they
// are there already. It returns the program, or "" if this build has none.
//
// Every version gets its own folder: Windows locks the files of a program that
// runs, and an old window may still be open.
func unpack(dir string, zipped []byte) (string, error) {
	if len(zipped) == 0 {
		return "", nil
	}
	parent := filepath.Join(dir, folder)
	sum := sha256.Sum256(zipped)
	target := filepath.Join(parent, hex.EncodeToString(sum[:8]))
	exe := filepath.Join(target, program)
	if _, err := os.Stat(exe); err == nil {
		return exe, nil
	}
	z, err := zip.NewReader(bytes.NewReader(zipped), int64(len(zipped)))
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(parent, 0o700); err != nil {
		return "", err
	}
	tmp, err := os.MkdirTemp(parent, "new-*")
	if err != nil {
		return "", err
	}
	defer func() { _ = os.RemoveAll(tmp) }()
	for _, f := range z.File {
		if err := extract(f, tmp); err != nil {
			return "", err
		}
	}
	if err := os.Rename(tmp, target); err != nil {
		return "", err
	}
	removeOld(parent, filepath.Base(target))
	return exe, nil
}

// removeOld deletes the other versions. One that is still open can't be
// renamed; it goes next time.
func removeOld(parent, keep string) {
	entries, _ := os.ReadDir(parent)
	for _, e := range entries {
		if !e.IsDir() || e.Name() == keep {
			continue
		}
		old := filepath.Join(parent, e.Name())
		gone := filepath.Join(parent, "old-"+strings.TrimPrefix(e.Name(), "old-"))
		if err := os.Rename(old, gone); err == nil {
			_ = os.RemoveAll(gone)
		}
	}
}

func extract(f *zip.File, dir string) error {
	if !filepath.IsLocal(f.Name) || strings.HasSuffix(f.Name, "/") {
		return errors.New("unexpected file " + f.Name)
	}
	path := filepath.Join(dir, f.Name) //nolint:gosec // checked just above, and it is our own zip
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	src, err := f.Open()
	if err != nil {
		return err
	}
	defer func() { _ = src.Close() }()
	dst, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o700) //nolint:gosec // a program has to be executable
	if err != nil {
		return err
	}
	_, err = io.Copy(dst, io.LimitReader(src, maxFile))
	return errors.Join(err, dst.Close())
}
