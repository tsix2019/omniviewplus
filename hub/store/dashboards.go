package store

import (
	"context"
	"database/sql"
	"errors"
)

// Dashboard is one row of the dashboards table. Layout is opaque JSON
// text here; hub/dashboard validates it before it is stored.
//
// Widgets refer to devices by id, and DeleteDevice does not edit layouts:
// dashboards are internal only, so a widget of a deleted device is kept and
// may later show a new device that reuses the id (decision D19).
type Dashboard struct {
	ID        int64
	Name      string
	OwnerID   int64
	OwnerName string // users.username; filled on reads, ignored on writes
	Shared    bool
	Layout    string
	CreatedAt int64
	UpdatedAt int64
}

// displayRow is satisfied by *sql.Row and *sql.Rows.
type displayRow interface{ Scan(dest ...any) error }

func flag01(b bool) int {
	if b {
		return 1
	}
	return 0
}

const dashboardSelect = `SELECT d.id, d.name, d.owner_id, u.username, d.shared, d.layout, d.created_at, d.updated_at
FROM dashboards d JOIN users u ON u.id = d.owner_id`

func scanDashboard(r displayRow) (Dashboard, error) {
	var d Dashboard
	var shared int
	err := r.Scan(&d.ID, &d.Name, &d.OwnerID, &d.OwnerName, &shared, &d.Layout, &d.CreatedAt, &d.UpdatedAt)
	d.Shared = shared != 0
	return d, err
}

// ErrDashboardLimit is returned by CreateDashboardWithin when the owner
// already has the maximum number of dashboards.
var ErrDashboardLimit = errors.New("store: dashboard limit reached")

// CreateDashboard inserts d without a per-owner limit.
func (s *Store) CreateDashboard(ctx context.Context, d *Dashboard, nowMS int64) (int64, error) {
	return s.CreateDashboardWithin(ctx, d, 0, nowMS)
}

// CreateDashboardWithin inserts d unless its owner already has maxPerOwner
// dashboards (ErrDashboardLimit); maxPerOwner <= 0 means no limit. The
// count and the insert run in one write transaction, so concurrent creates
// cannot overshoot the limit.
func (s *Store) CreateDashboardWithin(ctx context.Context, d *Dashboard, maxPerOwner int, nowMS int64) (int64, error) {
	var id int64
	err := s.Write(ctx, func(tx *sql.Tx) error {
		if maxPerOwner > 0 {
			var n int
			if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM dashboards WHERE owner_id = ?`, d.OwnerID).Scan(&n); err != nil {
				return err
			}
			if n >= maxPerOwner {
				return ErrDashboardLimit
			}
		}
		res, err := tx.ExecContext(ctx,
			`INSERT INTO dashboards(name, owner_id, shared, layout, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)`,
			d.Name, d.OwnerID, flag01(d.Shared), d.Layout, nowMS, nowMS)
		if err != nil {
			return err
		}
		id, err = res.LastInsertId()
		return err
	})
	return id, err
}

func (s *Store) GetDashboard(ctx context.Context, id int64) (*Dashboard, error) {
	d, err := scanDashboard(s.Reader().QueryRowContext(ctx, dashboardSelect+` WHERE d.id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &d, nil
}

// ListDashboards returns the dashboards userID owns plus every shared
// one, ordered by name. With all=true it returns every dashboard.
func (s *Store) ListDashboards(ctx context.Context, userID int64, all bool) ([]Dashboard, error) {
	rows, err := s.Reader().QueryContext(ctx,
		dashboardSelect+` WHERE (? = 1 OR d.owner_id = ? OR d.shared = 1) ORDER BY d.name COLLATE NOCASE, d.id`,
		flag01(all), userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Dashboard{}
	for rows.Next() {
		d, err := scanDashboard(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

func (s *Store) UpdateDashboard(ctx context.Context, id int64, name string, shared bool, layout string, nowMS int64) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		return affectedOrNotFound(tx.ExecContext(ctx,
			`UPDATE dashboards SET name = ?, shared = ?, layout = ?, updated_at = ? WHERE id = ?`,
			name, flag01(shared), layout, nowMS, id))
	})
}

func (s *Store) DeleteDashboard(ctx context.Context, id int64) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		return affectedOrNotFound(tx.ExecContext(ctx, `DELETE FROM dashboards WHERE id = ?`, id))
	})
}

func (s *Store) CountDashboardsByOwner(ctx context.Context, ownerID int64) (int, error) {
	var n int
	err := s.Reader().QueryRowContext(ctx, `SELECT COUNT(*) FROM dashboards WHERE owner_id = ?`, ownerID).Scan(&n)
	return n, err
}
