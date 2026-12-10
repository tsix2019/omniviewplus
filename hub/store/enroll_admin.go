package store

import (
	"context"
	"database/sql"
)

// EnrollTokenRow is the management view of one enroll_tokens row (the hash is never read back).
type EnrollTokenRow struct {
	ID        int64
	Name      string
	Group     string
	ExpiresAt *int64 // nil never expires
	MaxUses   int    // 0 unlimited
	Uses      int
	CreatedAt int64
}

// CreateEnrollToken stores an enroll token by its hash only; a duplicate hash returns ErrConflict.
func (s *Store) CreateEnrollToken(ctx context.Context, name, tokenHash, group string, expiresAt *int64, maxUses int, nowMS int64) (int64, error) {
	var id int64
	err := s.Write(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx,
			`INSERT INTO enroll_tokens (name, token_hash, grp, expires_at, max_uses, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
			name, tokenHash, group, expiresAt, maxUses, nowMS)
		if err != nil {
			return conflictErr(err)
		}
		id, err = res.LastInsertId()
		return err
	})
	return id, err
}

// ListEnrollTokens returns all enroll tokens oldest first; the result is never nil.
func (s *Store) ListEnrollTokens(ctx context.Context) ([]EnrollTokenRow, error) {
	rows, err := s.Reader().QueryContext(ctx,
		`SELECT id, name, grp, expires_at, max_uses, uses, created_at FROM enroll_tokens ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []EnrollTokenRow{}
	for rows.Next() {
		var t EnrollTokenRow
		if err := rows.Scan(&t.ID, &t.Name, &t.Group, &t.ExpiresAt, &t.MaxUses, &t.Uses, &t.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (s *Store) DeleteEnrollToken(ctx context.Context, id int64) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		return affectedOrNotFound(tx.ExecContext(ctx, `DELETE FROM enroll_tokens WHERE id = ?`, id))
	})
}
