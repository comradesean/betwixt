package store

import (
	"context"
	"database/sql"
	"fmt"
)

// BloodMessage is one persisted message.
type BloodMessage struct {
	ID          uint32
	PlayerID    uint32
	CharacterID uint32
	AccountID   string
	AreaID      uint32
	CellID      uint32
	Data        []byte
	Rating      int64
}

// firstMessageID is where blood-message ids start.
//
// Ids must NEVER be reused, and not merely within one database: clients cache
// evaluation state by message id across sessions, so handing a fresh message an
// id a client has already rated makes it grey out the rate option for a message
// it has never seen. That is exactly what happened when this store replaced an
// in-memory one and numbering restarted at 1.
//
// AUTOINCREMENT (as opposed to a plain INTEGER PRIMARY KEY) guarantees ids are
// never reused within this database even after deletes. Starting well above the
// small ids any earlier in-memory run handed out keeps new ids clear of what existing
// clients already remember.
const firstMessageID = 100000

// AddBloodMessage inserts a message and returns its assigned id.
func (s *Store) AddBloodMessage(ctx context.Context, m *BloodMessage) (uint32, error) {
	res, err := s.db.ExecContext(ctx,
		`INSERT INTO blood_messages
		   (player_id, character_id, account_id, area_id, cell_id, data, rating)
		 VALUES (?, ?, ?, ?, ?, ?, ?)`,
		m.PlayerID, m.CharacterID, m.AccountID, m.AreaID, m.CellID, m.Data, m.Rating)
	if err != nil {
		return 0, fmt.Errorf("store: insert blood message: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, fmt.Errorf("store: blood message id: %w", err)
	}
	return uint32(id), nil
}

// RemoveBloodMessage deletes a message.
func (s *Store) RemoveBloodMessage(ctx context.Context, id uint32) error {
	if _, err := s.db.ExecContext(ctx, `DELETE FROM blood_messages WHERE id = ?`, id); err != nil {
		return fmt.Errorf("store: delete blood message %d: %w", id, err)
	}
	return nil
}

// GetBloodMessage returns one message by id.
func (s *Store) GetBloodMessage(ctx context.Context, id uint32) (*BloodMessage, bool, error) {
	row := s.db.QueryRowContext(ctx,
		`SELECT id, player_id, character_id, account_id, area_id, cell_id, data, rating
		   FROM blood_messages WHERE id = ?`, id)
	m, err := scanBloodMessage(row)
	if err == sql.ErrNoRows {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("store: get blood message %d: %w", id, err)
	}
	return m, true, nil
}

// EvaluateBloodMessage increments a message's rating and returns the new total.
func (s *Store) EvaluateBloodMessage(ctx context.Context, id uint32) (int64, bool, error) {
	res, err := s.db.ExecContext(ctx,
		`UPDATE blood_messages SET rating = rating + 1 WHERE id = ?`, id)
	if err != nil {
		return 0, false, fmt.Errorf("store: evaluate blood message %d: %w", id, err)
	}
	if n, err := res.RowsAffected(); err == nil && n == 0 {
		return 0, false, nil
	}
	var rating int64
	if err := s.db.QueryRowContext(ctx,
		`SELECT rating FROM blood_messages WHERE id = ?`, id).Scan(&rating); err != nil {
		return 0, false, fmt.Errorf("store: read rating %d: %w", id, err)
	}
	return rating, true, nil
}

// BloodMessagesInCells returns up to limit messages in the area, restricted to
// the given cells. An empty cells slice means any cell in the area.
func (s *Store) BloodMessagesInCells(ctx context.Context, areaID uint32, cells []uint32, limit int) ([]*BloodMessage, error) {
	q := `SELECT id, player_id, character_id, account_id, area_id, cell_id, data, rating
	        FROM blood_messages WHERE area_id = ?`
	args := []any{areaID}
	if len(cells) > 0 {
		q += ` AND cell_id IN (`
		for i, c := range cells {
			if i > 0 {
				q += `,`
			}
			q += `?`
			args = append(args, c)
		}
		q += `)`
	}
	// Newest first, so a busy area shows recent messages rather than whichever
	// happened to be inserted first.
	q += ` ORDER BY id DESC`
	if limit > 0 {
		q += ` LIMIT ?`
		args = append(args, limit)
	}

	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("store: list blood messages: %w", err)
	}
	defer rows.Close()

	var out []*BloodMessage
	for rows.Next() {
		m, err := scanBloodMessage(rows)
		if err != nil {
			return nil, fmt.Errorf("store: scan blood message: %w", err)
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func scanBloodMessage(sc scanner) (*BloodMessage, error) {
	var m BloodMessage
	if err := sc.Scan(&m.ID, &m.PlayerID, &m.CharacterID, &m.AccountID,
		&m.AreaID, &m.CellID, &m.Data, &m.Rating); err != nil {
		return nil, err
	}
	return &m, nil
}
