package store

import (
	"context"
	"database/sql"
)

// UpdateDeviceMeta changes name, group and/or note; nil leaves a field untouched.
func (s *Store) UpdateDeviceMeta(ctx context.Context, id int64, name, group, note *string) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		return affectedOrNotFound(tx.ExecContext(ctx,
			`UPDATE devices SET name = COALESCE(?, name), grp = COALESCE(?, grp), note = COALESCE(?, note) WHERE id = ?`,
			name, group, note, id))
	})
}

// SetDeviceTokenHash replaces the device's token hash. Callers commit this
// first, then call ForgetDevice and ingest.Disconnect.
func (s *Store) SetDeviceTokenHash(ctx context.Context, id int64, tokenHash string) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		return affectedOrNotFound(tx.ExecContext(ctx, `UPDATE devices SET token_hash = ? WHERE id = ?`, tokenHash, id))
	})
}

// DeleteDevice removes the device together with its samples, probe results
// and the silences scoped to it or to its probes. Series, probes, inventory
// and alerts follow through ON DELETE CASCADE; the sample and probe-result
// tables have no foreign keys and silence scopes are text, so they are cleared
// explicitly first. (SQLite reuses the id of the newest device or probe once
// it is deleted, and a recurring silence never ends.) After it returns,
// callers must call ForgetDevice and ingest.Disconnect.
func (s *Store) DeleteDevice(ctx context.Context, id int64) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		for _, q := range []string{
			`DELETE FROM samples_raw WHERE series_id IN (SELECT id FROM series WHERE device_id = ?)`,
			`DELETE FROM samples_1m WHERE series_id IN (SELECT id FROM series WHERE device_id = ?)`,
			`DELETE FROM samples_1h WHERE series_id IN (SELECT id FROM series WHERE device_id = ?)`,
			`DELETE FROM probe_results_raw WHERE probe_id IN (SELECT id FROM probes WHERE device_id = ?)`,
			`DELETE FROM probe_results_1h WHERE probe_id IN (SELECT id FROM probes WHERE device_id = ?)`,
			`DELETE FROM silences WHERE scope_type = 'probe'
			   AND scope_value IN (SELECT CAST(id AS TEXT) FROM probes WHERE device_id = ?)`,
			`DELETE FROM silences WHERE scope_type = 'device' AND scope_value = CAST(? AS TEXT)`,
		} {
			if _, err := tx.ExecContext(ctx, q, id); err != nil {
				return err
			}
		}
		return affectedOrNotFound(tx.ExecContext(ctx, `DELETE FROM devices WHERE id = ?`, id))
	})
}

// InventoryItem is one inventory document (a hardware or netinfo row of
// device_inventory; the snapshot rows in that table are read by GetSnapshot).
type InventoryItem struct {
	Kind      string // hardware | netinfo
	JSON      string
	UpdatedAt int64
}

// GetInventory returns the stored hardware and netinfo documents of a
// device; never nil. State snapshots (containers, smart, pools, services)
// share the table but are not returned.
func (s *Store) GetInventory(ctx context.Context, deviceID int64) ([]InventoryItem, error) {
	rows, err := s.Reader().QueryContext(ctx,
		`SELECT kind, json, updated_at FROM device_inventory
		WHERE device_id = ? AND kind IN ('hardware', 'netinfo') ORDER BY kind`, deviceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []InventoryItem{}
	for rows.Next() {
		var it InventoryItem
		if err := rows.Scan(&it.Kind, &it.JSON, &it.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

// FiringAlertCounts returns the number of unresolved alerts per device.
// Alerts without a device (probes run by the hub) are counted under 0.
func (s *Store) FiringAlertCounts(ctx context.Context) (map[int64]int, error) {
	rows, err := s.Reader().QueryContext(ctx,
		`SELECT COALESCE(device_id, 0), COUNT(*) FROM alerts WHERE resolved_at IS NULL GROUP BY COALESCE(device_id, 0)`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]int{}
	for rows.Next() {
		var id int64
		var n int
		if err := rows.Scan(&id, &n); err != nil {
			return nil, err
		}
		out[id] = n
	}
	return out, rows.Err()
}
