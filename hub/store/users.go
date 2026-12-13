package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
)

// ErrConflict is returned when a UNIQUE constraint rejects a write.
var ErrConflict = errors.New("store: conflict")

// ErrLastAdmin is returned when a change would leave no enabled administrator.
var ErrLastAdmin = errors.New("store: last enabled admin")

// User is one row of the users table.
type User struct {
	ID                 int64
	Username           string
	PasswordHash       string `json:"-"`
	Role               string // admin | operator | viewer
	TOTPSecretEnc      []byte `json:"-"` // nil when two-step verification is off
	MustChangePassword bool
	Disabled           bool
	Locale             string
	CreatedAt          int64 // Unix milliseconds
}

const userCols = `id, username, password_hash, role, totp_secret_enc, must_change_password, disabled, locale, created_at`

type anyRow interface{ Scan(dest ...any) error }

func scanUser(row anyRow) (*User, error) {
	var u User
	err := row.Scan(&u.ID, &u.Username, &u.PasswordHash, &u.Role, &u.TOTPSecretEnc,
		&u.MustChangePassword, &u.Disabled, &u.Locale, &u.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &u, nil
}

// conflictErr turns SQLite UNIQUE violations into ErrConflict.
func conflictErr(err error) error {
	if err != nil && strings.Contains(err.Error(), "UNIQUE constraint failed") {
		return ErrConflict
	}
	return err
}

// affectedOrNotFound returns ErrNotFound when an UPDATE/DELETE touched no row.
func affectedOrNotFound(res sql.Result, err error) error {
	if err != nil {
		return conflictErr(err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) CountUsers(ctx context.Context) (int, error) {
	var n int
	err := s.Reader().QueryRowContext(ctx, `SELECT COUNT(*) FROM users`).Scan(&n)
	return n, err
}

// CountActiveAdmins counts admins that are not disabled (read-only display;
// last-admin enforcement happens inside UpdateUserAdmin and DeleteUser).
func (s *Store) CountActiveAdmins(ctx context.Context) (int, error) {
	var n int
	err := s.Reader().QueryRowContext(ctx,
		`SELECT COUNT(*) FROM users WHERE role = 'admin' AND disabled = 0`).Scan(&n)
	return n, err
}

func (s *Store) CreateUser(ctx context.Context, username, passwordHash, role string, mustChange bool, nowMS int64) (int64, error) {
	var id int64
	err := s.Write(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx,
			`INSERT INTO users (username, password_hash, role, must_change_password, created_at) VALUES (?, ?, ?, ?, ?)`,
			username, passwordHash, role, mustChange, nowMS)
		if err != nil {
			return conflictErr(err)
		}
		id, err = res.LastInsertId()
		return err
	})
	return id, err
}

// CreateFirstAdmin inserts the initial administrator only while the users
// table is empty; otherwise it returns ErrConflict. The check and the insert
// share one write transaction, so two concurrent setup requests cannot both win.
func (s *Store) CreateFirstAdmin(ctx context.Context, username, passwordHash, locale string, nowMS int64) (int64, error) {
	var id int64
	err := s.Write(ctx, func(tx *sql.Tx) error {
		var n int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM users`).Scan(&n); err != nil {
			return err
		}
		if n > 0 {
			return ErrConflict
		}
		res, err := tx.ExecContext(ctx,
			`INSERT INTO users (username, password_hash, role, locale, created_at) VALUES (?, ?, 'admin', ?, ?)`,
			username, passwordHash, locale, nowMS)
		if err != nil {
			return conflictErr(err)
		}
		id, err = res.LastInsertId()
		return err
	})
	return id, err
}

// FirstAdminLocale returns the panel language of the administrator with the
// lowest id: the one the setup wizard created on a fresh install. ok is false
// while no administrator exists.
func (s *Store) FirstAdminLocale(ctx context.Context) (locale string, ok bool, err error) {
	err = s.Reader().QueryRowContext(ctx, `SELECT locale FROM users WHERE role = 'admin' ORDER BY id LIMIT 1`).Scan(&locale)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return locale, true, nil
}

func (s *Store) UserByID(ctx context.Context, id int64) (*User, error) {
	return scanUser(s.Reader().QueryRowContext(ctx, `SELECT `+userCols+` FROM users WHERE id = ?`, id))
}

func (s *Store) UserByName(ctx context.Context, username string) (*User, error) {
	return scanUser(s.Reader().QueryRowContext(ctx, `SELECT `+userCols+` FROM users WHERE username = ?`, username))
}

func (s *Store) ListUsers(ctx context.Context) ([]User, error) {
	rows, err := s.Reader().QueryContext(ctx, `SELECT `+userCols+` FROM users ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []User
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *u)
	}
	return out, rows.Err()
}

func (s *Store) SetUserPassword(ctx context.Context, id int64, passwordHash string, mustChange bool) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		return affectedOrNotFound(tx.ExecContext(ctx,
			`UPDATE users SET password_hash = ?, must_change_password = ? WHERE id = ?`, passwordHash, mustChange, id))
	})
}

// SetUserTOTP stores the sealed TOTP secret; nil turns two-step verification off.
func (s *Store) SetUserTOTP(ctx context.Context, id int64, secretEnc []byte) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		var v any
		if secretEnc != nil {
			v = secretEnc
		}
		return affectedOrNotFound(tx.ExecContext(ctx, `UPDATE users SET totp_secret_enc = ? WHERE id = ?`, v, id))
	})
}

func (s *Store) SetUserLocale(ctx context.Context, id int64, locale string) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		return affectedOrNotFound(tx.ExecContext(ctx, `UPDATE users SET locale = ? WHERE id = ?`, locale, id))
	})
}

// guardLastAdmin returns ErrLastAdmin when id is the only enabled admin. It
// must run inside the same write transaction as the change it protects.
func guardLastAdmin(ctx context.Context, tx *sql.Tx, id int64, role string, disabled bool) error {
	if role != "admin" || disabled {
		return nil
	}
	var others int
	if err := tx.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM users WHERE role = 'admin' AND disabled = 0 AND id <> ?`, id).Scan(&others); err != nil {
		return err
	}
	if others == 0 {
		return ErrLastAdmin
	}
	return nil
}

// UpdateUserAdmin changes role and/or disabled; nil leaves a field untouched.
// Demoting or disabling the only enabled admin returns ErrLastAdmin.
func (s *Store) UpdateUserAdmin(ctx context.Context, id int64, role *string, disabled *bool) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		var curRole string
		var curDisabled bool
		err := tx.QueryRowContext(ctx, `SELECT role, disabled FROM users WHERE id = ?`, id).Scan(&curRole, &curDisabled)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		newRole, newDisabled := curRole, curDisabled
		if role != nil {
			newRole = *role
		}
		if disabled != nil {
			newDisabled = *disabled
		}
		if newRole != "admin" || newDisabled {
			if err := guardLastAdmin(ctx, tx, id, curRole, curDisabled); err != nil {
				return err
			}
		}
		return affectedOrNotFound(tx.ExecContext(ctx,
			`UPDATE users SET role = ?, disabled = ? WHERE id = ?`, newRole, newDisabled, id))
	})
}

// DeleteUser removes the user; sessions and API tokens go with it (ON DELETE
// CASCADE). Deleting the only enabled admin returns ErrLastAdmin.
func (s *Store) DeleteUser(ctx context.Context, id int64) error {
	_, _, err := s.DeleteUserEditingChannels(ctx, id, "", nil)
	return err
}

// ChannelEdit is a change DeleteUserEditingChannels makes to one channel.
type ChannelEdit struct {
	ConfigEnc []byte // the new sealed config
	Disable   bool   // also turn the channel off
}

// DeleteUserEditingChannels is DeleteUser plus, in the same transaction,
// edit on every channel of type typ, in id order. A channel config can name
// users (the app channel's user_ids), and SQLite gives a deleted user's id
// to the next new user, who would inherit what the config grants. edit
// returns nil to leave a channel alone; an error rolls everything back. It
// returns the ids of the channels edited and of those it disabled.
func (s *Store) DeleteUserEditingChannels(ctx context.Context, id int64, typ string, edit func(Channel) (*ChannelEdit, error)) (edited, disabled []int64, err error) {
	err = s.Write(ctx, func(tx *sql.Tx) error {
		edited, disabled = nil, nil
		var role string
		var isDisabled bool
		err := tx.QueryRowContext(ctx, `SELECT role, disabled FROM users WHERE id = ?`, id).Scan(&role, &isDisabled)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if err := guardLastAdmin(ctx, tx, id, role, isDisabled); err != nil {
			return err
		}
		if err := affectedOrNotFound(tx.ExecContext(ctx, `DELETE FROM users WHERE id = ?`, id)); err != nil {
			return err
		}
		if edit == nil {
			return nil
		}
		rows, err := tx.QueryContext(ctx, `SELECT `+channelCols+` FROM channels WHERE type = ? ORDER BY id`, typ)
		if err != nil {
			return err
		}
		var channels []Channel
		for rows.Next() {
			c, err := scanChannel(rows)
			if err != nil {
				rows.Close()
				return err
			}
			channels = append(channels, c)
		}
		if err := errors.Join(rows.Err(), rows.Close()); err != nil {
			return err
		}
		for _, c := range channels {
			e, err := edit(c)
			if err != nil {
				return err
			}
			if e == nil {
				continue
			}
			enabled := c.Enabled && !e.Disable
			if _, err := tx.ExecContext(ctx, `UPDATE channels SET config_enc = ?, enabled = ? WHERE id = ?`, e.ConfigEnc, enabled, c.ID); err != nil {
				return err
			}
			edited = append(edited, c.ID)
			if e.Disable && c.Enabled {
				disabled = append(disabled, c.ID)
			}
		}
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	return edited, disabled, nil
}

// DeleteSetting removes a settings key; a missing key is not an error.
func (s *Store) DeleteSetting(ctx context.Context, key string) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `DELETE FROM settings WHERE key = ?`, key)
		return err
	})
}
