-- Migration 6 (v0.7, phase 5 plan 2): anomaly alert rules.
-- alert_rules is rebuilt because SQLite cannot alter a CHECK constraint:
--   kind gains 'anomaly'; direction_both is new (1 = report deviations in both directions).
-- Every other column, default and constraint is unchanged.
CREATE TABLE alert_rules_new (
  id INTEGER PRIMARY KEY,
  name TEXT NOT NULL,
  scope_type TEXT NOT NULL CHECK (scope_type IN ('global','group','device')),
  scope_value TEXT NOT NULL DEFAULT '',
  kind TEXT NOT NULL CHECK (kind IN ('offline','metric','probe','anomaly')),
  metric TEXT NOT NULL DEFAULT '',
  label TEXT NOT NULL DEFAULT '*',
  op TEXT NOT NULL DEFAULT '>' CHECK (op IN ('>','<')),
  threshold REAL NOT NULL DEFAULT 0,
  recover_threshold REAL,
  duration_sec INTEGER NOT NULL DEFAULT 0,
  severity TEXT NOT NULL DEFAULT 'warning' CHECK (severity IN ('info','warning','critical')),
  repeat_sec INTEGER NOT NULL DEFAULT 1800,
  channel_ids TEXT NOT NULL DEFAULT '[]',
  enabled INTEGER NOT NULL DEFAULT 1,
  created_at INTEGER NOT NULL,
  escalate_after_sec INTEGER NOT NULL DEFAULT 0,
  escalate_channel_ids TEXT NOT NULL DEFAULT '[]',
  direction_both INTEGER NOT NULL DEFAULT 0
);
INSERT INTO alert_rules_new (id, name, scope_type, scope_value, kind, metric, label, op, threshold, recover_threshold,
                             duration_sec, severity, repeat_sec, channel_ids, enabled, created_at,
                             escalate_after_sec, escalate_channel_ids)
  SELECT id, name, scope_type, scope_value, kind, metric, label, op, threshold, recover_threshold,
         duration_sec, severity, repeat_sec, channel_ids, enabled, created_at,
         escalate_after_sec, escalate_channel_ids
  FROM alert_rules;
DROP TABLE alert_rules;
ALTER TABLE alert_rules_new RENAME TO alert_rules;
