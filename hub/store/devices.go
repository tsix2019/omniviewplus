package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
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

// UpdateDeviceHello records what the agent reported in its Hello frame and
// marks the device as seen now.
func (s *Store) UpdateDeviceHello(ctx context.Context, id int64, h *ovpv1.Hello, ip string) error {
	unsupported := h.GetUnsupportedMetrics()
	if unsupported == nil {
		unsupported = []string{}
	}
	uj, err := json.Marshal(unsupported)
	if err != nil {
		return err
	}
	return s.Write(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `UPDATE devices SET hostname = ?, os = ?, arch = ?, platform = ?, kernel = ?,
			agent_version = ?, install_type = ?, unsupported = ?, last_seen = MAX(last_seen, ?), last_ip = ?
			WHERE id = ?`,
			h.GetHostname(), h.GetOs(), h.GetArch(), h.GetPlatform(), h.GetKernel(),
			h.GetAgentVersion(), h.GetInstallType(), string(uj), s.nowMS(), ip, id)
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
)

type EnrollParams struct {
	EnrollHash   string // SHA-256 hex of the enroll token
	Fingerprint  string
	Name         string // display name for a newly created device
	NewTokenHash string // hash of the device token that will be issued
}

type EnrollResult struct {
	DeviceID int64
	Created  bool
}

// EnrollTokenUsable is the cheap pre-check done during the HTTP handshake.
func (s *Store) EnrollTokenUsable(ctx context.Context, enrollHash string) error {
	var expires sql.NullInt64
	err := s.r.QueryRowContext(ctx, `SELECT expires_at FROM enroll_tokens WHERE token_hash = ?`, enrollHash).Scan(&expires)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if expires.Valid && expires.Int64 <= s.nowMS() {
		return ErrEnrollExpired
	}
	return nil
}

// EnrollDevice binds a machine fingerprint to a device using an enroll
// token. A known fingerprint keeps its device and only gets a new token; an
// unknown one creates a device and consumes one use of the enroll token.
func (s *Store) EnrollDevice(ctx context.Context, p EnrollParams) (EnrollResult, error) {
	if strings.TrimSpace(p.Fingerprint) == "" {
		return EnrollResult{}, errors.New("store: empty fingerprint")
	}
	var out EnrollResult
	err := s.Write(ctx, func(tx *sql.Tx) error {
		out = EnrollResult{}
		now := s.nowMS()
		var tokenID, maxUses, uses int64
		var grp string
		var expires sql.NullInt64
		err := tx.QueryRowContext(ctx,
			`SELECT id, grp, expires_at, max_uses, uses FROM enroll_tokens WHERE token_hash = ?`, p.EnrollHash).
			Scan(&tokenID, &grp, &expires, &maxUses, &uses)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if expires.Valid && expires.Int64 <= now {
			return ErrEnrollExpired
		}

		var devID int64
		err = tx.QueryRowContext(ctx,
			`SELECT id FROM devices WHERE fingerprint = ? AND fingerprint <> '' ORDER BY id LIMIT 1`, p.Fingerprint).Scan(&devID)
		switch {
		case err == nil:
			if _, err := tx.ExecContext(ctx, `UPDATE devices SET token_hash = ? WHERE id = ?`, p.NewTokenHash, devID); err != nil {
				return err
			}
			out = EnrollResult{DeviceID: devID}
			return nil
		case !errors.Is(err, sql.ErrNoRows):
			return err
		}

		if maxUses > 0 && uses >= maxUses {
			return ErrEnrollExhausted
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
		out = EnrollResult{DeviceID: id, Created: true}
		return nil
	})
	if err != nil {
		return EnrollResult{}, err
	}
	return out, nil
}
