package collect

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// File is one file in a folder.
type File struct {
	Name     string    `json:"name"`
	Modified time.Time `json:"modified"`
	Size     int64     `json:"size,omitempty"` // 0 when it wasn't looked at
}

// FolderReader is a collector that can also look into folders.
type FolderReader interface {
	// Newest returns the newest file in the folder at path and all below it, or
	// the file at path itself. Empty files don't count, since that is what a
	// failed backup leaves behind, and neither do those from the future: they would
	// stay the newest whatever happens. Without any file the result is nil.
	//
	// It may be content with the first one that is newer than enough, to spare
	// the drive. When it ran out of time, the result is the newest one so far,
	// next to ErrTooMany.
	Newest(ctx context.Context, path string, enough time.Time) (*File, error)
}

// ahead is how far in the future a file's time may be. Clocks and time zones
// differ a little.
const ahead = 24 * time.Hour

// Reasons why a folder can't be looked into.
var (
	ErrNoFolder = errors.New("there is no such folder")
	ErrDenied   = errors.New("access denied")
	ErrTooMany  = errors.New("there are too many files to look through")
)

// Newest implements FolderReader.
func (*Local) Newest(ctx context.Context, path string, enough time.Time) (*File, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, folderError(err)
	}
	n := newest{ctx: ctx, enough: enough, latest: time.Now().Add(ahead)}
	if info.IsDir() {
		n.walk(path)
	} else {
		n.see(info)
	}
	switch {
	case ctx.Err() != nil:
		return n.file, folderError(ctx.Err())
	case n.file == nil && n.err != nil:
		return nil, folderError(n.err)
	}
	return n.file, nil // the root of a drive always has something nobody may read
}

// newest looks for the newest file.
type newest struct {
	ctx    context.Context
	enough time.Time
	latest time.Time // anything after it doesn't count
	file   *File
	err    error // the first one
}

// see reports whether the file is new enough to stop.
func (n *newest) see(f fs.FileInfo) bool {
	if f.Size() == 0 || f.ModTime().After(n.latest) {
		return false
	}
	if n.file == nil || f.ModTime().After(n.file.Modified) {
		n.file = &File{f.Name(), f.ModTime(), f.Size()}
	}
	return f.ModTime().After(n.enough)
}

func (n *newest) failed(err error) {
	if n.err == nil && !errors.Is(err, fs.ErrNotExist) { // that one was deleted just now
		n.err = err
	}
}

// walk reports whether to stop. It starts with the last name, as many backups
// are named by their date.
func (n *newest) walk(dir string) bool {
	entries, err := os.ReadDir(dir)
	if err != nil {
		n.failed(err)
	}
	for _, e := range slices.Backward(entries) {
		if n.ctx.Err() != nil {
			return true
		}
		if e.IsDir() {
			if n.walk(filepath.Join(dir, e.Name())) {
				return true
			}
			continue
		}
		if e.Type()&^fs.ModeIrregular != 0 { // irregular ones are e.g. files kept in a cloud
			continue
		}
		info, err := e.Info()
		if err != nil {
			n.failed(err)
		} else if n.see(info) {
			return true
		}
	}
	return false
}

func folderError(err error) error {
	var pe *fs.PathError
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return ErrNoFolder
	case errors.Is(err, fs.ErrPermission):
		return ErrDenied
	case errors.Is(err, context.DeadlineExceeded):
		return ErrTooMany
	case errors.As(err, &pe):
		return pe.Err // without the path, which the user knows
	}
	return err
}

// linuxNewestScript prints the time there, how the search ended, the newest file
// after its time, and the first complaint. Each may be missing but the first.
func linuxNewestScript(path string) string {
	return `LC_ALL=C; export LC_ALL; p=` + quote(path) + `
now=$(date +%s); echo "now $now"
[ -e "$p" ] || { echo "exit missing"; exit 0; }
{ timeout 100 find -H "$p" -type f -size +0 -exec stat -c '%Y %s %n' {} + 2>&1; echo "exit $?"; } | awk -v latest=$((now + 86400)) '
/^[0-9]+ [0-9]+ / { if ($1 + 0 > m && $1 + 0 <= latest + 0) { m = $1 + 0; file = $0 }; next }
/^exit / { end = $0; next }
why == "" { why = $0 }
END { print end; print file; print why }'
`
}

// Newest implements FolderReader.
func (s *SSH) Newest(ctx context.Context, path string, _ time.Time) (*File, error) {
	out, err := s.aside(ctx, linuxNewestScript(path))
	if err != nil {
		return nil, err
	}
	return parseNewest(out, time.Now())
}

func parseNewest(out string, now time.Time) (*File, error) {
	line := append(strings.Split(out, "\n"), "", "", "", "")
	odd := fmt.Errorf("unexpected answer %q", out)
	there, err := strconv.ParseInt(strings.TrimPrefix(line[0], "now "), 10, 64)
	if err != nil {
		return nil, odd
	}
	var f *File
	if part := strings.SplitN(line[2], " ", 3); len(part) == 3 {
		sec, err := strconv.ParseInt(part[0], 10, 64)
		size, err2 := strconv.ParseInt(part[1], 10, 64)
		if err != nil || err2 != nil {
			return nil, odd
		}
		path := part[2]
		// Its clock may be wrong, so only the age counts.
		f = &File{path[strings.LastIndex(path, "/")+1:], now.Add(-time.Duration(there-sec) * time.Second), size}
	}
	switch why := line[3]; {
	case line[1] == "exit missing":
		return nil, ErrNoFolder
	case line[1] == "exit 124": // from timeout
		return f, ErrTooMany
	case f != nil || line[1] == "exit 0":
		return f, nil
	case strings.HasSuffix(why, "Permission denied"):
		return nil, ErrDenied
	case why != "":
		return nil, errors.New(why)
	}
	return nil, odd
}
