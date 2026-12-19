package store

import (
	"context"
	"database/sql"
	"fmt"
)

// AddCounter adds delta to a named counter, creating it if absent, and returns
// the new value.
//
// Counters are cumulative world statistics — low-volume and meaningless if they
// reset, which is why these are persisted where bloodstains and ghosts are not.
func (s *Store) AddCounter(ctx context.Context, name string, delta int64) (int64, error) {
	var value int64
	err := s.db.QueryRowContext(ctx,
		`INSERT INTO counters(name, value) VALUES(?, ?)
		   ON CONFLICT(name) DO UPDATE SET value = value + excluded.value
		 RETURNING value`, name, delta).Scan(&value)
	if err != nil {
		return 0, fmt.Errorf("store: add counter %q: %w", name, err)
	}
	return value, nil
}

// Counter returns a named counter, or 0 if it has never been set.
func (s *Store) Counter(ctx context.Context, name string) (int64, error) {
	var value int64
	err := s.db.QueryRowContext(ctx,
		`SELECT value FROM counters WHERE name = ?`, name).Scan(&value)
	if err == sql.ErrNoRows {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("store: read counter %q: %w", name, err)
	}
	return value, nil
}
