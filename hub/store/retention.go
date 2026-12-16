package store

import (
	"context"
	"database/sql"
	"fmt"
)

// retentionTables maps each time-series table to its key column and the
// table that lists the valid keys.
var retentionTables = map[string]struct{ keyCol, parent string }{
	"samples_raw":       {"series_id", "series"},
	"samples_1m":        {"series_id", "series"},
	"samples_1h":        {"series_id", "series"},
	"probe_results_raw": {"probe_id", "probes"},
	"probe_results_1h":  {"probe_id", "probes"},
}

// maxKeysPerTx bounds how many series one retention transaction visits, so a
// pass with nothing to delete does not hold the writer for long either.
const maxKeysPerTx = 2000

// DeleteSamplesBefore deletes rows older than cutoffMS from one time-series
// table, at most batch rows per transaction, and returns the total deleted.
func (s *Store) DeleteSamplesBefore(ctx context.Context, table string, cutoffMS int64, batch int) (int64, error) {
	meta, ok := retentionTables[table]
	if !ok {
		return 0, fmt.Errorf("store: %q is not a time-series table", table)
	}
	if batch < 1 {
		return 0, fmt.Errorf("store: batch must be positive")
	}
	ids, err := s.queryIDs(ctx, `SELECT id FROM `+meta.parent+` ORDER BY id`)
	if err != nil {
		return 0, err
	}
	return s.deleteRowsOf(ctx, table, meta.keyCol, ids, cutoffMS, batch)
}

// deleteRowsOf deletes the rows of the keys ids older than cutoffMS from one
// time-series table, at most batch rows and maxKeysPerTx keys per
// transaction, and returns the total deleted. table and keyCol come from
// retentionTables, never from user input.
func (s *Store) deleteRowsOf(ctx context.Context, table, keyCol string, ids []int64, cutoffMS int64, batch int) (int64, error) {
	del := fmt.Sprintf(`DELETE FROM %[1]s WHERE %[2]s = ?1 AND ts IN
		(SELECT ts FROM %[1]s WHERE %[2]s = ?1 AND ts < ?2 ORDER BY ts LIMIT ?3)`, table, keyCol)

	var total int64
	i := 0
	for i < len(ids) {
		var deleted int64
		next := i
		err := s.Write(ctx, func(tx *sql.Tx) error {
			deleted, next = 0, i
			for visited := 0; next < len(ids) && deleted < int64(batch) && visited < maxKeysPerTx; visited++ {
				res, err := tx.ExecContext(ctx, del, ids[next], cutoffMS, int64(batch)-deleted)
				if err != nil {
					return err
				}
				n, err := res.RowsAffected()
				if err != nil {
					return err
				}
				deleted += n
				if deleted < int64(batch) {
					next++ // this key has no more expired rows
				}
			}
			return nil
		})
		if err != nil {
			return total, err
		}
		total += deleted
		i = next
	}
	return total, nil
}

func (s *Store) queryIDs(ctx context.Context, q string) ([]int64, error) {
	rows, err := s.r.QueryContext(ctx, q)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// deleteLoop repeats a "DELETE ... LIMIT ?"-style statement until it deletes
// fewer than batch rows. The statement takes (cutoffMS, batch).
func (s *Store) deleteLoop(ctx context.Context, stmt string, cutoffMS int64, batch int) (int64, error) {
	if batch < 1 {
		return 0, fmt.Errorf("store: batch must be positive")
	}
	var total int64
	for {
		var n int64
		err := s.Write(ctx, func(tx *sql.Tx) error {
			res, err := tx.ExecContext(ctx, stmt, cutoffMS, batch)
			if err != nil {
				return err
			}
			n, err = res.RowsAffected()
			return err
		})
		if err != nil {
			return total, err
		}
		total += n
		if n < int64(batch) {
			return total, nil
		}
	}
}

// DeleteResolvedAlertsBefore deletes alerts that were resolved before cutoffMS.
func (s *Store) DeleteResolvedAlertsBefore(ctx context.Context, cutoffMS int64, batch int) (int64, error) {
	return s.deleteLoop(ctx, `DELETE FROM alerts WHERE id IN
		(SELECT id FROM alerts WHERE resolved_at IS NOT NULL AND resolved_at < ? LIMIT ?)`, cutoffMS, batch)
}

// DeleteAuditBefore deletes audit log entries older than cutoffMS.
func (s *Store) DeleteAuditBefore(ctx context.Context, cutoffMS int64, batch int) (int64, error) {
	return s.deleteLoop(ctx, `DELETE FROM audit_log WHERE id IN
		(SELECT id FROM audit_log WHERE at < ? LIMIT ?)`, cutoffMS, batch)
}
