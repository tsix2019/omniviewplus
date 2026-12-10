package store

import (
	"context"
	"database/sql"
	"errors"
)

// Session is one row of the sessions table. Only the SHA-256 of the cookie value is stored.
type Session struct {
	IDHash    string
	UserID    int64
	CreatedAt int64
	ExpiresAt int64
	IP        string
	UserAgent string
}

func (s *Store) CreateSession(ctx context.Context, se Session) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx,
			`INSERT INTO sessions (id_hash, user_id, created_at, expires_at, ip, user_agent) VALUES (?, ?, ?, ?, ?, ?)`,
			se.IDHash, se.UserID, se.CreatedAt, se.ExpiresAt, se.IP, se.UserAgent)
		return conflictErr(err)
	})
}

// SessionByHash may return an expired row; the caller must check ExpiresAt.
func (s *Store) SessionByHash(ctx context.Context, idHash string) (*Session, error) {
	var se Session
	err := s.Reader().QueryRowContext(ctx,
		`SELECT id_hash, user_id, created_at, expires_at, ip, user_agent FROM sessions WHERE id_hash = ?`, idHash).
		Scan(&se.IDHash, &se.UserID, &se.CreatedAt, &se.ExpiresAt, &se.IP, &se.UserAgent)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &se, nil
}

func (s *Store) ExtendSession(ctx context.Context, idHash string, expiresAt int64) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		return affectedOrNotFound(tx.ExecContext(ctx, `UPDATE sessions SET expires_at = ? WHERE id_hash = ?`, expiresAt, idHash))
	})
}

// DeleteSession removes one session; a missing row is not an error.
func (s *Store) DeleteSession(ctx context.Context, idHash string) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `DELETE FROM sessions WHERE id_hash = ?`, idHash)
		return err
	})
}

// DeleteUserSessions removes every session of the user except exceptHash ("" removes all).
func (s *Store) DeleteUserSessions(ctx context.Context, userID int64, exceptHash string) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `DELETE FROM sessions WHERE user_id = ? AND id_hash <> ?`, userID, exceptHash)
		return err
	})
}

func (s *Store) DeleteExpiredSessions(ctx context.Context, nowMS int64) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `DELETE FROM sessions WHERE expires_at <= ?`, nowMS)
		return err
	})
}
