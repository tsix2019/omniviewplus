package store

import (
	"context"
	"database/sql"
)

// AuditEntry is one row of the audit_log table. Detail is a JSON object without secrets.
type AuditEntry struct {
	ID       int64
	At       int64
	UserID   *int64 // nil for anonymous or command-line actions
	Username string
	IP       string
	Action   string
	Target   string
	Detail   string
}

func (s *Store) AppendAudit(ctx context.Context, e AuditEntry) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx,
			`INSERT INTO audit_log (at, user_id, username, ip, action, target, detail) VALUES (?, ?, ?, ?, ?, ?, ?)`,
			e.At, e.UserID, e.Username, e.IP, e.Action, e.Target, e.Detail)
		return err
	})
}

// ListAudit returns entries newest first. beforeID = 0 starts at the newest
// entry; otherwise only entries with id < beforeID are returned. The result is
// never nil.
func (s *Store) ListAudit(ctx context.Context, beforeID int64, limit int) ([]AuditEntry, error) {
	rows, err := s.Reader().QueryContext(ctx,
		`SELECT id, at, user_id, username, ip, action, target, detail FROM audit_log
		 WHERE (? = 0 OR id < ?) ORDER BY id DESC LIMIT ?`, beforeID, beforeID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AuditEntry{}
	for rows.Next() {
		var e AuditEntry
		if err := rows.Scan(&e.ID, &e.At, &e.UserID, &e.Username, &e.IP, &e.Action, &e.Target, &e.Detail); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}
