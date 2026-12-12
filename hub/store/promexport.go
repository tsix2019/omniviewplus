package store

import (
	"context"
	"database/sql"
)

// LatestRow is the newest value of one series together with its device name.
type LatestRow struct {
	DeviceID int64
	Device   string // devices.name
	Metric   string
	Label    string
	TS       int64 // Unix milliseconds
	Value    float64
}

// LatestAll returns the newest value of every series updated at or after sinceMS.
func (s *Store) LatestAll(ctx context.Context, sinceMS int64) ([]LatestRow, error) {
	rows, err := s.Reader().QueryContext(ctx, `
		SELECT s.device_id, d.name, s.metric, s.label, s.last_ts, s.last_value
		FROM series s JOIN devices d ON d.id = s.device_id
		WHERE s.last_ts > 0 AND s.last_ts >= ?`, sinceMS)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []LatestRow
	for rows.Next() {
		var r LatestRow
		if err := rows.Scan(&r.DeviceID, &r.Device, &r.Metric, &r.Label, &r.TS, &r.Value); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// LatestProbeLatencies maps the id of every probe that has a raw result to
// the latency of its newest one. Probes without results are left out. Each
// probe costs one seek on the (probe_id, ts) primary key instead of a scan
// of the whole raw table.
func (s *Store) LatestProbeLatencies(ctx context.Context) (map[int64]int64, error) {
	// The subquery is selected once and NULL (no results) is skipped here:
	// filtering on it in SQL would evaluate it a second time per probe.
	rows, err := s.Reader().QueryContext(ctx, `
		SELECT p.id, (SELECT r.latency_ms FROM probe_results_raw r
		               WHERE r.probe_id = p.id ORDER BY r.ts DESC LIMIT 1)
		FROM probes p`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]int64{}
	for rows.Next() {
		var id int64
		var ms sql.NullInt64
		if err := rows.Scan(&id, &ms); err != nil {
			return nil, err
		}
		if ms.Valid {
			out[id] = ms.Int64
		}
	}
	return out, rows.Err()
}

// FiringAlertCountsBySeverity counts unresolved alerts per severity, alerts
// of hub-run probes (no device) included. FiringAlertCounts is the per-device
// count.
func (s *Store) FiringAlertCountsBySeverity(ctx context.Context) (map[string]int, error) {
	rows, err := s.Reader().QueryContext(ctx,
		`SELECT severity, COUNT(*) FROM alerts WHERE resolved_at IS NULL GROUP BY severity`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var sev string
		var n int
		if err := rows.Scan(&sev, &n); err != nil {
			return nil, err
		}
		out[sev] = n
	}
	return out, rows.Err()
}
