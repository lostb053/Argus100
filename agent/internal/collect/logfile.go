package collect

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// fileLog reads the end of a log file on this computer; see Log.Path.
func fileLog(path string) (string, error) {
	path, err := newestLog(path)
	if err != nil {
		return "", folderError(err)
	}
	f, err := os.Open(path) //nolint:gosec // chosen by someone at this computer
	if err != nil {
		return "", folderError(err)
	}
	defer func() { _ = f.Close() }()
	if info, err := f.Stat(); err == nil && info.Size() > logBytes {
		if _, err := f.Seek(-logBytes, io.SeekEnd); err != nil {
			return "", folderError(err)
		}
	}
	b, err := io.ReadAll(io.LimitReader(f, 2*logBytes)) // it may grow meanwhile
	if err != nil {
		return "", folderError(err)
	}
	return readable(string(b)), nil
}

// newestLog returns path itself if it is a file. In a folder it is the newest
// log, and with a * in the last part the newest file that fits.
func newestLog(path string) (string, error) {
	if info, err := os.Stat(path); err == nil && !info.IsDir() {
		return path, nil
	} else if err == nil {
		return newestOf(filepath.Join(path, "*"), true)
	}
	return newestOf(path, false)
}

func newestOf(pattern string, onlyLogs bool) (string, error) {
	files, err := filepath.Glob(pattern)
	if err != nil {
		return "", ErrNoLog
	}
	var newest os.FileInfo
	path := ""
	for _, f := range files {
		if onlyLogs && !isLog.MatchString(f) {
			continue
		}
		if info, err := os.Stat(f); err == nil && info.Mode().IsRegular() && (newest == nil || info.ModTime().After(newest.ModTime())) {
			newest, path = info, f
		}
	}
	if path == "" {
		return "", ErrNoLog
	}
	return path, nil
}

// filesIn lists the files in a folder that fit, each after its time.
func filesIn(dir string, fits *regexp.Regexp) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		if !fits.MatchString(e.Name()) {
			continue
		}
		if info, err := e.Info(); err == nil && info.Mode().IsRegular() {
			out = append(out, fmt.Sprintf("%d %s", info.ModTime().Unix(), filepath.Join(dir, e.Name())))
		}
	}
	return out
}

// onlyLog leaves out texts, which may be anything.
var onlyLog = regexp.MustCompile(`(?i)\.log$`)

// LogsIn implements Controller.
func (*Local) LogsIn(ctx context.Context, folders []string) (map[string][]string, error) {
	found := map[string][]string{}
	for _, f := range folders {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		dir := f
		if rest, ok := strings.CutPrefix(f, "~/"); ok {
			home, err := os.UserHomeDir()
			if err != nil {
				continue
			}
			dir = filepath.Join(home, rest)
		}
		var lines []string
		if info, err := os.Stat(dir); err != nil {
			continue
		} else if !info.IsDir() {
			if onlyLog.MatchString(dir) {
				found[f] = []string{dir}
			}
			continue
		}
		for _, below := range logFolders {
			fits := isLog
			if below == "" {
				fits = onlyLog
			}
			lines = append(lines, filesIn(filepath.Join(dir, filepath.FromSlash(below)), fits)...)
		}
		if logs := likelyLogs(lines, filepath.Dir); len(logs) > 0 {
			found[f] = logs
		}
	}
	return found, nil
}

// Read implements Controller.
func (*Local) Read(_ context.Context, path string) ([]byte, error) {
	info, err := os.Stat(path)
	switch {
	case errors.Is(err, fs.ErrNotExist) || err == nil && !info.Mode().IsRegular():
		return nil, errNoFile
	case err != nil:
		return nil, folderError(err)
	case info.Size() > maxText:
		return nil, errLongFile
	}
	b, err := os.ReadFile(path) //nolint:gosec // chosen by someone at this computer
	if err != nil {
		return nil, folderError(err)
	}
	return b, nil
}
