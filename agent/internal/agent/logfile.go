package agent

import (
	"os"
	"sync"
)

// maxLog is how big the log gets before a new one is started. The one before is
// kept beside it.
const maxLog = 5 << 20

const oldLog = ".old"

// logFile is a log that doesn't grow without end.
type logFile struct {
	path string
	most int64

	mu   sync.Mutex
	f    *os.File
	size int64
}

func openLog(path string, most int64) (*logFile, error) {
	l := &logFile{path: path, most: most}
	return l, l.open()
}

func (l *logFile) open() error {
	f, err := os.OpenFile(l.path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	l.f, l.size = f, 0
	if info, err := f.Stat(); err == nil {
		l.size = info.Size()
	}
	return nil
}

func (l *logFile) Write(b []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.size > 0 && l.size+int64(len(b)) > l.most {
		l.next()
	}
	if l.f == nil {
		return 0, os.ErrClosed
	}
	n, err := l.f.Write(b)
	l.size += int64(n)
	return n, err
}

// next starts a new log. If the old one can't be moved, such as while an editor
// holds it, it is started anew instead: what is lost then is old.
func (l *logFile) next() {
	_ = l.f.Close()
	l.f = nil
	if os.Rename(l.path, l.path+oldLog) != nil {
		_ = os.Truncate(l.path, 0)
	}
	_ = l.open() // or nothing is logged until the next start
}

func (l *logFile) Close() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.f == nil {
		return nil
	}
	return l.f.Close()
}
