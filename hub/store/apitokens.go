package store

import (
	"context"
	"database/sql"
	"errors"
)

// APIToken is one row of the api_tokens table (the hash is never read back).
type APIToken struct {
	ID         int64
	UserID     int64
	Name       string
	Scope      string // read | write
	ExpiresAt  *int64 // nil never expires
	LastUsedAt *int64
	CreatedAt  int64
}

const apiTokenCols = `id, user_id, name, scope, expires_at, last_used_at, created_at`

func scanAPIToken(row anyRow) (*APIToken, error) {
	var t APIToken
	err := row.Scan(&t.ID, &t.UserID, &t.Name, &t.Scope, &t.ExpiresAt, &t.LastUsedAt, &t.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &t, nil
}

func (s *Store) CreateAPIToken(ctx context.Context, userID int64, name, tokenHash, scope string, expiresAt *int64, nowMS int64) (int64, error) {
	var id int64
	err := s.Write(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx,
			`INSERT INTO api_tokens (user_id, name, token_hash, scope, expires_at, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
			userID, name, tokenHash, scope, expiresAt, nowMS)
		if err != nil {
			return conflictErr(err)
		}
		id, err = res.LastInsertId()
		return err
	})
	return id, err
}

func (s *Store) ListAPITokens(ctx context.Context, userID int64) ([]APIToken, error) {
	rows, err := s.Reader().QueryContext(ctx,
		`SELECT `+apiTokenCols+` FROM api_tokens WHERE user_id = ? ORDER BY id`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []APIToken
	for rows.Next() {
		t, err := scanAPIToken(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *t)
	}
	return out, rows.Err()
}

// APITokenByHash is for authentication only. It may return an expired token;
// the caller must check ExpiresAt.
func (s *Store) APITokenByHash(ctx context.Context, tokenHash string) (*APIToken, error) {
	return scanAPIToken(s.Reader().QueryRowContext(ctx,
		`SELECT `+apiTokenCols+` FROM api_tokens WHERE token_hash = ?`, tokenHash))
}

// TouchAPIToken records last use. It deliberately ignores zero affected rows:
// the token may have been deleted concurrently.
func (s *Store) TouchAPIToken(ctx context.Context, id int64, nowMS int64) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `UPDATE api_tokens SET last_used_at = ? WHERE id = ?`, nowMS, id)
		return err
	})
}

// DeleteAPIToken removes a token owned by userID; someone else's token yields ErrNotFound.
func (s *Store) DeleteAPIToken(ctx context.Context, userID, id int64) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		return affectedOrNotFound(tx.ExecContext(ctx, `DELETE FROM api_tokens WHERE id = ? AND user_id = ?`, id, userID))
	})
}
