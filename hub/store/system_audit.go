package store

import (
	"context"
	"database/sql"
	"encoding/json"
)

// InsertSystemAudit records an audit entry for an action taken by the hub itself
// (no user, no request). detail must be JSON-serialisable and must not contain secrets.
func (s *Store) InsertSystemAudit(ctx context.Context, atMS int64, action, target string, detail any) error {
	b, err := json.Marshal(detail)
	if err != nil {
		return err
	}
	return s.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx,
			`INSERT INTO audit_log(at,user_id,username,ip,action,target,detail) VALUES(?,NULL,'system','',?,?,?)`,
			atMS, action, target, string(b))
		return err
	})
}
