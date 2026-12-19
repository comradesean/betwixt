// Package store is the persistence layer. It is backed by SQLite through
// modernc.org/sqlite, a pure-Go driver, so the server still builds with
// CGO_ENABLED=0 and stays a single static binary.
//
// Not everything is persisted, and that is deliberate. Blood messages are
// long-lived player-authored content and losing them on restart is painful.
// Bloodstains and ghosts are high-volume and inherently disposable — the
// reference keeps them memory-only by default too (BloodstainMemoryCacheOnly and
// GhostMemoryCacheOnly, both true in its RuntimeConfig) — so they stay in memory
// here rather than paying a write for data nobody misses.
//
// The files follow the data's lifetime, one per group of the game package's
// PersistedState interface: bloodmessages.go, counters.go, characters.go and
// rankings.go hold the queries; migrate.go holds the schema they run against.
package store

import (
	"context"
	"database/sql"
	"fmt"

	_ "modernc.org/sqlite"
)

// Store is the database handle.
type Store struct {
	db *sql.DB
}

// Open opens (creating if needed) the database at path and applies the schema.
// A path of ":memory:" gives an ephemeral database, which is what tests use.
func Open(ctx context.Context, path string) (*Store, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("store: open %q: %w", path, err)
	}
	// The driver is not safe for unlimited concurrent writers; SQLite serializes
	// them anyway, so cap the pool rather than let contention surface as
	// "database is locked".
	db.SetMaxOpenConns(1)

	s := &Store{db: db}
	if err := s.migrate(ctx); err != nil {
		_ = db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) Close() error { return s.db.Close() }

// scanner is satisfied by both *sql.Row and *sql.Rows.
type scanner interface{ Scan(dest ...any) error }
