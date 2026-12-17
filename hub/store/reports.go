package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// Report is a scheduled weekly or monthly report.
type Report struct {
	ID          int64
	Name        string
	Period      string // "weekly" | "monthly"
	SendWeekday int    // weekly: 1-7, Monday is 1
	SendDay     int    // monthly: 1-28
	SendMinute  int    // minute of the day, 0-1439
	TZ          string // IANA zone name
	ScopeType   string // "global" | "group" | "device"
	ScopeValue  string
	ChannelIDs  []int64 // empty: every enabled channel; nil when read back empty
	Locale      string  // "en" | "zh-CN"
	Enabled     bool
	LastSentAt  *int64 // Unix ms of the last scheduled send; nil if never
	// LastPeriodStart and LastPeriodEnd bound (Unix ms) the period the last
	// scheduled send reported; nil if never. The scheduler judges a slot by
	// its period against this one: a late send may fall into the next period
	// (decision P5-s).
	LastPeriodStart *int64
	LastPeriodEnd   *int64
	// PrevPeriodStart and PrevPeriodEnd bound the period the scheduled send
	// before the last one reported; nil until a second scheduled send. The
	// scheduler judges a slot against both remembered periods (phase 6 item
	// 13): a switch weekly -> monthly -> weekly must not resend a period.
	PrevPeriodStart *int64
	PrevPeriodEnd   *int64
	CreatedAt       int64
}

// ReportHistoryKeep is how many generated reports are kept per report.
const ReportHistoryKeep = 12

const reportCols = `id, name, period, send_weekday, send_day, send_minute, tz, scope_type, scope_value,
	channel_ids, locale, enabled, last_sent_at, last_period_start, last_period_end, prev_period_start, prev_period_end, created_at`

func reportFlag(b bool) int {
	if b {
		return 1
	}
	return 0
}

// scanReport reads one row of reportCols. A malformed channel list is an
// error, never read as "every enabled channel".
func scanReport(row interface{ Scan(dest ...any) error }) (Report, error) {
	var (
		r        Report
		channels string
		enabled  int
		lastSent sql.NullInt64
		lastPer  sql.NullInt64
		lastEnd  sql.NullInt64
		prevPer  sql.NullInt64
		prevEnd  sql.NullInt64
	)
	if err := row.Scan(&r.ID, &r.Name, &r.Period, &r.SendWeekday, &r.SendDay, &r.SendMinute, &r.TZ, &r.ScopeType,
		&r.ScopeValue, &channels, &r.Locale, &enabled, &lastSent, &lastPer, &lastEnd, &prevPer, &prevEnd, &r.CreatedAt); err != nil {
		return r, err
	}
	if err := json.Unmarshal([]byte(channels), &r.ChannelIDs); err != nil {
		return r, fmt.Errorf("report %d: channel_ids: %w", r.ID, err)
	}
	if len(r.ChannelIDs) == 0 {
		r.ChannelIDs = nil
	}
	r.Enabled = enabled != 0
	if lastSent.Valid {
		v := lastSent.Int64
		r.LastSentAt = &v
	}
	if lastPer.Valid {
		v := lastPer.Int64
		r.LastPeriodStart = &v
	}
	if lastEnd.Valid {
		v := lastEnd.Int64
		r.LastPeriodEnd = &v
	}
	if prevPer.Valid {
		v := prevPer.Int64
		r.PrevPeriodStart = &v
	}
	if prevEnd.Valid {
		v := prevEnd.Int64
		r.PrevPeriodEnd = &v
	}
	return r, nil
}

// CreateReport inserts a report and returns its id. LastSentAt and the last
// and previous reported periods are ignored (stored as NULL).
func (s *Store) CreateReport(ctx context.Context, r *Report) (int64, error) {
	var id int64
	err := s.Write(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `INSERT INTO reports (name, period, send_weekday, send_day, send_minute, tz,
			scope_type, scope_value, channel_ids, locale, enabled, created_at) VALUES (?,?,?,?,?,?,?,?,?,?,?,?)`,
			r.Name, r.Period, r.SendWeekday, r.SendDay, r.SendMinute, r.TZ, r.ScopeType, r.ScopeValue,
			channelIDsJSON(r.ChannelIDs), r.Locale, reportFlag(r.Enabled), r.CreatedAt)
		if err != nil {
			return err
		}
		id, err = res.LastInsertId()
		return err
	})
	return id, err
}

// UpdateReport replaces the editable fields of a report; last_sent_at, the
// last two reported periods and created_at are kept. ErrNotFound if there is
// no such report.
func (s *Store) UpdateReport(ctx context.Context, r *Report) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		return affectedOrNotFound(tx.ExecContext(ctx, `UPDATE reports SET name=?, period=?, send_weekday=?, send_day=?,
			send_minute=?, tz=?, scope_type=?, scope_value=?, channel_ids=?, locale=?, enabled=? WHERE id=?`,
			r.Name, r.Period, r.SendWeekday, r.SendDay, r.SendMinute, r.TZ, r.ScopeType, r.ScopeValue,
			channelIDsJSON(r.ChannelIDs), r.Locale, reportFlag(r.Enabled), r.ID))
	})
}

// DeleteReport deletes a report together with its stored history, so a
// report that later takes the freed id starts without one. ErrNotFound if
// there is no such report.
func (s *Store) DeleteReport(ctx context.Context, id int64) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		if err := affectedOrNotFound(tx.ExecContext(ctx, `DELETE FROM reports WHERE id=?`, id)); err != nil {
			return err
		}
		return deleteReportDocs(ctx, tx, id)
	})
}

// GetReport returns one report; ErrNotFound if there is no such report.
func (s *Store) GetReport(ctx context.Context, id int64) (*Report, error) {
	r, err := scanReport(s.Reader().QueryRowContext(ctx, `SELECT `+reportCols+` FROM reports WHERE id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &r, nil
}

// ListReports returns every report ordered by id.
func (s *Store) ListReports(ctx context.Context) ([]Report, error) {
	rows, err := s.Reader().QueryContext(ctx, `SELECT `+reportCols+` FROM reports ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Report
	for rows.Next() {
		r, err := scanReport(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// SetReportSent records a scheduled send: its time and the period [start,
// end) it reported. The period recorded before moves to prev_period_* (SQLite
// evaluates every SET expression against the row as it was). ErrNotFound if
// there is no such report.
func (s *Store) SetReportSent(ctx context.Context, id, atMS, periodStartMS, periodEndMS int64) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		return affectedOrNotFound(tx.ExecContext(ctx,
			`UPDATE reports SET prev_period_start=last_period_start, prev_period_end=last_period_end,
				last_sent_at=?, last_period_start=?, last_period_end=? WHERE id=?`,
			atMS, periodStartMS, periodEndMS, id))
	})
}

// deleteDeviceReports deletes the reports scoped to a device, with their
// stored history. DeleteDevice calls it: SQLite reuses the id of the newest
// deleted device, and the report must not move over to the next device.
func deleteDeviceReports(ctx context.Context, tx *sql.Tx, deviceID int64) error {
	rows, err := tx.QueryContext(ctx,
		`SELECT id FROM reports WHERE scope_type = 'device' AND scope_value = CAST(? AS TEXT)`, deviceID)
	if err != nil {
		return err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	for _, id := range ids {
		if _, err := tx.ExecContext(ctx, `DELETE FROM reports WHERE id = ?`, id); err != nil {
			return err
		}
		if err := deleteReportDocs(ctx, tx, id); err != nil {
			return err
		}
	}
	return nil
}

// ReportDoc is one generated report as stored in the settings table.
type ReportDoc struct {
	PeriodStart int64  // Unix ms, the start of the period the report covers
	JSON        string // the document exactly as it was saved
}

// reportDocPrefix is the settings key prefix of the documents of one report:
// "report:<id>:". The trailing colon keeps report 5 from matching report 50.
func reportDocPrefix(id int64) string {
	return "report:" + strconv.FormatInt(id, 10) + ":"
}

func deleteReportDocs(ctx context.Context, tx *sql.Tx, id int64) error {
	p := reportDocPrefix(id)
	_, err := tx.ExecContext(ctx, `DELETE FROM settings WHERE substr(key, 1, length(?)) = ?`, p, p)
	return err
}

// storedReportDoc is a ReportDoc with the settings key it was read from.
type storedReportDoc struct {
	key string
	ReportDoc
}

// parseReportDocs turns the settings rows of one report (as returned by
// settingsByPrefix) into documents, newest period first. The order is numeric:
// the key suffix is parsed, not compared as text. Keys whose suffix is not an
// integer were not written by SaveReportDoc and are skipped.
func parseReportDocs(prefix string, kv map[string]string) []storedReportDoc {
	out := make([]storedReportDoc, 0, len(kv))
	for key, value := range kv {
		ps, err := strconv.ParseInt(strings.TrimPrefix(key, prefix), 10, 64)
		if err != nil {
			continue
		}
		out = append(out, storedReportDoc{key: key, ReportDoc: ReportDoc{PeriodStart: ps, JSON: value}})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].PeriodStart > out[j].PeriodStart })
	return out
}

// SaveReportDoc stores (or replaces) the document of one period under the
// settings key "report:<id>:<period_start>" and deletes all but the
// ReportHistoryKeep documents with the largest period_start. ErrNotFound if
// the report no longer exists: a document generated while the report was
// being deleted must not be inherited by the next report that reuses the id.
func (s *Store) SaveReportDoc(ctx context.Context, reportID, periodStart int64, doc string) error {
	prefix := reportDocPrefix(reportID)
	return s.Write(ctx, func(tx *sql.Tx) error {
		var one int
		err := tx.QueryRowContext(ctx, `SELECT 1 FROM reports WHERE id = ?`, reportID).Scan(&one)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO settings (key, value) VALUES (?, ?)
			ON CONFLICT(key) DO UPDATE SET value = excluded.value`, prefix+strconv.FormatInt(periodStart, 10), doc); err != nil {
			return err
		}
		kv, err := settingsByPrefix(ctx, tx, prefix)
		if err != nil {
			return err
		}
		docs := parseReportDocs(prefix, kv)
		for _, d := range docs[min(ReportHistoryKeep, len(docs)):] {
			if _, err := tx.ExecContext(ctx, `DELETE FROM settings WHERE key = ?`, d.key); err != nil {
				return err
			}
		}
		return nil
	})
}

// ListReportDocs returns the stored documents of a report, newest period
// first; empty (not an error) for a report without history.
func (s *Store) ListReportDocs(ctx context.Context, reportID int64) ([]ReportDoc, error) {
	prefix := reportDocPrefix(reportID)
	kv, err := s.SettingsByPrefix(ctx, prefix)
	if err != nil {
		return nil, err
	}
	stored := parseReportDocs(prefix, kv)
	out := make([]ReportDoc, len(stored))
	for i, d := range stored {
		out[i] = d.ReportDoc
	}
	return out, nil
}

// AlertCount is the number of alerts of one severity fired on one device.
type AlertCount struct {
	DeviceID int64 // 0: alerts without a device (hub-run probes)
	Severity string
	N        int
}

// AlertCountsFired counts the alerts with fromMS <= fired_at < toMS, grouped
// by COALESCE(device_id, 0) and severity, ordered by device id and severity.
func (s *Store) AlertCountsFired(ctx context.Context, fromMS, toMS int64) ([]AlertCount, error) {
	rows, err := s.Reader().QueryContext(ctx, `SELECT COALESCE(device_id, 0) AS dev, severity, COUNT(*) FROM alerts
		WHERE fired_at >= ? AND fired_at < ? GROUP BY dev, severity ORDER BY dev, severity`, fromMS, toMS)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AlertCount
	for rows.Next() {
		var c AlertCount
		if err := rows.Scan(&c.DeviceID, &c.Severity, &c.N); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}
