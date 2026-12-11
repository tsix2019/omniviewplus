package store

import (
	"context"
	"database/sql"
	"errors"
)

// TrafficPlan is one row of traffic_plans: the billing cycle and quota of a device.
type TrafficPlan struct {
	DeviceID   int64
	Iface      string // "" = total of all non-excluded interfaces
	CycleKind  string // monthly | days | manual
	CycleDay   int    // monthly: 1-31, clamped to the last day of short months
	CycleDays  int    // days: cycle length
	AnchorAt   int64  // Unix ms; start reference for days / manual
	TZ         string // IANA zone name
	QuotaBytes int64  // 0 = no quota
	Direction  string // both | rx | tx | max
	ExpiresAt  *int64 // Unix ms; nil = no expiry
	Price      string
	UpdatedAt  int64
}

// TrafficUsage is one row of traffic_usage: the bytes counted in one cycle.
type TrafficUsage struct {
	DeviceID                 int64
	CycleStart               int64
	RX, TX                   int64
	AdjRX, AdjTX             int64
	LastRXTotal, LastTXTotal *float64
}

const (
	trafficPlanCols  = `device_id, iface, cycle_kind, cycle_day, cycle_days, anchor_at, tz, quota_bytes, direction, expires_at, price, updated_at`
	trafficUsageCols = `device_id, cycle_start, rx, tx, adj_rx, adj_tx, last_rx_total, last_tx_total`
)

type trafficRow interface{ Scan(dest ...any) error }

// trafficQuerier is satisfied by both *sql.DB and *sql.Tx.
type trafficQuerier interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func scanTrafficPlan(r trafficRow) (*TrafficPlan, error) {
	var p TrafficPlan
	var expires sql.NullInt64
	if err := r.Scan(&p.DeviceID, &p.Iface, &p.CycleKind, &p.CycleDay, &p.CycleDays, &p.AnchorAt,
		&p.TZ, &p.QuotaBytes, &p.Direction, &expires, &p.Price, &p.UpdatedAt); err != nil {
		return nil, err
	}
	if expires.Valid {
		v := expires.Int64
		p.ExpiresAt = &v
	}
	return &p, nil
}

func scanTrafficUsage(r trafficRow) (*TrafficUsage, error) {
	var u TrafficUsage
	var lastRX, lastTX sql.NullFloat64
	if err := r.Scan(&u.DeviceID, &u.CycleStart, &u.RX, &u.TX, &u.AdjRX, &u.AdjTX, &lastRX, &lastTX); err != nil {
		return nil, err
	}
	if lastRX.Valid {
		v := lastRX.Float64
		u.LastRXTotal = &v
	}
	if lastTX.Valid {
		v := lastTX.Float64
		u.LastTXTotal = &v
	}
	return &u, nil
}

func getTrafficPlan(ctx context.Context, q trafficQuerier, deviceID int64) (*TrafficPlan, error) {
	p, err := scanTrafficPlan(q.QueryRowContext(ctx,
		`SELECT `+trafficPlanCols+` FROM traffic_plans WHERE device_id = ?`, deviceID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return p, err
}

func latestTrafficUsage(ctx context.Context, q trafficQuerier, deviceID int64) (*TrafficUsage, error) {
	u, err := scanTrafficUsage(q.QueryRowContext(ctx,
		`SELECT `+trafficUsageCols+` FROM traffic_usage WHERE device_id = ? ORDER BY cycle_start DESC LIMIT 1`, deviceID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return u, err
}

// GetTrafficPlan returns the plan of a device, or ErrNotFound.
func (s *Store) GetTrafficPlan(ctx context.Context, deviceID int64) (*TrafficPlan, error) {
	p, err := getTrafficPlan(ctx, s.Reader(), deviceID)
	if err != nil {
		return nil, err
	}
	if p == nil {
		return nil, ErrNotFound
	}
	return p, nil
}

// GetTrafficPlanTx returns (nil, nil) when the device has no plan.
func GetTrafficPlanTx(ctx context.Context, tx *sql.Tx, deviceID int64) (*TrafficPlan, error) {
	return getTrafficPlan(ctx, tx, deviceID)
}

// ListTrafficPlans returns every plan ordered by device id.
func (s *Store) ListTrafficPlans(ctx context.Context) ([]TrafficPlan, error) {
	rows, err := s.Reader().QueryContext(ctx, `SELECT `+trafficPlanCols+` FROM traffic_plans ORDER BY device_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []TrafficPlan
	for rows.Next() {
		p, err := scanTrafficPlan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *p)
	}
	return out, rows.Err()
}

// UpsertTrafficPlanTx inserts the plan or overwrites every column of the existing one.
func UpsertTrafficPlanTx(ctx context.Context, tx *sql.Tx, p *TrafficPlan) error {
	var expires any
	if p.ExpiresAt != nil {
		expires = *p.ExpiresAt
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO traffic_plans (`+trafficPlanCols+`)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(device_id) DO UPDATE SET
		  iface = excluded.iface, cycle_kind = excluded.cycle_kind, cycle_day = excluded.cycle_day,
		  cycle_days = excluded.cycle_days, anchor_at = excluded.anchor_at, tz = excluded.tz,
		  quota_bytes = excluded.quota_bytes, direction = excluded.direction,
		  expires_at = excluded.expires_at, price = excluded.price, updated_at = excluded.updated_at`,
		p.DeviceID, p.Iface, p.CycleKind, p.CycleDay, p.CycleDays, p.AnchorAt, p.TZ,
		p.QuotaBytes, p.Direction, expires, p.Price, p.UpdatedAt)
	return err
}

// DeleteTrafficPlanTx removes the plan and all usage history of a device.
// It reports whether a plan existed.
func DeleteTrafficPlanTx(ctx context.Context, tx *sql.Tx, deviceID int64) (bool, error) {
	if _, err := tx.ExecContext(ctx, `DELETE FROM traffic_usage WHERE device_id = ?`, deviceID); err != nil {
		return false, err
	}
	res, err := tx.ExecContext(ctx, `DELETE FROM traffic_plans WHERE device_id = ?`, deviceID)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// LatestTrafficUsage returns the newest cycle row, or (nil, nil) when there is none.
func (s *Store) LatestTrafficUsage(ctx context.Context, deviceID int64) (*TrafficUsage, error) {
	return latestTrafficUsage(ctx, s.Reader(), deviceID)
}

// LatestTrafficUsageTx is LatestTrafficUsage inside a write transaction.
func LatestTrafficUsageTx(ctx context.Context, tx *sql.Tx, deviceID int64) (*TrafficUsage, error) {
	return latestTrafficUsage(ctx, tx, deviceID)
}

// SaveTrafficUsageTx inserts the row or replaces the one with the same (device_id, cycle_start).
func SaveTrafficUsageTx(ctx context.Context, tx *sql.Tx, u *TrafficUsage) error {
	var lastRX, lastTX any
	if u.LastRXTotal != nil {
		lastRX = *u.LastRXTotal
	}
	if u.LastTXTotal != nil {
		lastTX = *u.LastTXTotal
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO traffic_usage (`+trafficUsageCols+`)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(device_id, cycle_start) DO UPDATE SET
		  rx = excluded.rx, tx = excluded.tx, adj_rx = excluded.adj_rx, adj_tx = excluded.adj_tx,
		  last_rx_total = excluded.last_rx_total, last_tx_total = excluded.last_tx_total`,
		u.DeviceID, u.CycleStart, u.RX, u.TX, u.AdjRX, u.AdjTX, lastRX, lastTX)
	return err
}

// ClearTrafficBaselineTx forgets the last seen counters, so the next report only sets a new baseline.
func ClearTrafficBaselineTx(ctx context.Context, tx *sql.Tx, deviceID int64) error {
	_, err := tx.ExecContext(ctx,
		`UPDATE traffic_usage SET last_rx_total = NULL, last_tx_total = NULL WHERE device_id = ?`, deviceID)
	return err
}

// ListTrafficUsage returns cycles newest first. before <= 0 means no upper bound.
func (s *Store) ListTrafficUsage(ctx context.Context, deviceID, before int64, limit int) ([]TrafficUsage, error) {
	q := `SELECT ` + trafficUsageCols + ` FROM traffic_usage WHERE device_id = ?`
	args := []any{deviceID}
	if before > 0 {
		q += ` AND cycle_start < ?`
		args = append(args, before)
	}
	q += ` ORDER BY cycle_start DESC LIMIT ?`
	args = append(args, limit)
	rows, err := s.Reader().QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []TrafficUsage
	for rows.Next() {
		u, err := scanTrafficUsage(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *u)
	}
	return out, rows.Err()
}
