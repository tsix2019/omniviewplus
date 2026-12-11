package store

import (
	"context"
	"database/sql"
)

// Silence is one row of the silences table. With Recur == "" it is a one-shot
// silence over [StartsAt, EndsAt). Otherwise it is a recurring maintenance
// window: every day ("daily") or on the days in Weekdays ("weekly"), from
// StartMinute for DurationMin minutes in time zone TZ; StartsAt/EndsAt then
// bound the period in which the rule applies (EndsAt 0 = no end).
type Silence struct {
	ID          int64
	ScopeType   string // global | group | device | probe
	ScopeValue  string
	StartsAt    int64
	EndsAt      int64
	Reason      string
	CreatedBy   string
	CreatedAt   int64
	Recur       string // "" | daily | weekly
	Weekdays    int    // bit mask, bit 0 = Monday
	StartMinute int    // minute of the day, 0-1439
	DurationMin int
	TZ          string // IANA name; "" is stored as UTC
}

func (s *Store) CreateSilence(ctx context.Context, sl *Silence) (int64, error) {
	tz := sl.TZ
	if tz == "" {
		tz = "UTC"
	}
	var id int64
	err := s.Write(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx,
			`INSERT INTO silences(scope_type,scope_value,starts_at,ends_at,reason,created_by,created_at,
				recur,weekdays,start_minute,duration_min,tz) VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`,
			sl.ScopeType, sl.ScopeValue, sl.StartsAt, sl.EndsAt, sl.Reason, sl.CreatedBy, sl.CreatedAt,
			sl.Recur, sl.Weekdays, sl.StartMinute, sl.DurationMin, tz)
		if err != nil {
			return err
		}
		id, err = res.LastInsertId()
		return err
	})
	return id, err
}

func (s *Store) DeleteSilence(ctx context.Context, id int64) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `DELETE FROM silences WHERE id=?`, id)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotFound
		}
		return nil
	})
}

// ListSilences returns every silence, newest first, including expired ones. The result is never nil.
func (s *Store) ListSilences(ctx context.Context) ([]Silence, error) {
	rows, err := s.Reader().QueryContext(ctx,
		`SELECT id,scope_type,scope_value,starts_at,ends_at,reason,created_by,created_at,
			recur,weekdays,start_minute,duration_min,tz FROM silences ORDER BY id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Silence{}
	for rows.Next() {
		var sl Silence
		if err := rows.Scan(&sl.ID, &sl.ScopeType, &sl.ScopeValue, &sl.StartsAt, &sl.EndsAt, &sl.Reason, &sl.CreatedBy, &sl.CreatedAt,
			&sl.Recur, &sl.Weekdays, &sl.StartMinute, &sl.DurationMin, &sl.TZ); err != nil {
			return nil, err
		}
		out = append(out, sl)
	}
	return out, rows.Err()
}
