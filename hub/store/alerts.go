package store

import (
	"context"
	"database/sql"
	"errors"
)

// Alert is one row of the alerts table plus the joined device name.
type Alert struct {
	ID             int64
	RuleID         *int64 // nil for probe alerts
	DeviceID       int64  // 0 for alerts of probes run by the hub (NULL in the table)
	DeviceName     string // read-only, joined from devices
	Key            string
	Kind           string
	Severity       string
	Title          string
	Detail         string
	Value          *float64
	FiredAt        int64
	ResolvedAt     *int64 // nil while firing
	LastNotifiedAt int64  // 0 = no notification was sent yet
	AckedBy        string
	AckedAt        *int64
	EscalatedAt    *int64 // nil until the alert is escalated
	// Facts is the JSON object the panel phrases the alert text from (D38);
	// '' for alerts fired before migration 4 added the column.
	Facts string
}

// AlertFilter selects alerts for ListAlerts.
type AlertFilter struct {
	State    string // "firing" | "resolved" | anything else = all
	DeviceID int64  // 0 = all devices
	Limit    int    // must be > 0
	BeforeID int64  // 0 = from the newest
}

// alertSelect is shared by every query that reads alerts. device_id is NULL
// for alerts of probes run by the hub (migration 3); they read as DeviceID 0
// (device IDs start at 1) with an empty DeviceName.
const alertSelect = `SELECT a.id,a.rule_id,COALESCE(a.device_id,0),COALESCE(d.name,''),a."key",a.kind,a.severity,a.title,a.detail,
	a.value,a.fired_at,a.resolved_at,a.last_notified_at,a.acked_by,a.acked_at,a.escalated_at,a.facts
	FROM alerts a LEFT JOIN devices d ON d.id = a.device_id`

func scanAlert(sc interface{ Scan(dest ...any) error }) (Alert, error) {
	var a Alert
	err := sc.Scan(&a.ID, &a.RuleID, &a.DeviceID, &a.DeviceName, &a.Key, &a.Kind, &a.Severity, &a.Title, &a.Detail,
		&a.Value, &a.FiredAt, &a.ResolvedAt, &a.LastNotifiedAt, &a.AckedBy, &a.AckedAt, &a.EscalatedAt, &a.Facts)
	return a, err
}

func (s *Store) queryAlerts(ctx context.Context, query string, args ...any) ([]Alert, error) {
	rows, err := s.Reader().QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Alert{}
	for rows.Next() {
		a, err := scanAlert(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// InsertAlert stores a new alert row. DeviceID 0 (an alert of a hub-run
// probe) is stored as NULL. It returns ErrConflict when a firing alert with
// the same key already exists (unique index alerts_firing).
func (s *Store) InsertAlert(ctx context.Context, a *Alert) (int64, error) {
	var device any
	if a.DeviceID != 0 {
		device = a.DeviceID
	}
	var id int64
	err := s.Write(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx,
			`INSERT INTO alerts(rule_id,device_id,"key",kind,severity,title,detail,value,fired_at,resolved_at,
				last_notified_at,acked_by,acked_at,facts) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			a.RuleID, device, a.Key, a.Kind, a.Severity, a.Title, a.Detail, a.Value, a.FiredAt, a.ResolvedAt,
			a.LastNotifiedAt, a.AckedBy, a.AckedAt, a.Facts)
		if err != nil {
			return conflictErr(err)
		}
		id, err = res.LastInsertId()
		return err
	})
	return id, err
}

// AlertRef names one alert row for the engine's writes. Deleting a device
// cascades its alert rows, and SQLite then hands the freed id to the next
// insert (alerts.id has no AUTOINCREMENT), so an id alone can name an
// unrelated, newer alert. Key and FiredAt never change while a row exists,
// and a reused id cannot bring back both, so a write through a stale
// reference finds no row and changes nothing.
type AlertRef struct {
	ID      int64
	Key     string
	FiredAt int64
}

// Ref returns the reference of the row a holds.
func (a *Alert) Ref() AlertRef { return AlertRef{ID: a.ID, Key: a.Key, FiredAt: a.FiredAt} }

// ErrAlertReplaced reports that the row an AlertRef named is gone and its id
// now belongs to another alert. Nothing was written. The caller must not
// publish anything under the id either: the panel matches events by id.
var ErrAlertReplaced = errors.New("store: alert id now names another alert")

// ResolveAlert marks a firing alert as resolved. It is a no-op when the row is
// already resolved or no longer exists (the device was deleted and the row
// cascaded). When the row is gone and its id was reused, it changes nothing
// and returns ErrAlertReplaced.
func (s *Store) ResolveAlert(ctx context.Context, ref AlertRef, resolvedAtMS int64) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `UPDATE alerts SET resolved_at=?
			WHERE id=? AND "key"=? AND fired_at=? AND resolved_at IS NULL`, resolvedAtMS, ref.ID, ref.Key, ref.FiredAt)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil || n > 0 {
			return err
		}
		var other int
		err = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM alerts WHERE id=? AND NOT ("key"=? AND fired_at=?)`,
			ref.ID, ref.Key, ref.FiredAt).Scan(&other)
		if err != nil {
			return err
		}
		if other > 0 {
			return ErrAlertReplaced
		}
		return nil
	})
}

// SetAlertNotified records when the user was last notified about an alert.
// Like ResolveAlert, it changes nothing when the row is gone or its id was
// reused.
func (s *Store) SetAlertNotified(ctx context.Context, ref AlertRef, atMS int64) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `UPDATE alerts SET last_notified_at=?
			WHERE id=? AND "key"=? AND fired_at=?`, atMS, ref.ID, ref.Key, ref.FiredAt)
		return err
	})
}

func (s *Store) AckAlert(ctx context.Context, id int64, by string, atMS int64) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `UPDATE alerts SET acked_by=?, acked_at=? WHERE id=?`, by, atMS, id)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotFound
		}
		return nil
	})
}

func (s *Store) GetAlert(ctx context.Context, id int64) (*Alert, error) {
	a, err := scanAlert(s.Reader().QueryRowContext(ctx, alertSelect+` WHERE a.id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &a, nil
}

func (s *Store) ListFiringAlerts(ctx context.Context) ([]Alert, error) {
	return s.queryAlerts(ctx, alertSelect+` WHERE a.resolved_at IS NULL ORDER BY a.id`)
}

// ListAlerts returns up to f.Limit alerts, newest first. nextBeforeID is the
// BeforeID to pass for the next page, or 0 when there is none. f.Limit must be
// positive (SQLite would treat a negative LIMIT as unbounded).
func (s *Store) ListAlerts(ctx context.Context, f AlertFilter) (items []Alert, nextBeforeID int64, err error) {
	if f.Limit <= 0 {
		return nil, 0, errors.New("store: alert filter limit must be > 0")
	}
	query := alertSelect + ` WHERE 1=1`
	var args []any
	switch f.State {
	case "firing":
		query += ` AND a.resolved_at IS NULL`
	case "resolved":
		query += ` AND a.resolved_at IS NOT NULL`
	}
	if f.DeviceID > 0 {
		query += ` AND a.device_id=?`
		args = append(args, f.DeviceID)
	}
	if f.BeforeID > 0 {
		query += ` AND a.id<?`
		args = append(args, f.BeforeID)
	}
	query += ` ORDER BY a.id DESC LIMIT ?`
	args = append(args, f.Limit+1)
	items, err = s.queryAlerts(ctx, query, args...)
	if err != nil {
		return nil, 0, err
	}
	if len(items) > f.Limit {
		items = items[:f.Limit]
		nextBeforeID = items[f.Limit-1].ID
	}
	return items, nextBeforeID, nil
}

// RecentProbeOK returns the ok flags of the latest n results of a probe, newest first.
func (s *Store) RecentProbeOK(ctx context.Context, probeID int64, n int) ([]bool, error) {
	rows, err := s.Reader().QueryContext(ctx, `SELECT ok FROM probe_results_raw WHERE probe_id=? ORDER BY ts DESC LIMIT ?`, probeID, n)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []bool{}
	for rows.Next() {
		var ok bool
		if err := rows.Scan(&ok); err != nil {
			return nil, err
		}
		out = append(out, ok)
	}
	return out, rows.Err()
}
