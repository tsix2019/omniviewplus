-- Migration 2 (v0.2): device_inventory also stores the four snapshot kinds,
-- and devices remember the capabilities announced in Hello.
-- SQLite cannot alter a CHECK constraint, so the table is rebuilt.
CREATE TABLE device_inventory_new (
  device_id INTEGER NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
  kind TEXT NOT NULL CHECK (kind IN ('hardware','netinfo','containers','smart','pools','services')),
  json TEXT NOT NULL,
  updated_at INTEGER NOT NULL,
  PRIMARY KEY (device_id, kind)
);
INSERT INTO device_inventory_new (device_id, kind, json, updated_at)
  SELECT device_id, kind, json, updated_at FROM device_inventory;
DROP TABLE device_inventory;
ALTER TABLE device_inventory_new RENAME TO device_inventory;
ALTER TABLE devices ADD COLUMN capabilities TEXT NOT NULL DEFAULT '[]';
