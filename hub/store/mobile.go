package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"strings"
)

// MaxMobileDevicesPerUser bounds how many phones one user can have paired.
const MaxMobileDevicesPerUser = 20

// ErrMobileDeviceLimit is returned by CreateMobileDevice when the user
// already has MaxMobileDevicesPerUser phones.
var ErrMobileDeviceLimit = errors.New("store: too many mobile devices")

const settingHubInstanceID = "hub.instance_id"

// MobileDevice is one row of mobile_devices. The token hashes are write-only
// and never read back.
type MobileDevice struct {
	ID              int64
	UserID          int64
	Name            string
	Platform        string // ios | android
	AppVersion      string
	PushProvider    string // "" | apns | fcm
	PushToken       string
	PushEnv         string // apns: production | sandbox; "" otherwise
	PushMinSeverity string // info | warning | critical
	PushPrivacy     string // full | generic
	LastSeen        int64
	CreatedAt       int64
}

// MobilePush is the push registration of a phone. An empty Token unregisters.
type MobilePush struct{ Provider, Token, Env, MinSeverity, Privacy string }

// PushTarget is a phone that can receive pushes, with what the app channel
// needs to know about its owner.
type PushTarget struct {
	DeviceID, UserID                           int64
	UserRole, UserLocale                       string
	Provider, Token, Env, MinSeverity, Privacy string
}

// SummaryAlert is the firing alert shown on the phone's widget.
type SummaryAlert struct {
	ID       int64
	Severity string
	Title    string
	FiredAt  int64
}

const mobileCols = `id, user_id, name, platform, app_version, push_provider, push_token, push_env,
	push_min_severity, push_privacy, last_seen, created_at`

func scanMobileDevice(row interface{ Scan(dest ...any) error }) (*MobileDevice, error) {
	var d MobileDevice
	err := row.Scan(&d.ID, &d.UserID, &d.Name, &d.Platform, &d.AppVersion, &d.PushProvider, &d.PushToken, &d.PushEnv,
		&d.PushMinSeverity, &d.PushPrivacy, &d.LastSeen, &d.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &d, nil
}

// CreateMobileDevice inserts a phone for the user. Only the hashes of its two
// tokens are stored. It returns ErrMobileDeviceLimit when the user already has
// MaxMobileDevicesPerUser phones and ErrConflict on a duplicate hash.
func (s *Store) CreateMobileDevice(ctx context.Context, userID int64, name, platform, appVersion, tokenHash, widgetTokenHash string, nowMS int64) (int64, error) {
	var id int64
	err := s.Write(ctx, func(tx *sql.Tx) error {
		var n int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM mobile_devices WHERE user_id = ?`, userID).Scan(&n); err != nil {
			return err
		}
		if n >= MaxMobileDevicesPerUser {
			return ErrMobileDeviceLimit
		}
		res, err := tx.ExecContext(ctx, `INSERT INTO mobile_devices
			(user_id, name, platform, app_version, token_hash, widget_token_hash, last_seen, created_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			userID, name, platform, appVersion, tokenHash, widgetTokenHash, nowMS, nowMS)
		if err != nil {
			return conflictErr(err)
		}
		id, err = res.LastInsertId()
		return err
	})
	return id, err
}

// MobileDeviceByTokenHash finds a phone by the hash of its ovp_mob_ token.
func (s *Store) MobileDeviceByTokenHash(ctx context.Context, tokenHash string) (*MobileDevice, error) {
	return scanMobileDevice(s.Reader().QueryRowContext(ctx,
		`SELECT `+mobileCols+` FROM mobile_devices WHERE token_hash = ?`, tokenHash))
}

// MobileDeviceByWidgetTokenHash finds a phone by the hash of its ovp_wgt_ token.
func (s *Store) MobileDeviceByWidgetTokenHash(ctx context.Context, widgetTokenHash string) (*MobileDevice, error) {
	return scanMobileDevice(s.Reader().QueryRowContext(ctx,
		`SELECT `+mobileCols+` FROM mobile_devices WHERE widget_token_hash = ?`, widgetTokenHash))
}

// ListMobileDevices returns the user's phones, oldest first.
func (s *Store) ListMobileDevices(ctx context.Context, userID int64) ([]MobileDevice, error) {
	rows, err := s.Reader().QueryContext(ctx,
		`SELECT `+mobileCols+` FROM mobile_devices WHERE user_id = ? ORDER BY id`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []MobileDevice
	for rows.Next() {
		d, err := scanMobileDevice(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *d)
	}
	return out, rows.Err()
}

// DeleteMobileDevice removes one of the user's phones, which revokes both of
// its tokens. A phone of another user is reported as ErrNotFound.
func (s *Store) DeleteMobileDevice(ctx context.Context, userID, id int64) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		return affectedOrNotFound(tx.ExecContext(ctx,
			`DELETE FROM mobile_devices WHERE id = ? AND user_id = ?`, id, userID))
	})
}

// TouchMobileDevice records that the phone was just seen.
func (s *Store) TouchMobileDevice(ctx context.Context, id, nowMS int64) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `UPDATE mobile_devices SET last_seen = ? WHERE id = ?`, nowMS, id)
		return err
	})
}

// SetMobilePush stores the push registration of a phone. A non-empty token is
// first taken away from every other row, so one physical phone is never
// pushed to twice. An empty token unregisters but keeps the preferences.
func (s *Store) SetMobilePush(ctx context.Context, id int64, p MobilePush) error {
	if p.Token == "" {
		p.Provider, p.Env = "", ""
	}
	return s.Write(ctx, func(tx *sql.Tx) error {
		if p.Token != "" {
			if _, err := tx.ExecContext(ctx, `UPDATE mobile_devices
				SET push_provider = '', push_token = '', push_env = ''
				WHERE push_token = ? AND id <> ?`, p.Token, id); err != nil {
				return err
			}
		}
		return affectedOrNotFound(tx.ExecContext(ctx, `UPDATE mobile_devices
			SET push_provider = ?, push_token = ?, push_env = ?, push_min_severity = ?, push_privacy = ?
			WHERE id = ?`, p.Provider, p.Token, p.Env, p.MinSeverity, p.Privacy, id))
	})
}

// ClearMobilePush drops a push token the relay reported as invalid.
func (s *Store) ClearMobilePush(ctx context.Context, provider, token string) error {
	if token == "" {
		return nil
	}
	return s.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `UPDATE mobile_devices
			SET push_provider = '', push_token = '', push_env = ''
			WHERE push_provider = ? AND push_token = ?`, provider, token)
		return err
	})
}

// ListPushTargets returns the phones with a push registration whose owner is
// not disabled. An empty userIDs means every user.
func (s *Store) ListPushTargets(ctx context.Context, userIDs []int64) ([]PushTarget, error) {
	query := `SELECT m.id, m.user_id, u.role, u.locale, m.push_provider, m.push_token, m.push_env,
			m.push_min_severity, m.push_privacy
		FROM mobile_devices m JOIN users u ON u.id = m.user_id
		WHERE m.push_token <> '' AND m.push_provider <> '' AND u.disabled = 0`
	var args []any
	if len(userIDs) > 0 {
		query += ` AND m.user_id IN (?` + strings.Repeat(`,?`, len(userIDs)-1) + `)`
		for _, id := range userIDs {
			args = append(args, id)
		}
	}
	rows, err := s.Reader().QueryContext(ctx, query+` ORDER BY m.id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []PushTarget
	for rows.Next() {
		var t PushTarget
		if err := rows.Scan(&t.DeviceID, &t.UserID, &t.UserRole, &t.UserLocale, &t.Provider, &t.Token, &t.Env,
			&t.MinSeverity, &t.Privacy); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// MobileAlertSummary returns the number of firing alerts and the one a widget
// should show: the highest severity, then the most recently fired.
func (s *Store) MobileAlertSummary(ctx context.Context) (firing int, top *SummaryAlert, err error) {
	if err := s.Reader().QueryRowContext(ctx,
		`SELECT COUNT(*) FROM alerts WHERE resolved_at IS NULL`).Scan(&firing); err != nil {
		return 0, nil, err
	}
	if firing == 0 {
		return 0, nil, nil
	}
	var a SummaryAlert
	err = s.Reader().QueryRowContext(ctx, `SELECT id, severity, title, fired_at FROM alerts
		WHERE resolved_at IS NULL
		ORDER BY CASE severity WHEN 'critical' THEN 3 WHEN 'warning' THEN 2 ELSE 1 END DESC, fired_at DESC, id DESC
		LIMIT 1`).Scan(&a.ID, &a.Severity, &a.Title, &a.FiredAt)
	if errors.Is(err, sql.ErrNoRows) { // resolved between the two queries
		return 0, nil, nil
	}
	if err != nil {
		return 0, nil, err
	}
	return firing, &a, nil
}

// CountFailingProbes returns how many enabled probes failed their last check.
func (s *Store) CountFailingProbes(ctx context.Context) (int, error) {
	var n int
	err := s.Reader().QueryRowContext(ctx,
		`SELECT COUNT(*) FROM probes WHERE enabled = 1 AND last_ok = 0`).Scan(&n)
	return n, err
}

// HasEnabledChannelType reports whether an enabled channel of the type exists.
func (s *Store) HasEnabledChannelType(ctx context.Context, typ string) (bool, error) {
	var n int
	err := s.Reader().QueryRowContext(ctx,
		`SELECT COUNT(*) FROM channels WHERE type = ? AND enabled = 1`, typ).Scan(&n)
	return n > 0, err
}

// HubInstanceID returns the random identifier of this hub installation,
// creating it on first use. Pushes carry it so the app can tell which of its
// hubs an alert came from; it says nothing about the hub itself.
func (s *Store) HubInstanceID(ctx context.Context) (string, error) {
	if v, ok, err := s.GetSetting(ctx, settingHubInstanceID); err != nil || ok {
		return v, err
	}
	raw := make([]byte, 16)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	candidate := hex.EncodeToString(raw)
	var id string
	err := s.Write(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx,
			`INSERT OR IGNORE INTO settings(key, value) VALUES (?, ?)`, settingHubInstanceID, candidate); err != nil {
			return err
		}
		return tx.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = ?`, settingHubInstanceID).Scan(&id)
	})
	return id, err
}
