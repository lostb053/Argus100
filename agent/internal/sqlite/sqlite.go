// Package sqlite opens the agent's database files.
package sqlite

import (
	"database/sql"
	"fmt"
	"net/url"
	"path/filepath"

	_ "modernc.org/sqlite" // pure Go driver, so the builds stay free of cgo
)

// Open opens or creates the database at path and runs schema on it.
func Open(path, schema string) (*sql.DB, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	// As a URI, so characters such as "!" or "#" in the folder name are safe.
	p := filepath.ToSlash(abs)
	if p[0] != '/' {
		p = "/" + p // C:/dir becomes file:///C:/dir
	}
	u := url.URL{Scheme: "file", Path: p, RawQuery: "_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)"}
	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(schema); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("prepare: %w", err)
	}
	return db, nil
}
