package store

import (
	"context"
	"database/sql"
	"fmt"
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

// PromData is everything one Prometheus scrape reads, taken from a single
// read transaction so that the parts agree with each other.
type PromData struct {
	Series    []LatestRow     // LatestAll(sinceMS)
	Devices   []Device        // ListDevices
	Probes    []Probe         // ListProbes(0): hub probes have DeviceID 0
	Latencies map[int64]int64 // LatestProbeLatencies
	Firing    map[string]int  // FiringAlertCountsBySeverity
}

// querier is satisfied by *sql.DB and *sql.Tx.
type querier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

// PromSnapshot runs the reads of one scrape in one read transaction (WAL
// gives it a consistent snapshot) and returns them together.
func (s *Store) PromSnapshot(ctx context.Context, sinceMS int64) (*PromData, error) {
	tx, err := s.r.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("store: begin read: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	var d PromData
	if d.Series, err = latestAll(ctx, tx, sinceMS); err != nil {
		return nil, err
	}
	if d.Devices, err = listDevicesQ(ctx, tx); err != nil {
		return nil, err
	}
	if d.Probes, err = listAllProbesQ(ctx, tx); err != nil {
		return nil, err
	}
	if d.Latencies, err = latestProbeLatencies(ctx, tx); err != nil {
		return nil, err
	}
	if d.Firing, err = firingBySeverity(ctx, tx); err != nil {
		return nil, err
	}
	return &d, nil
}

// LatestAll returns the newest value of every series updated at or after
// sinceMS, except per-client series.
func (s *Store) LatestAll(ctx context.Context, sinceMS int64) ([]LatestRow, error) {
	return latestAll(ctx, s.r, sinceMS)
}

// latestAll serves both LatestAll and PromSnapshot (the hub's Prometheus
// export); per-client series are left out of both.
func latestAll(ctx context.Context, q querier, sinceMS int64) ([]LatestRow, error) {
	rows, err := q.QueryContext(ctx, `
		SELECT s.device_id, d.name, s.metric, s.label, s.last_ts, s.last_value
		FROM series s JOIN devices d ON d.id = s.device_id
		WHERE s.last_ts > 0 AND s.last_ts >= ? AND substr(s.metric, 1, 7) <> 'client.'`, sinceMS)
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

// listDevicesQ is ListDevices on q.
func listDevicesQ(ctx context.Context, q querier) ([]Device, error) {
	rows, err := q.QueryContext(ctx, `SELECT `+deviceCols+` FROM devices ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Device
	for rows.Next() {
		d, err := scanDevice(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *d)
	}
	return out, rows.Err()
}

// listAllProbesQ is ListProbes(ctx, 0) on q.
func listAllProbesQ(ctx context.Context, q querier) ([]Probe, error) {
	rows, err := q.QueryContext(ctx, probeSelect+` ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Probe
	for rows.Next() {
		p, err := scanProbe(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// LatestProbeLatencies maps the id of every probe that has a raw result to
// the latency of its newest one. Probes without results are left out. Each
// probe costs one seek on the (probe_id, ts) primary key instead of a scan
// of the whole raw table.
func (s *Store) LatestProbeLatencies(ctx context.Context) (map[int64]int64, error) {
	return latestProbeLatencies(ctx, s.r)
}

func latestProbeLatencies(ctx context.Context, q querier) (map[int64]int64, error) {
	// The subquery is selected once and NULL (no results) is skipped here:
	// filtering on it in SQL would evaluate it a second time per probe.
	rows, err := q.QueryContext(ctx, `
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
	return firingBySeverity(ctx, s.r)
}

func firingBySeverity(ctx context.Context, q querier) (map[string]int, error) {
	rows, err := q.QueryContext(ctx,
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
