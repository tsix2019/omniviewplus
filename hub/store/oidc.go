package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// OIDCUser is the subset of a users row the OIDC sign-in flow needs.
type OIDCUser struct {
	ID          int64
	Username    string
	Role        string // "admin" | "operator" | "viewer"
	Disabled    bool
	Subject     string // users.oidc_subject; "" when not linked
	HasPassword bool   // false when password_hash is "!" (user created by OIDC, no usable password)
}

// ErrSubjectInUse is returned when an OIDC subject is already linked to another user.
var ErrSubjectInUse = errors.New("store: oidc subject already linked")

// errEmptySubject refuses to store "", which means "not linked".
var errEmptySubject = errors.New("store: empty oidc subject")

// checkUserRole refuses anything but the three user roles before the
// users.role CHECK constraint would, with an error that names the value.
func checkUserRole(role string) error {
	switch role {
	case "admin", "operator", "viewer":
		return nil
	}
	return fmt.Errorf("store: invalid role %q (want admin, operator or viewer)", role)
}

// The subject is an opaque key to the store. The sso package composes it as
// "<issuer> <sub>" (decision D21), because a sub is unique only per issuer.
const oidcUserCols = `id, username, role, disabled, oidc_subject, password_hash <> '!'`

func scanOIDCUser(row *sql.Row) (*OIDCUser, error) {
	var u OIDCUser
	err := row.Scan(&u.ID, &u.Username, &u.Role, &u.Disabled, &u.Subject, &u.HasPassword)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &u, nil
}

// subjectConflict maps a UNIQUE violation (users_oidc) to ErrSubjectInUse.
func subjectConflict(err error) error {
	if errors.Is(err, ErrConflict) {
		return ErrSubjectInUse
	}
	return err
}

// UserByOIDCSubject finds the user linked to an OIDC subject.
func (s *Store) UserByOIDCSubject(ctx context.Context, subject string) (*OIDCUser, error) {
	if subject == "" {
		return nil, ErrNotFound
	}
	return scanOIDCUser(s.Reader().QueryRowContext(ctx,
		`SELECT `+oidcUserCols+` FROM users WHERE oidc_subject = ?`, subject))
}

// OIDCUserByID loads a user by id.
func (s *Store) OIDCUserByID(ctx context.Context, id int64) (*OIDCUser, error) {
	return scanOIDCUser(s.Reader().QueryRowContext(ctx,
		`SELECT `+oidcUserCols+` FROM users WHERE id = ?`, id))
}

// CreateOIDCUser inserts a user that can only sign in through OIDC: password_hash is "!",
// which no password matches. When username is taken it tries username-2, username-3, ...
// The final name is in the result.
func (s *Store) CreateOIDCUser(ctx context.Context, username, role, subject string, nowMS int64) (*OIDCUser, error) {
	if subject == "" {
		return nil, errEmptySubject
	}
	if err := checkUserRole(role); err != nil {
		return nil, err
	}
	u := &OIDCUser{Role: role, Subject: subject}
	err := s.Write(ctx, func(tx *sql.Tx) error {
		var other int64
		err := tx.QueryRowContext(ctx, `SELECT id FROM users WHERE oidc_subject = ?`, subject).Scan(&other)
		if err == nil {
			return ErrSubjectInUse
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		name := username
		for i := 2; ; i++ {
			var one int
			err := tx.QueryRowContext(ctx, `SELECT 1 FROM users WHERE username = ?`, name).Scan(&one)
			if errors.Is(err, sql.ErrNoRows) {
				break
			}
			if err != nil {
				return err
			}
			if i > 100 {
				return fmt.Errorf("store: no free username for %q", username)
			}
			name = fmt.Sprintf("%s-%d", username, i)
		}
		res, err := tx.ExecContext(ctx,
			`INSERT INTO users(username, password_hash, role, oidc_subject, created_at) VALUES(?, '!', ?, ?, ?)`,
			name, role, subject, nowMS)
		if err != nil {
			return subjectConflict(conflictErr(err))
		}
		id, err := res.LastInsertId()
		if err != nil {
			return err
		}
		u.ID, u.Username = id, name
		return nil
	})
	if err != nil {
		return nil, err
	}
	return u, nil
}

// LinkOIDCSubject attaches an OIDC subject to an existing user. Linking the
// subject the user already has is a no-op.
func (s *Store) LinkOIDCSubject(ctx context.Context, userID int64, subject string) error {
	if subject == "" {
		return errEmptySubject
	}
	return s.Write(ctx, func(tx *sql.Tx) error {
		var other int64
		err := tx.QueryRowContext(ctx, `SELECT id FROM users WHERE oidc_subject = ?`, subject).Scan(&other)
		switch {
		case err == nil && other != userID:
			return ErrSubjectInUse
		case err != nil && !errors.Is(err, sql.ErrNoRows):
			return err
		}
		return subjectConflict(affectedOrNotFound(tx.ExecContext(ctx,
			`UPDATE users SET oidc_subject = ? WHERE id = ?`, subject, userID)))
	})
}

// UnlinkOIDCSubject clears the OIDC subject of a user.
func (s *Store) UnlinkOIDCSubject(ctx context.Context, userID int64) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		return affectedOrNotFound(tx.ExecContext(ctx,
			`UPDATE users SET oidc_subject = '' WHERE id = ?`, userID))
	})
}

// SyncOIDCRole sets the user's role. It refuses to demote the last enabled admin
// (changed=false, err=nil), so a wrong role mapping at the identity provider
// cannot lock everyone out. An unknown user returns ErrNotFound.
func (s *Store) SyncOIDCRole(ctx context.Context, userID int64, role string) (changed bool, err error) {
	if err := checkUserRole(role); err != nil {
		return false, err
	}
	err = s.Write(ctx, func(tx *sql.Tx) error {
		var curRole string
		var curDisabled bool
		err := tx.QueryRowContext(ctx, `SELECT role, disabled FROM users WHERE id = ?`, userID).Scan(&curRole, &curDisabled)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if curRole == role {
			return nil
		}
		if role != "admin" {
			if err := guardLastAdmin(ctx, tx, userID, curRole, curDisabled); errors.Is(err, ErrLastAdmin) {
				return nil
			} else if err != nil {
				return err
			}
		}
		if err := affectedOrNotFound(tx.ExecContext(ctx,
			`UPDATE users SET role = ? WHERE id = ?`, role, userID)); err != nil {
			return err
		}
		changed = true
		return nil
	})
	if err != nil {
		return false, err
	}
	return changed, nil
}

// SettingsByPrefix returns every settings row whose key starts with prefix.
func (s *Store) SettingsByPrefix(ctx context.Context, prefix string) (map[string]string, error) {
	return settingsByPrefix(ctx, s.Reader(), prefix)
}

// settingsByPrefix is SettingsByPrefix on a reader or inside a write transaction.
func settingsByPrefix(ctx context.Context, q querier, prefix string) (map[string]string, error) {
	rows, err := q.QueryContext(ctx,
		`SELECT key, value FROM settings WHERE substr(key, 1, length(?)) = ?`, prefix, prefix)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return nil, err
		}
		out[k] = v
	}
	return out, rows.Err()
}

// SetSettings upserts all pairs in one transaction.
func (s *Store) SetSettings(ctx context.Context, kv map[string]string) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		for k, v := range kv {
			if _, err := tx.ExecContext(ctx,
				`INSERT INTO settings(key, value) VALUES(?, ?)
				 ON CONFLICT(key) DO UPDATE SET value = excluded.value`, k, v); err != nil {
				return err
			}
		}
		return nil
	})
}

// PasswordLoginRestricted reports whether password login is limited to admins
// (oidc.enabled and oidc.disable_password_login are both "true"). The flag
// only takes effect while OIDC itself is enabled.
func (s *Store) PasswordLoginRestricted(ctx context.Context) (bool, error) {
	kv, err := s.SettingsByPrefix(ctx, "oidc.")
	if err != nil {
		return false, err
	}
	return kv["oidc.enabled"] == "true" && kv["oidc.disable_password_login"] == "true", nil
}
