// Package store owns shmail's SQLite database: opening it, applying the
// embedded migrations, and the queries on top of the schema.
package store

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	_ "modernc.org/sqlite"
)

// Store is a handle to the shmail SQLite database.
type Store struct {
	db   *sql.DB
	path string
}

// Open opens (creating if needed) the SQLite database at path and applies any
// pending migrations.
func Open(path string) (*Store, error) {
	if strings.TrimSpace(path) == "" {
		return nil, errors.New("store: empty database path")
	}
	if path != ":memory:" {
		dir := filepath.Dir(path)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, fmt.Errorf("create database directory: %w", err)
		}
	}

	db, err := sql.Open("sqlite", dsn(path))
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	// One connection keeps SQLite writes serialized and avoids SQLITE_BUSY
	// between our own goroutines; traffic is tiny, so this costs nothing.
	db.SetMaxOpenConns(1)

	if err := db.Ping(); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("ping database: %w", err)
	}
	if err := migrate(db); err != nil {
		_ = db.Close()
		return nil, err
	}
	if path != ":memory:" {
		for _, name := range []string{path, path + "-wal", path + "-shm"} {
			if _, err := os.Stat(name); err == nil {
				_ = os.Chmod(name, 0o600)
			}
		}
	}
	return &Store{db: db, path: path}, nil
}

func dsn(path string) string {
	base := "file:" + filepath.ToSlash(path)
	if path == ":memory:" {
		base = "file::memory:"
	}
	return base + "?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)&_pragma=synchronous(NORMAL)"
}

// Close closes the underlying database.
func (s *Store) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}

// DB exposes the underlying handle for tests and future queries.
func (s *Store) DB() *sql.DB { return s.db }

// Path returns the database path this store was opened with.
func (s *Store) Path() string { return s.path }
