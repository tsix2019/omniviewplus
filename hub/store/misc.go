package store

import (
	"context"
	"database/sql"
	"errors"
)

// InstallLocaleKey is the settings key of the language chosen at setup
// ("en" or "zh-CN"; hub/alert writes it once, D39). Hub-written text that
// follows the install language reads it: default rule names (hub/alert) and
// alert digests and rate-limit summaries (hub/notify).
const InstallLocaleKey = "install.locale"

// SaveInventory stores the latest document of one kind for a device: a
// hardware or netinfo inventory, or a containers, smart, pools or services
// state snapshot (schema version 2). It returns ErrNotFound if the device does not exist (for example because
// it was deleted while the document was on its way).
func (s *Store) SaveInventory(ctx context.Context, deviceID int64, kind string, doc []byte) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		// The WHERE EXISTS guard turns a missing device into zero rows
		// instead of a foreign key error, as in resolveSeries.
		res, err := tx.ExecContext(ctx, `INSERT INTO device_inventory(device_id, kind, json, updated_at)
			SELECT ?1, ?2, ?3, ?4 WHERE EXISTS (SELECT 1 FROM devices WHERE id = ?1)
			ON CONFLICT(device_id, kind) DO UPDATE SET json = excluded.json, updated_at = excluded.updated_at`,
			deviceID, kind, string(doc), s.nowMS())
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
