package store

import (
	"context"
	"database/sql"
	"strconv"
)

// GetProbe returns one probe, or ErrNotFound. It is ProbeByID, kept for the
// phase-1 callers; it reads hub probes (DeviceID 0) too.
func (s *Store) GetProbe(ctx context.Context, id int64) (*Probe, error) {
	return s.ProbeByID(ctx, id)
}

// CreateProbe inserts p (ID, LastOK and LastCheckedAt are ignored) and returns the new id.
func (s *Store) CreateProbe(ctx context.Context, p Probe, nowMS int64) (int64, error) {
	var id int64
	err := s.Write(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx,
			`INSERT INTO probes (device_id, name, kind, target, interval_sec, timeout_sec, expect, expect_status,
			                     severity, enabled, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			p.DeviceID, p.Name, p.Kind, p.Target, p.IntervalSec, p.TimeoutSec, p.Expect, p.ExpectStatus,
			p.Severity, p.Enabled, nowMS)
		if err != nil {
			return err
		}
		id, err = res.LastInsertId()
		return err
	})
	return id, err
}

// DeleteProbe removes the probe, its stored results, the silences scoped to
// it and its status page items, and resolves its firing alert. SQLite reuses
// the id of the newest probe once it is deleted, and a recurring silence never
// ends, so a left-over silence would mute the next probe and a left-over item
// would publish it. The alert engine's sweep would resolve the firing
// "probe:<id>" alert within one evaluation cycle; resolving it here closes the
// row at once, and the engine drops its state when a newer probe reuses the id.
func (s *Store) DeleteProbe(ctx context.Context, id int64) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		nowMS := s.nowMS()
		err := pruneStatusPageItems(ctx, tx, nowMS, func(it statusItemRef) bool {
			return it.Type == "probe" && it.ID == id
		})
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE alerts SET resolved_at = ? WHERE key = ? AND resolved_at IS NULL`,
			nowMS, "probe:"+strconv.FormatInt(id, 10)); err != nil {
			return err
		}
		for _, q := range []string{
			`DELETE FROM probe_results_raw WHERE probe_id = ?`,
			`DELETE FROM probe_results_1h WHERE probe_id = ?`,
			`DELETE FROM silences WHERE scope_type = 'probe' AND scope_value = CAST(? AS TEXT)`,
		} {
			if _, err := tx.ExecContext(ctx, q, id); err != nil {
				return err
			}
		}
		return affectedOrNotFound(tx.ExecContext(ctx, `DELETE FROM probes WHERE id = ?`, id))
	})
}

// ProbePoint is one point of a probe history. For raw results Total is 1 and
// OKCount is 0 or 1; for hourly aggregates Detail is empty.
type ProbePoint struct {
	TS        int64
	OKCount   int
	Total     int
	LatencyMS float64
	Detail    string
}

// ProbeHistoryRawMaxMS is the longest range answered from raw results.
const ProbeHistoryRawMaxMS = 6 * 3600 * 1000

// ProbeHistory returns results with fromMS <= ts <= toMS, oldest first; points
// is never nil. Ranges up to 6 hours read probe_results_raw (resolution
// "raw"), longer ranges read probe_results_1h (resolution "1h").
func (s *Store) ProbeHistory(ctx context.Context, probeID, fromMS, toMS int64) (points []ProbePoint, resolution string, err error) {
	query := `SELECT ts, ok, 1, latency_ms, detail FROM probe_results_raw WHERE probe_id = ? AND ts >= ? AND ts <= ? ORDER BY ts`
	resolution = "raw"
	if toMS-fromMS > ProbeHistoryRawMaxMS {
		query = `SELECT ts, ok_count, total, avg_latency_ms, '' FROM probe_results_1h WHERE probe_id = ? AND ts >= ? AND ts <= ? ORDER BY ts`
		resolution = "1h"
	}
	rows, err := s.Reader().QueryContext(ctx, query, probeID, fromMS, toMS)
	if err != nil {
		return nil, "", err
	}
	defer rows.Close()
	points = []ProbePoint{}
	for rows.Next() {
		var p ProbePoint
		if err := rows.Scan(&p.TS, &p.OKCount, &p.Total, &p.LatencyMS, &p.Detail); err != nil {
			return nil, "", err
		}
		points = append(points, p)
	}
	return points, resolution, rows.Err()
}
