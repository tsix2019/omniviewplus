package store

import (
	"context"
	"database/sql"
)

// Silence is one row of the silences table.
type Silence struct {
	ID         int64
	ScopeType  string // global | group | device
	ScopeValue string
	StartsAt   int64
	EndsAt     int64
	Reason     string
	CreatedBy  string
	CreatedAt  int64
}

func (s *Store) CreateSilence(ctx context.Context, sl *Silence) (int64, error) {
	var id int64
	err := s.Write(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx,
			`INSERT INTO silences(scope_type,scope_value,starts_at,ends_at,reason,created_by,created_at) VALUES(?,?,?,?,?,?,?)`,
			sl.ScopeType, sl.ScopeValue, sl.StartsAt, sl.EndsAt, sl.Reason, sl.CreatedBy, sl.CreatedAt)
		if err != nil {
			return err
		}
		id, err = res.LastInsertId()
		return err
	})
	return id, err
}

func (s *Store) DeleteSilence(ctx context.Context, id int64) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `DELETE FROM silences WHERE id=?`, id)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotFound
		}
		return nil
	})
}

// ListSilences returns every silence, newest first, including expired ones. The result is never nil.
func (s *Store) ListSilences(ctx context.Context) ([]Silence, error) {
	rows, err := s.Reader().QueryContext(ctx,
		`SELECT id,scope_type,scope_value,starts_at,ends_at,reason,created_by,created_at FROM silences ORDER BY id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Silence{}
	for rows.Next() {
		var sl Silence
		if err := rows.Scan(&sl.ID, &sl.ScopeType, &sl.ScopeValue, &sl.StartsAt, &sl.EndsAt, &sl.Reason, &sl.CreatedBy, &sl.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, sl)
	}
	return out, rows.Err()
}
