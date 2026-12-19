package store

import (
	"context"
	"database/sql"
	"fmt"
)

// Character is one persisted character slot.
type Character struct {
	PlayerID    uint32
	CharacterID uint32
	Data        []byte
	Status      []byte
}

// firstPlayerID keeps player ids clear of low numbers, for the same reason
// message ids start high: clients cache state keyed by server-assigned id.
const firstPlayerID = 100000

// PlayerID returns the stable id for an account, creating it on first sight.
//
// The same PSN account always gets the same id, which is the whole point: player
// ids appear in blood messages, signs and the leaderboard, and other clients
// cache them. Handing an account a new id every restart would make all of that
// stale state point at the wrong person.
func (s *Store) PlayerID(ctx context.Context, accountID string) (uint32, error) {
	if accountID == "" {
		return 0, fmt.Errorf("store: player id for empty account")
	}
	// ON CONFLICT DO UPDATE rather than DO NOTHING: an unchanged row still needs
	// to RETURN its id, and DO NOTHING returns no row at all.
	var id uint32
	err := s.db.QueryRowContext(ctx,
		`INSERT INTO players(account_id) VALUES(?)
		   ON CONFLICT(account_id) DO UPDATE SET last_seen = unixepoch()
		 RETURNING id`, accountID).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("store: player id for %q: %w", accountID, err)
	}
	return id, nil
}

// SaveCharacterData records a character's opaque save blob, leaving its status
// untouched. The two arrive on different opcodes at different rates.
func (s *Store) SaveCharacterData(ctx context.Context, playerID, characterID uint32, data []byte) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO characters(player_id, character_id, data) VALUES(?, ?, ?)
		   ON CONFLICT(player_id, character_id) DO UPDATE SET
		     data = excluded.data, updated_at = unixepoch()`,
		playerID, characterID, data)
	if err != nil {
		return fmt.Errorf("store: save character %d/%d: %w", playerID, characterID, err)
	}
	return nil
}

// SaveCharacterStatus records the periodic status blob that drives matchmaking.
func (s *Store) SaveCharacterStatus(ctx context.Context, playerID, characterID uint32, status []byte) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO characters(player_id, character_id, status) VALUES(?, ?, ?)
		   ON CONFLICT(player_id, character_id) DO UPDATE SET
		     status = excluded.status, updated_at = unixepoch()`,
		playerID, characterID, status)
	if err != nil {
		return fmt.Errorf("store: save status %d/%d: %w", playerID, characterID, err)
	}
	return nil
}

// GetCharacter returns one character, or false if the player has no such slot.
func (s *Store) GetCharacter(ctx context.Context, playerID, characterID uint32) (*Character, bool, error) {
	var c Character
	err := s.db.QueryRowContext(ctx,
		`SELECT player_id, character_id, data, status FROM characters
		   WHERE player_id = ? AND character_id = ?`, playerID, characterID).
		Scan(&c.PlayerID, &c.CharacterID, &c.Data, &c.Status)
	if err == sql.ErrNoRows {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("store: get character %d/%d: %w", playerID, characterID, err)
	}
	return &c, true, nil
}

// CharacterIDs returns every slot a player has, ascending.
func (s *Store) CharacterIDs(ctx context.Context, playerID uint32) ([]uint32, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT character_id FROM characters WHERE player_id = ? ORDER BY character_id`, playerID)
	if err != nil {
		return nil, fmt.Errorf("store: list characters for %d: %w", playerID, err)
	}
	defer rows.Close()

	var out []uint32
	for rows.Next() {
		var id uint32
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("store: scan character id: %w", err)
		}
		out = append(out, id)
	}
	return out, rows.Err()
}
