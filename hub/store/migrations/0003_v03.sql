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

-- ===========================================================================
-- Migration 3, probes and silences (plan p2-02). It touches probes,
-- probe_results_raw, probe_results_1h and silences only; the statements of
-- plan p2-03 (alert_rules, alerts, traffic_*) live in this same file and the
-- two blocks do not depend on each other's order.
-- SQLite cannot change a CHECK constraint or drop NOT NULL in place; such
-- tables are rebuilt: create new -> copy -> drop old -> rename.
-- ===========================================================================

-- probes: device_id becomes nullable (hub-run probes), more kinds, new columns.
CREATE TABLE probes_new (
  id INTEGER PRIMARY KEY,
  device_id INTEGER REFERENCES devices(id) ON DELETE CASCADE,   -- NULL: run by the hub
  name TEXT NOT NULL,
  kind TEXT NOT NULL CHECK (kind IN ('http','tcp','process','icmp','dns','tls','container','multistep','domain','push')),
  target TEXT NOT NULL,
  interval_sec INTEGER NOT NULL DEFAULT 60,
  timeout_sec INTEGER NOT NULL DEFAULT 10,
  expect TEXT NOT NULL DEFAULT '',
  expect_status INTEGER NOT NULL DEFAULT 0,
  severity TEXT NOT NULL DEFAULT 'warning',
  enabled INTEGER NOT NULL DEFAULT 1,
  last_ok INTEGER,                      -- NULL: unknown
  last_checked_at INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL,
  runner TEXT NOT NULL DEFAULT 'agent' CHECK (runner IN ('agent','hub')),
  params TEXT NOT NULL DEFAULT '{}',    -- JSON: json_path, json_expect, steps, min_days, count, dns_type, dns_server, grace_sec
  push_token_hash TEXT,                 -- push probes only
  last_value REAL,
  CHECK ((runner = 'agent') = (device_id IS NOT NULL))
);
INSERT INTO probes_new(id, device_id, name, kind, target, interval_sec, timeout_sec, expect, expect_status,
    severity, enabled, last_ok, last_checked_at, created_at)
  SELECT id, device_id, name, kind, target, interval_sec, timeout_sec, expect, expect_status,
    severity, enabled, last_ok, last_checked_at, created_at
  FROM probes;
DROP TABLE probes;
ALTER TABLE probes_new RENAME TO probes;
CREATE UNIQUE INDEX probes_push_token ON probes(push_token_hash) WHERE push_token_hash IS NOT NULL;

-- Dropping the old table dropped its trigger; DROP TABLE itself fires no
-- trigger, so the probe results are still there.
CREATE TRIGGER probes_delete_results AFTER DELETE ON probes BEGIN
  DELETE FROM probe_results_raw WHERE probe_id = OLD.id;
  DELETE FROM probe_results_1h WHERE probe_id = OLD.id;
END;

ALTER TABLE probe_results_raw ADD COLUMN value REAL;
ALTER TABLE probe_results_1h ADD COLUMN avg_value REAL;

-- silences: probe scope and recurring maintenance windows. For a recurring
-- silence starts_at/ends_at bound the dates on which the rule applies.
CREATE TABLE silences_new (
  id INTEGER PRIMARY KEY,
  scope_type TEXT NOT NULL CHECK (scope_type IN ('global','group','device','probe')),
  scope_value TEXT NOT NULL DEFAULT '',
  starts_at INTEGER NOT NULL, ends_at INTEGER NOT NULL,
  reason TEXT NOT NULL DEFAULT '',
  created_by TEXT NOT NULL, created_at INTEGER NOT NULL,
  recur TEXT NOT NULL DEFAULT '' CHECK (recur IN ('','daily','weekly')),
  weekdays INTEGER NOT NULL DEFAULT 0,      -- bit mask, bit 0 = Monday
  start_minute INTEGER NOT NULL DEFAULT 0,  -- minute of the day
  duration_min INTEGER NOT NULL DEFAULT 0,
  tz TEXT NOT NULL DEFAULT 'UTC'
);
INSERT INTO silences_new(id, scope_type, scope_value, starts_at, ends_at, reason, created_by, created_at)
  SELECT id, scope_type, scope_value, starts_at, ends_at, reason, created_by, created_at FROM silences;
DROP TABLE silences;
ALTER TABLE silences_new RENAME TO silences;

-- ===== end of the p2-02 block =====
