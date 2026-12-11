package store

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
)

// ExpiryProbe is an enabled tls/domain probe with a known days-left value.
type ExpiryProbe struct {
	ID       int64
	DeviceID int64 // 0 for hub-run probes
	Name     string
	Kind     string // "tls" | "domain"
	DaysLeft float64
}

// ListExpiryProbes returns the enabled tls and domain probes that have
// reported a days-left value, ordered by id.
func (s *Store) ListExpiryProbes(ctx context.Context) ([]ExpiryProbe, error) {
	rows, err := s.Reader().QueryContext(ctx,
		`SELECT id, COALESCE(device_id, 0), name, kind, last_value FROM probes
		 WHERE kind IN ('tls', 'domain') AND enabled = 1 AND last_value IS NOT NULL ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ExpiryProbe{}
	for rows.Next() {
		var p ExpiryProbe
		if err := rows.Scan(&p.ID, &p.DeviceID, &p.Name, &p.Kind, &p.DaysLeft); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// OpenAlert is a firing alert nobody has acknowledged.
type OpenAlert struct {
	ID       int64
	DeviceID int64 // 0 when the alert has no device
	Severity string
	Title    string
	Detail   string
	Value    *float64
	FiredAt  int64
}

// unackedFiringAlertsSQL reads the partial index alerts_open_fired, which
// holds only unresolved, unacknowledged alerts.
const unackedFiringAlertsSQL = `SELECT id, COALESCE(device_id, 0), severity, title, detail, value, fired_at FROM alerts
WHERE resolved_at IS NULL AND acked_at IS NULL ORDER BY fired_at DESC, id DESC LIMIT 200`

// ListUnackedFiringAlerts returns unresolved, unacknowledged alerts, newest
// first, at most 200.
func (s *Store) ListUnackedFiringAlerts(ctx context.Context) ([]OpenAlert, error) {
	rows, err := s.Reader().QueryContext(ctx, unackedFiringAlertsSQL)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []OpenAlert{}
	for rows.Next() {
		var a OpenAlert
		var value sql.NullFloat64
		if err := rows.Scan(&a.ID, &a.DeviceID, &a.Severity, &a.Title, &a.Detail, &value, &a.FiredAt); err != nil {
			return nil, err
		}
		if value.Valid {
			v := value.Float64
			a.Value = &v
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// DownInterval is one offline period. To == 0 means still offline.
type DownInterval struct{ From, To int64 }

// offlineIntervalsSQL reads the index alerts_key_fired (key, fired_at).
const offlineIntervalsSQL = `SELECT fired_at, COALESCE(resolved_at, 0) FROM alerts
WHERE key = ? AND fired_at < ? AND (resolved_at IS NULL OR resolved_at > ?) ORDER BY fired_at`

// OfflineIntervals returns the device's offline alert periods that
// overlap [fromMS, toMS), ordered by start. Periods are not clipped.
func (s *Store) OfflineIntervals(ctx context.Context, deviceID, fromMS, toMS int64) ([]DownInterval, error) {
	key := "offline:dev:" + strconv.FormatInt(deviceID, 10)
	rows, err := s.Reader().QueryContext(ctx, offlineIntervalsSQL, key, toMS, fromMS)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []DownInterval{}
	for rows.Next() {
		var d DownInterval
		if err := rows.Scan(&d.From, &d.To); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// ProbeHour is one hourly probe aggregate.
type ProbeHour struct{ TS, OK, Total int64 }

// ProbeHourly returns probe_results_1h rows with fromMS <= ts < toMS,
// ordered by ts.
func (s *Store) ProbeHourly(ctx context.Context, probeID, fromMS, toMS int64) ([]ProbeHour, error) {
	rows, err := s.Reader().QueryContext(ctx,
		`SELECT ts, ok_count, total FROM probe_results_1h WHERE probe_id = ? AND ts >= ? AND ts < ? ORDER BY ts`,
		probeID, fromMS, toMS)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ProbeHour{}
	for rows.Next() {
		var h ProbeHour
		if err := rows.Scan(&h.TS, &h.OK, &h.Total); err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

// StatusDeviceState is everything a public status page may learn about a
// device. It deliberately carries no hostname, address or metric value.
type StatusDeviceState struct {
	ID            int64
	LastSeen      int64
	CreatedAt     int64
	OfflineFiring bool // an unresolved offline alert exists
}

func (s *Store) StatusDeviceState(ctx context.Context, deviceID int64) (*StatusDeviceState, error) {
	var d StatusDeviceState
	var firing int
	err := s.Reader().QueryRowContext(ctx,
		`SELECT d.id, d.last_seen, d.created_at,
		        EXISTS(SELECT 1 FROM alerts a WHERE a.key = 'offline:dev:' || d.id AND a.resolved_at IS NULL)
		 FROM devices d WHERE d.id = ?`, deviceID).Scan(&d.ID, &d.LastSeen, &d.CreatedAt, &firing)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	d.OfflineFiring = firing != 0
	return &d, nil
}

// StatusProbeState is everything a public status page may learn about a
// probe. It deliberately carries no target or device reference.
type StatusProbeState struct {
	ID          int64
	CreatedAt   int64
	Enabled     bool
	LastOK      *bool // nil: never checked
	AlertFiring bool  // an unresolved probe alert exists
}

func (s *Store) StatusProbeState(ctx context.Context, probeID int64) (*StatusProbeState, error) {
	var p StatusProbeState
	var enabled, firing int
	var lastOK sql.NullInt64
	err := s.Reader().QueryRowContext(ctx,
		`SELECT p.id, p.created_at, p.enabled, p.last_ok,
		        EXISTS(SELECT 1 FROM alerts a WHERE a.key = 'probe:' || p.id AND a.resolved_at IS NULL)
		 FROM probes p WHERE p.id = ?`, probeID).Scan(&p.ID, &p.CreatedAt, &enabled, &lastOK, &firing)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	p.Enabled = enabled != 0
	p.AlertFiring = firing != 0
	if lastOK.Valid {
		ok := lastOK.Int64 != 0
		p.LastOK = &ok
	}
	return &p, nil
}
