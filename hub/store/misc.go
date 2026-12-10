package store

import (
	"context"
	"database/sql"
	"errors"
)

// SaveInventory stores the latest hardware or netinfo document of a device.
func (s *Store) SaveInventory(ctx context.Context, deviceID int64, kind string, doc []byte) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO device_inventory(device_id, kind, json, updated_at) VALUES(?, ?, ?, ?)
			ON CONFLICT(device_id, kind) DO UPDATE SET json = excluded.json, updated_at = excluded.updated_at`,
			deviceID, kind, string(doc), s.nowMS())
		return err
	})
}

func (s *Store) GetSetting(ctx context.Context, key string) (string, bool, error) {
	var v string
	err := s.r.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = ?`, key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return v, true, nil
}

func (s *Store) SetSetting(ctx context.Context, key, value string) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO settings(key, value) VALUES(?, ?)
			ON CONFLICT(key) DO UPDATE SET value = excluded.value`, key, value)
		return err
	})
}
