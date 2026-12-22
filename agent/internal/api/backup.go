package api

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"sync"
	"time"
)

const (
	backupTimeout = 10 * time.Minute
	maxBackup     = 4 << 30
	// inMemory is how much of an upload is not put in a temporary file.
	inMemory = 16 << 20
)

// Backups saves everything to a file and brings it back.
type Backups struct {
	Write func(w io.Writer, password string) error
	// Restore checks a backup and prepares it. It is in place after Restart.
	Restore func(r io.ReaderAt, size int64, password string) error
	Restart func()
}

// register adds, only for requests from the agent's own computer:
//
//	POST /v1/backup   everything as a zip, its keys encrypted with a password
//	POST /v1/restore  a form with that file and the password; then it restarts
func (b Backups) register(local func(string, http.HandlerFunc)) {
	if b.Write == nil {
		return
	}
	var busy sync.Mutex
	one := func(h http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if !busy.TryLock() {
				fail(w, http.StatusConflict, "a backup or restore is already running")
				return
			}
			defer busy.Unlock()
			rc := http.NewResponseController(w)
			_ = rc.SetWriteDeadline(time.Now().Add(backupTimeout)) // not supported by test recorders
			_ = rc.SetReadDeadline(time.Now().Add(backupTimeout))
			h(w, r)
		}
	}
	local("POST /v1/backup", one(b.save))
	local("POST /v1/restore", one(b.restore))
}

func (b Backups) save(w http.ResponseWriter, r *http.Request) {
	var in struct{ Password string }
	if !readJSON(w, r, &in) {
		return
	}
	// Written to a file first: once the answer has begun, it can't fail any more.
	f, err := os.CreateTemp("", "argus-backup-*")
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	defer func() { _ = f.Close(); _ = os.Remove(f.Name()) }()
	if err := b.Write(f, in.Password); err != nil {
		slog.Error("backup", "err", err)
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="argus-agent-%s.zip"`, time.Now().Format("2006-01-02")))
	w.Header().Set("Cache-Control", "no-store")
	http.ServeContent(w, r.WithContext(context.WithoutCancel(r.Context())), "", time.Time{}, f)
}

func (b Backups) restore(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxBackup)
	if err := r.ParseMultipartForm(inMemory); err != nil { //nolint:gosec // limited just above
		fail(w, http.StatusBadRequest, "the file could not be read")
		return
	}
	defer func() { _ = r.MultipartForm.RemoveAll() }()
	f, h, err := r.FormFile("file")
	if err != nil {
		fail(w, http.StatusBadRequest, "choose the backup file")
		return
	}
	defer func() { _ = f.Close() }()
	if err := b.Restore(f, h.Size, r.FormValue("password")); err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	slog.Info("backup ready to be restored, restarting")
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	b.Restart() // the server finishes this answer before it stops
}
