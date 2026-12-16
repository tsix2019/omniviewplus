-- Migration 8 (v0.7, phase 5 plan 3, "migration C"): device_inventory accepts
-- the "clients" snapshot of OpenWrt routers (per-client traffic; only
-- hub/clients reads it, the generic readers deny it).
-- SQLite cannot alter a CHECK constraint, so the table is rebuilt (same
-- pattern as migration 2); every other column and constraint is unchanged.
CREATE TABLE device_inventory_new (
  device_id INTEGER NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
  kind TEXT NOT NULL CHECK (kind IN ('hardware','netinfo','containers','smart','pools','services','clients')),
  json TEXT NOT NULL,
  updated_at INTEGER NOT NULL,
  PRIMARY KEY (device_id, kind)
);
INSERT INTO device_inventory_new (device_id, kind, json, updated_at)
  SELECT device_id, kind, json, updated_at FROM device_inventory;
DROP TABLE device_inventory;
ALTER TABLE device_inventory_new RENAME TO device_inventory;
