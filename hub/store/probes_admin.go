package store

import (
	"context"
	"database/sql"
	"errors"
)

func (s *Store) GetProbe(ctx context.Context, id int64) (*Probe, error) {
	var p Probe
	var lastOK sql.NullBool
	err := s.Reader().QueryRowContext(ctx,
		`SELECT id, device_id, name, kind, target, interval_sec, timeout_sec, expect, expect_status,
		        severity, enabled, last_ok, last_checked_at FROM probes WHERE id = ?`, id).
		Scan(&p.ID, &p.DeviceID, &p.Name, &p.Kind, &p.Target, &p.IntervalSec, &p.TimeoutSec, &p.Expect,
			&p.ExpectStatus, &p.Severity, &p.Enabled, &lastOK, &p.LastCheckedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if lastOK.Valid {
		v := lastOK.Bool
		p.LastOK = &v
	}
	return &p, nil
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

// UpdateProbe overwrites the editable columns of probe p.ID. The last result
// is reset because it belonged to the previous definition.
func (s *Store) UpdateProbe(ctx context.Context, p Probe) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		return affectedOrNotFound(tx.ExecContext(ctx,
			`UPDATE probes SET name = ?, kind = ?, target = ?, interval_sec = ?, timeout_sec = ?, expect = ?,
			        expect_status = ?, severity = ?, enabled = ?, last_ok = NULL, last_checked_at = 0 WHERE id = ?`,
			p.Name, p.Kind, p.Target, p.IntervalSec, p.TimeoutSec, p.Expect, p.ExpectStatus, p.Severity, p.Enabled, p.ID))
	})
}

// DeleteProbe removes the probe and its stored results.
func (s *Store) DeleteProbe(ctx context.Context, id int64) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM probe_results_raw WHERE probe_id = ?`, id); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM probe_results_1h WHERE probe_id = ?`, id); err != nil {
			return err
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
