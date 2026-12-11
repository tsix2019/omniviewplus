package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strconv"
	"strings"

	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
)

type Device struct {
	ID                                   int64
	Name, Group, Note                    string
	Fingerprint                          string
	Hostname, OS, Arch, Platform, Kernel string
	AgentVersion, InstallType            string
	Unsupported                          []string
	LastSeen                             int64 // Unix milliseconds
	LastIP                               string
	CreatedAt                            int64
}

const deviceCols = `id, name, grp, note, fingerprint, hostname, os, arch, platform, kernel,
	agent_version, install_type, unsupported, last_seen, last_ip, created_at`

type rowScanner interface{ Scan(dest ...any) error }

func scanDevice(rs rowScanner) (*Device, error) {
	var d Device
	var unsupported string
	err := rs.Scan(&d.ID, &d.Name, &d.Group, &d.Note, &d.Fingerprint, &d.Hostname, &d.OS, &d.Arch,
		&d.Platform, &d.Kernel, &d.AgentVersion, &d.InstallType, &unsupported, &d.LastSeen, &d.LastIP, &d.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if json.Unmarshal([]byte(unsupported), &d.Unsupported) != nil || d.Unsupported == nil {
		d.Unsupported = []string{}
	}
	return &d, nil
}

func (s *Store) CreateDevice(ctx context.Context, name, group, tokenHash, fingerprint string) (int64, error) {
	var id int64
	err := s.Write(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx,
			`INSERT INTO devices(name, grp, token_hash, fingerprint, created_at) VALUES(?, ?, ?, ?, ?)`,
			name, group, tokenHash, fingerprint, s.nowMS())
		if err != nil {
			return err
		}
		id, err = res.LastInsertId()
		return err
	})
	return id, err
}

func (s *Store) DeviceByTokenHash(ctx context.Context, tokenHash string) (*Device, error) {
	return scanDevice(s.r.QueryRowContext(ctx, `SELECT `+deviceCols+` FROM devices WHERE token_hash = ?`, tokenHash))
}

func (s *Store) DeviceByFingerprint(ctx context.Context, fp string) (*Device, error) {
	if fp == "" {
		return nil, ErrNotFound
	}
	return scanDevice(s.r.QueryRowContext(ctx,
		`SELECT `+deviceCols+` FROM devices WHERE fingerprint = ? AND fingerprint <> '' ORDER BY id LIMIT 1`, fp))
}

func (s *Store) GetDevice(ctx context.Context, id int64) (*Device, error) {
	return scanDevice(s.r.QueryRowContext(ctx, `SELECT `+deviceCols+` FROM devices WHERE id = ?`, id))
}

func (s *Store) ListDevices(ctx context.Context) ([]Device, error) {
	rows, err := s.r.QueryContext(ctx, `SELECT `+deviceCols+` FROM devices ORDER BY id`)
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

// UpdateDeviceHello records what the agent reported in its Hello frame,
// including its capability list (callers pass a validated Hello), and marks
// the device as seen now.
func (s *Store) UpdateDeviceHello(ctx context.Context, id int64, h *ovpv1.Hello, ip string) error {
	unsupported := h.GetUnsupportedMetrics()
	if unsupported == nil {
		unsupported = []string{}
	}
	uj, err := json.Marshal(unsupported)
	if err != nil {
		return err
	}
	// The capability list is written in the same statement, so a handshake
	// that is refused afterwards leaves no trace of it either.
	caps := h.GetCapabilities()
	if caps == nil {
		caps = []string{}
	}
	cj, err := json.Marshal(caps)
	if err != nil {
		return err
	}
	return s.Write(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `UPDATE devices SET hostname = ?, os = ?, arch = ?, platform = ?, kernel = ?,
			agent_version = ?, install_type = ?, unsupported = ?, capabilities = ?, last_seen = MAX(last_seen, ?), last_ip = ?
			WHERE id = ?`,
			h.GetHostname(), h.GetOs(), h.GetArch(), h.GetPlatform(), h.GetKernel(),
			h.GetAgentVersion(), h.GetInstallType(), string(uj), string(cj), s.nowMS(), ip, id)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil {
			return err
		} else if n == 0 {
			return ErrNotFound
		}
		return nil
	})
}

var (
	ErrEnrollExpired   = errors.New("store: enroll token expired")
	ErrEnrollExhausted = errors.New("store: enroll token exhausted")
	// ErrEnrollWrongGroup refuses re-binding a known machine with an enroll
	// token of another group than its device's.
	ErrEnrollWrongGroup = errors.New("store: enroll token is for another group")
)

type EnrollParams struct {
	EnrollHash   string // SHA-256 hex of the enroll token
	Fingerprint  string
	Name         string // display name for a newly created device
	NewTokenHash string // hash of the device token that will be issued
	IP           string // agent address, recorded in the audit entry
}

type EnrollResult struct {
	DeviceID int64
	Created  bool
}

// EnrollTokenUsable is the cheap pre-check done during the HTTP handshake:
// ErrNotFound, ErrEnrollExpired or ErrEnrollExhausted unless the token can
// still enroll or re-bind a machine. EnrollDevice checks again.
func (s *Store) EnrollTokenUsable(ctx context.Context, enrollHash string) error {
	var expires sql.NullInt64
	var maxUses, uses int64
	err := s.r.QueryRowContext(ctx, `SELECT expires_at, max_uses, uses FROM enroll_tokens WHERE token_hash = ?`, enrollHash).
		Scan(&expires, &maxUses, &uses)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if expires.Valid && expires.Int64 <= s.nowMS() {
		return ErrEnrollExpired
	}
	if maxUses > 0 && uses >= maxUses {
		return ErrEnrollExhausted
	}
	return nil
}

// EnrollDevice binds a machine fingerprint to a device using an enroll
// token, which must exist (ErrNotFound), not be expired (ErrEnrollExpired)
// and have a use left (ErrEnrollExhausted). An unknown fingerprint creates a
// device in the token's group. A known one keeps its device and only gets a
// new device token ("re-bind"), and only with a token of the device's
// current group (ErrEnrollWrongGroup). Both consume one use of the enroll
// token: a re-bind hands out a working device token just like an enrolment,
// so max_uses bounds how many device tokens one enroll token can ever issue.
// Both write an audit entry in the same transaction ("device.enroll" or
// "device.rebind", target "device:<id>", the agent address p.IP and the
// enroll token's id and name; never the fingerprint or a token). A refusal
// changes nothing and writes nothing.
func (s *Store) EnrollDevice(ctx context.Context, p EnrollParams) (EnrollResult, error) {
	if strings.TrimSpace(p.Fingerprint) == "" {
		return EnrollResult{}, errors.New("store: empty fingerprint")
	}
	var out EnrollResult
	err := s.Write(ctx, func(tx *sql.Tx) error {
		out = EnrollResult{}
		now := s.nowMS()
		var tokenID, maxUses, uses int64
		var tokenName, grp string
		var expires sql.NullInt64
		err := tx.QueryRowContext(ctx,
			`SELECT id, name, grp, expires_at, max_uses, uses FROM enroll_tokens WHERE token_hash = ?`, p.EnrollHash).
			Scan(&tokenID, &tokenName, &grp, &expires, &maxUses, &uses)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if expires.Valid && expires.Int64 <= now {
			return ErrEnrollExpired
		}
		if maxUses > 0 && uses >= maxUses {
			return ErrEnrollExhausted
		}

		var devID int64
		var devGroup string
		err = tx.QueryRowContext(ctx,
			`SELECT id, grp FROM devices WHERE fingerprint = ? AND fingerprint <> '' ORDER BY id LIMIT 1`, p.Fingerprint).Scan(&devID, &devGroup)
		switch {
		case err == nil:
			if devGroup != grp {
				return ErrEnrollWrongGroup
			}
			if _, err := tx.ExecContext(ctx, `UPDATE devices SET token_hash = ? WHERE id = ?`, p.NewTokenHash, devID); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, `UPDATE enroll_tokens SET uses = uses + 1 WHERE id = ?`, tokenID); err != nil {
				return err
			}
			if err := enrollAudit(ctx, tx, now, p.IP, "device.rebind", devID, enrollAuditDetail{TokenID: tokenID, TokenName: tokenName}); err != nil {
				return err
			}
			out = EnrollResult{DeviceID: devID}
			return nil
		case !errors.Is(err, sql.ErrNoRows):
			return err
		}

		res, err := tx.ExecContext(ctx,
			`INSERT INTO devices(name, grp, token_hash, fingerprint, created_at) VALUES(?, ?, ?, ?, ?)`,
			p.Name, grp, p.NewTokenHash, p.Fingerprint, now)
		if err != nil {
			return err
		}
		id, err := res.LastInsertId()
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE enroll_tokens SET uses = uses + 1 WHERE id = ?`, tokenID); err != nil {
			return err
		}
		name, group := p.Name, grp
		if err := enrollAudit(ctx, tx, now, p.IP, "device.enroll", id, enrollAuditDetail{TokenID: tokenID, TokenName: tokenName, Name: &name, Group: &group}); err != nil {
			return err
		}
		out = EnrollResult{DeviceID: id, Created: true}
		return nil
	})
	if err != nil {
		return EnrollResult{}, err
	}
	return out, nil
}

// enrollAuditDetail is the detail of the enrolment audit entries. It must
// never carry the fingerprint or a token.
type enrollAuditDetail struct {
	TokenID   int64   `json:"enroll_token_id"`
	TokenName string  `json:"enroll_token"`
	Name      *string `json:"name,omitempty"`
	Group     *string `json:"group,omitempty"`
}

// enrollAudit writes an enrolment audit entry inside the enrolment's
// transaction. The actor is the agent, not a user: user_id is NULL and the
// username is "agent".
func enrollAudit(ctx context.Context, tx *sql.Tx, atMS int64, ip, action string, deviceID int64, d enrollAuditDetail) error {
	b, err := json.Marshal(d)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx,
		`INSERT INTO audit_log(at,user_id,username,ip,action,target,detail) VALUES(?,NULL,'agent',?,?,?,?)`,
		atMS, ip, action, "device:"+strconv.FormatInt(deviceID, 10), string(b))
	return err
}
