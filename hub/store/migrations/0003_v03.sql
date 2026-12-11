-- Migration 3 (v0.3). This one file is shared by two plans and runs as a single
-- transaction that moves PRAGMA user_version from 2 to 3:
--   * plan p2-03 (below): alert_rules, alerts, traffic_plans, traffic_usage;
--   * plan p2-02 (appended at the end of this file by its Task 9): probes,
--     probe_results_raw, probe_results_1h, silences.
-- Migration 3 is not released before v0.3 ships, so both parts must be in this
-- file before then; do not add a 0004 for either of them.

-- ===========================================================================
-- migration 3 (0003_v03.sql), part "plan p2-03": alert escalation + traffic ledger.
-- Plan p2-02 contributes the probes / probe_results / silences statements to this
-- same file. The two parts touch disjoint tables and may appear in either order.
-- The rebuild of alerts belongs to this part only.
-- ===========================================================================
ALTER TABLE alert_rules ADD COLUMN escalate_after_sec INTEGER NOT NULL DEFAULT 0;
ALTER TABLE alert_rules ADD COLUMN escalate_channel_ids TEXT NOT NULL DEFAULT '[]';

-- alerts: rebuilt so that device_id becomes nullable (probes run by the hub
-- have no device) and escalated_at is added. Same columns otherwise.
-- No table, trigger or view refers to alerts, so dropping it is safe with
-- foreign keys on; DROP TABLE drops its two indexes, recreated below.
CREATE TABLE alerts_new (
  id INTEGER PRIMARY KEY,
  rule_id INTEGER,
  device_id INTEGER REFERENCES devices(id) ON DELETE CASCADE,
  key TEXT NOT NULL,
  kind TEXT NOT NULL, severity TEXT NOT NULL,
  title TEXT NOT NULL, detail TEXT NOT NULL,
  value REAL,
  fired_at INTEGER NOT NULL,
  resolved_at INTEGER,
  last_notified_at INTEGER NOT NULL DEFAULT 0,
  acked_by TEXT NOT NULL DEFAULT '', acked_at INTEGER,
  escalated_at INTEGER
);
INSERT INTO alerts_new (id, rule_id, device_id, key, kind, severity, title, detail, value,
                        fired_at, resolved_at, last_notified_at, acked_by, acked_at)
  SELECT id, rule_id, device_id, key, kind, severity, title, detail, value,
         fired_at, resolved_at, last_notified_at, acked_by, acked_at
  FROM alerts;
DROP TABLE alerts;
ALTER TABLE alerts_new RENAME TO alerts;
CREATE UNIQUE INDEX alerts_firing ON alerts(key) WHERE resolved_at IS NULL;
CREATE INDEX alerts_fired ON alerts(fired_at);

CREATE TABLE traffic_plans (
  device_id INTEGER PRIMARY KEY REFERENCES devices(id) ON DELETE CASCADE,
  iface TEXT NOT NULL DEFAULT '',
  cycle_kind TEXT NOT NULL CHECK (cycle_kind IN ('monthly','days','manual')),
  cycle_day INTEGER NOT NULL DEFAULT 1,
  cycle_days INTEGER NOT NULL DEFAULT 30,
  anchor_at INTEGER NOT NULL,
  tz TEXT NOT NULL DEFAULT 'UTC',
  quota_bytes INTEGER NOT NULL DEFAULT 0,
  direction TEXT NOT NULL DEFAULT 'both' CHECK (direction IN ('both','rx','tx','max')),
  expires_at INTEGER,
  price TEXT NOT NULL DEFAULT '',
  updated_at INTEGER NOT NULL
);

CREATE TABLE traffic_usage (
  device_id INTEGER NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
  cycle_start INTEGER NOT NULL,
  rx INTEGER NOT NULL DEFAULT 0, tx INTEGER NOT NULL DEFAULT 0,
  adj_rx INTEGER NOT NULL DEFAULT 0, adj_tx INTEGER NOT NULL DEFAULT 0,
  last_rx_total REAL, last_tx_total REAL,
  PRIMARY KEY (device_id, cycle_start)
);

-- ===== end of the p2-03 block =====

-- ===========================================================================
-- Plan p2-02 Task 9: append the probes / probe_results / silences block BELOW
-- this line, unchanged (no DDL on alerts there).
-- ===========================================================================
