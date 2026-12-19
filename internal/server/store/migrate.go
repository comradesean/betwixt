package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
)

// migrate creates the schema. Safe to run on every start.
func (s *Store) migrate(ctx context.Context) error {
	const schema = `
CREATE TABLE IF NOT EXISTS blood_messages (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
    player_id    INTEGER NOT NULL,
    character_id INTEGER NOT NULL,
    account_id   TEXT    NOT NULL,
    area_id      INTEGER NOT NULL,
    cell_id      INTEGER NOT NULL,
    data         BLOB    NOT NULL,
    rating       INTEGER NOT NULL DEFAULT 0,
    created_at   INTEGER NOT NULL DEFAULT (unixepoch())
);
-- Listings always filter by area and then by a set of cells, so this is the
-- query shape that matters.
CREATE INDEX IF NOT EXISTS idx_blood_messages_area_cell
    ON blood_messages(area_id, cell_id);

-- Cumulative world statistics. A generic table rather than a total_deaths
-- column: RequestNotifyKillEnemy and RequestNotifyBuyItem are the same shape of
-- statistic and already arrive unhandled.
CREATE TABLE IF NOT EXISTS counters (
    name  TEXT    PRIMARY KEY,
    value INTEGER NOT NULL DEFAULT 0
);

-- Players, keyed by the PSN account id the client logs in with.
--
-- The point of persisting these is a STABLE player id: the same account gets the
-- same id across restarts, so anything another client cached about it stays
-- valid. Ids are AUTOINCREMENT so they are never reused even after deletes, and
-- start high for the same reason message ids do.
CREATE TABLE IF NOT EXISTS players (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    account_id TEXT    NOT NULL UNIQUE,
    created_at INTEGER NOT NULL DEFAULT (unixepoch()),
    last_seen  INTEGER NOT NULL DEFAULT (unixepoch())
);

-- Characters. character_id is the CLIENT'S local slot number (1, 2, 3...), not a
-- global id, so it is only meaningful alongside its player — hence the composite
-- key. Every protocol message that names a character names its player too.
CREATE TABLE IF NOT EXISTS characters (
    player_id    INTEGER NOT NULL,
    character_id INTEGER NOT NULL,
    data         BLOB    NOT NULL DEFAULT x'',
    status       BLOB    NOT NULL DEFAULT x'',
    updated_at   INTEGER NOT NULL DEFAULT (unixepoch()),
    PRIMARY KEY (player_id, character_id)
);

-- Power-stone leaderboard, one row per character.
--
-- Keyed by (player_id, character_id) for the reason above: character_id alone is
-- a per-player slot, so keying on it would merge every player's character 1 into
-- a single board entry.
--
-- Ranks are NOT stored. They are derived on read, so they cannot go stale
-- against the scores they describe — the reference keeps them as columns and has
-- to maintain them.
CREATE TABLE IF NOT EXISTS power_stone_rankings (
    player_id    INTEGER NOT NULL,
    character_id INTEGER NOT NULL,
    score        INTEGER NOT NULL DEFAULT 0,
    data         BLOB    NOT NULL,
    updated_at   INTEGER NOT NULL DEFAULT (unixepoch()),
    PRIMARY KEY (player_id, character_id)
);
CREATE INDEX IF NOT EXISTS idx_power_stone_score
    ON power_stone_rankings(score DESC);
`
	if _, err := s.db.ExecContext(ctx, schema); err != nil {
		return fmt.Errorf("store: migrate: %w", err)
	}

	// Push the id sequence past the low range, once, without disturbing a
	// database that has already issued higher ids. sqlite_sequence holds the
	// highest id ever used for an AUTOINCREMENT table.
	if _, err := s.db.ExecContext(ctx,
		`INSERT INTO sqlite_sequence(name, seq) SELECT 'blood_messages', ?
		   WHERE NOT EXISTS (SELECT 1 FROM sqlite_sequence WHERE name = 'blood_messages')`,
		firstMessageID-1); err != nil {
		return fmt.Errorf("store: seed message id sequence: %w", err)
	}
	if _, err := s.db.ExecContext(ctx,
		`UPDATE sqlite_sequence SET seq = ? WHERE name = 'blood_messages' AND seq < ?`,
		firstMessageID-1, firstMessageID-1); err != nil {
		return fmt.Errorf("store: raise message id sequence: %w", err)
	}
	if _, err := s.db.ExecContext(ctx,
		`INSERT INTO sqlite_sequence(name, seq) SELECT 'players', ?
		   WHERE NOT EXISTS (SELECT 1 FROM sqlite_sequence WHERE name = 'players')`,
		firstPlayerID-1); err != nil {
		return fmt.Errorf("store: seed player id sequence: %w", err)
	}
	if _, err := s.db.ExecContext(ctx,
		`UPDATE sqlite_sequence SET seq = ? WHERE name = 'players' AND seq < ?`,
		firstPlayerID-1, firstPlayerID-1); err != nil {
		return fmt.Errorf("store: raise player id sequence: %w", err)
	}
	return s.migratePowerStoneKey(ctx)
}

// migratePowerStoneKey rebuilds the leaderboard if it still carries the original
// character_id-only primary key.
//
// That key was wrong: character_id is the client's local slot number, so every
// player has a character 1 and they all collided onto one row. CREATE TABLE IF
// NOT EXISTS cannot fix an existing table, and inserts against the old shape fail
// outright once the code expects a composite key — so the table is rebuilt,
// carrying its rows across rather than dropping them.
func (s *Store) migratePowerStoneKey(ctx context.Context) error {
	var ddl string
	err := s.db.QueryRowContext(ctx,
		`SELECT sql FROM sqlite_master WHERE type = 'table' AND name = 'power_stone_rankings'`).
		Scan(&ddl)
	if err == sql.ErrNoRows {
		return nil
	}
	if err != nil {
		return fmt.Errorf("store: inspect power_stone_rankings: %w", err)
	}
	if !strings.Contains(ddl, "character_id INTEGER PRIMARY KEY") {
		return nil
	}

	// The index belongs to the old table and goes with it, so it is recreated.
	const rebuild = `
ALTER TABLE power_stone_rankings RENAME TO power_stone_rankings_old;
CREATE TABLE power_stone_rankings (
    player_id    INTEGER NOT NULL,
    character_id INTEGER NOT NULL,
    score        INTEGER NOT NULL DEFAULT 0,
    data         BLOB    NOT NULL,
    updated_at   INTEGER NOT NULL DEFAULT (unixepoch()),
    PRIMARY KEY (player_id, character_id)
);
INSERT INTO power_stone_rankings(player_id, character_id, score, data, updated_at)
    SELECT player_id, character_id, score, data, updated_at FROM power_stone_rankings_old;
DROP TABLE power_stone_rankings_old;
CREATE INDEX IF NOT EXISTS idx_power_stone_score ON power_stone_rankings(score DESC);
`
	if _, err := s.db.ExecContext(ctx, rebuild); err != nil {
		return fmt.Errorf("store: rebuild power_stone_rankings key: %w", err)
	}
	return nil
}
