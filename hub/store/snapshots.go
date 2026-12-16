package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/tsix2019/omniviewplus/proto/capability"
)

// GetSnapshot returns one stored state snapshot (or inventory document) of a
// device together with the time it was last written (Unix milliseconds).
// The per-client "clients" snapshot is denied (ErrNotFound): only
// ClientSnapshot returns it.
func (s *Store) GetSnapshot(ctx context.Context, deviceID int64, kind string) ([]byte, int64, error) {
	if kind == capability.KindClients {
		return nil, 0, ErrNotFound
	}
	return s.snapshotRow(ctx, deviceID, kind)
}

// snapshotRow reads one device_inventory row, whatever its kind.
func (s *Store) snapshotRow(ctx context.Context, deviceID int64, kind string) ([]byte, int64, error) {
	var (
		js string
		at int64
	)
	err := s.Reader().QueryRowContext(ctx,
		`SELECT json, updated_at FROM device_inventory WHERE device_id = ? AND kind = ?`,
		deviceID, kind).Scan(&js, &at)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, 0, ErrNotFound
	}
	if err != nil {
		return nil, 0, err
	}
	return []byte(js), at, nil
}

// SetDeviceCapabilities stores the capability list a device announced in Hello.
func (s *Store) SetDeviceCapabilities(ctx context.Context, id int64, caps []string) error {
	if caps == nil {
		caps = []string{}
	}
	js, err := json.Marshal(caps)
	if err != nil {
		return err
	}
	return s.Write(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `UPDATE devices SET capabilities = ? WHERE id = ?`, string(js), id)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if n == 0 {
			return ErrNotFound
		}
		return nil
	})
}

// DeviceCapabilities returns the stored capability list. Never nil.
func (s *Store) DeviceCapabilities(ctx context.Context, id int64) ([]string, error) {
	var js string
	err := s.Reader().QueryRowContext(ctx, `SELECT capabilities FROM devices WHERE id = ?`, id).Scan(&js)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	caps := []string{}
	if err := json.Unmarshal([]byte(js), &caps); err != nil || caps == nil {
		return []string{}, nil // a damaged value is treated as "no capabilities"
	}
	return caps, nil
}
