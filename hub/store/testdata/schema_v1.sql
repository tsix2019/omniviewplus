CREATE TABLE users (
  id INTEGER PRIMARY KEY,
  username TEXT NOT NULL UNIQUE,
  password_hash TEXT NOT NULL,          -- pbkdf2-sha256$600000$<salt b64>$<hash b64>
  role TEXT NOT NULL CHECK (role IN ('admin','operator','viewer')),
  totp_secret_enc BLOB,                 -- 加密；NULL 表示未启用
  must_change_password INTEGER NOT NULL DEFAULT 0,
  disabled INTEGER NOT NULL DEFAULT 0,
  locale TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL
);

CREATE TABLE sessions (
  id_hash TEXT PRIMARY KEY,             -- 会话 ID 的 SHA-256
  user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  created_at INTEGER NOT NULL,
  expires_at INTEGER NOT NULL,
  ip TEXT NOT NULL, user_agent TEXT NOT NULL
);

CREATE TABLE api_tokens (
  id INTEGER PRIMARY KEY,
  user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  name TEXT NOT NULL,
  token_hash TEXT NOT NULL UNIQUE,
  scope TEXT NOT NULL CHECK (scope IN ('read','write')),
  expires_at INTEGER,                   -- NULL 永不过期
  last_used_at INTEGER,
  created_at INTEGER NOT NULL
);

CREATE TABLE audit_log (
  id INTEGER PRIMARY KEY,
  at INTEGER NOT NULL,
  user_id INTEGER, username TEXT NOT NULL,
  ip TEXT NOT NULL,
  action TEXT NOT NULL,                 -- 例如 device.create、rule.update、login.fail
  target TEXT NOT NULL,
  detail TEXT NOT NULL                  -- JSON，不含密钥
);
CREATE INDEX audit_at ON audit_log(at);

CREATE TABLE devices (
  id INTEGER PRIMARY KEY,
  name TEXT NOT NULL,
  token_hash TEXT NOT NULL UNIQUE,
  fingerprint TEXT NOT NULL DEFAULT '',
  grp TEXT NOT NULL DEFAULT '',
  note TEXT NOT NULL DEFAULT '',
  hostname TEXT NOT NULL DEFAULT '',
  os TEXT NOT NULL DEFAULT '', arch TEXT NOT NULL DEFAULT '',
  platform TEXT NOT NULL DEFAULT '', kernel TEXT NOT NULL DEFAULT '',
  agent_version TEXT NOT NULL DEFAULT '',
  install_type TEXT NOT NULL DEFAULT '',
  unsupported TEXT NOT NULL DEFAULT '[]',   -- 不支持的指标名 JSON 数组
  last_seen INTEGER NOT NULL DEFAULT 0,
  last_ip TEXT NOT NULL DEFAULT '',
  created_at INTEGER NOT NULL
);
CREATE INDEX devices_fp ON devices(fingerprint) WHERE fingerprint <> '';

CREATE TABLE enroll_tokens (
  id INTEGER PRIMARY KEY,
  name TEXT NOT NULL,
  token_hash TEXT NOT NULL UNIQUE,
  grp TEXT NOT NULL DEFAULT '',         -- 登记的设备自动进入的分组
  expires_at INTEGER,                   -- NULL 永不过期
  max_uses INTEGER NOT NULL DEFAULT 0,  -- 0 不限
  uses INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL
);

CREATE TABLE device_inventory (
  device_id INTEGER NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
  kind TEXT NOT NULL CHECK (kind IN ('hardware','netinfo')),
  json TEXT NOT NULL,
  updated_at INTEGER NOT NULL,
  PRIMARY KEY (device_id, kind)
);

CREATE TABLE series (
  id INTEGER PRIMARY KEY,
  device_id INTEGER NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
  metric TEXT NOT NULL,
  label TEXT NOT NULL DEFAULT '',
  last_ts INTEGER NOT NULL DEFAULT 0,
  last_value REAL NOT NULL DEFAULT 0,
  UNIQUE (device_id, metric, label)
);

CREATE TABLE samples_raw (
  series_id INTEGER NOT NULL, ts INTEGER NOT NULL, value REAL NOT NULL,
  PRIMARY KEY (series_id, ts)
) WITHOUT ROWID;

CREATE TABLE samples_1m (
  series_id INTEGER NOT NULL, ts INTEGER NOT NULL,   -- 分钟起点
  avg REAL NOT NULL, max REAL NOT NULL, n INTEGER NOT NULL,
  PRIMARY KEY (series_id, ts)
) WITHOUT ROWID;

CREATE TABLE samples_1h (
  series_id INTEGER NOT NULL, ts INTEGER NOT NULL,   -- 小时起点
  avg REAL NOT NULL, max REAL NOT NULL, n INTEGER NOT NULL,
  PRIMARY KEY (series_id, ts)
) WITHOUT ROWID;

CREATE TABLE probes (
  id INTEGER PRIMARY KEY,
  device_id INTEGER NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
  name TEXT NOT NULL,
  kind TEXT NOT NULL CHECK (kind IN ('http','tcp','process')),
  target TEXT NOT NULL,
  interval_sec INTEGER NOT NULL DEFAULT 60,
  timeout_sec INTEGER NOT NULL DEFAULT 10,
  expect TEXT NOT NULL DEFAULT '',
  expect_status INTEGER NOT NULL DEFAULT 0,
  severity TEXT NOT NULL DEFAULT 'warning',
  enabled INTEGER NOT NULL DEFAULT 1,
  last_ok INTEGER,                      -- NULL 未知
  last_checked_at INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL
);

CREATE TABLE probe_results_raw (
  probe_id INTEGER NOT NULL, ts INTEGER NOT NULL,
  ok INTEGER NOT NULL, latency_ms INTEGER NOT NULL, detail TEXT NOT NULL,
  PRIMARY KEY (probe_id, ts)
) WITHOUT ROWID;

CREATE TABLE probe_results_1h (
  probe_id INTEGER NOT NULL, ts INTEGER NOT NULL,
  ok_count INTEGER NOT NULL, total INTEGER NOT NULL, avg_latency_ms REAL NOT NULL,
  PRIMARY KEY (probe_id, ts)
) WITHOUT ROWID;

CREATE TABLE channels (
  id INTEGER PRIMARY KEY,
  name TEXT NOT NULL UNIQUE,
  type TEXT NOT NULL,                   -- feishu|wecom|dingtalk|bark|webhook|email|telegram|ntfy
  config_enc BLOB NOT NULL,             -- 加密的 JSON
  enabled INTEGER NOT NULL DEFAULT 1,
  min_severity TEXT NOT NULL DEFAULT 'info',
  created_at INTEGER NOT NULL
);

CREATE TABLE alert_rules (
  id INTEGER PRIMARY KEY,
  name TEXT NOT NULL,
  scope_type TEXT NOT NULL CHECK (scope_type IN ('global','group','device')),
  scope_value TEXT NOT NULL DEFAULT '', -- 分组名或设备 ID 字符串
  kind TEXT NOT NULL CHECK (kind IN ('offline','metric','probe')),
  metric TEXT NOT NULL DEFAULT '',
  label TEXT NOT NULL DEFAULT '*',      -- '*' 表示该指标的每个标签分别求值
  op TEXT NOT NULL DEFAULT '>' CHECK (op IN ('>','<')),
  threshold REAL NOT NULL DEFAULT 0,
  recover_threshold REAL,               -- NULL 表示与 threshold 相同
  duration_sec INTEGER NOT NULL DEFAULT 0,
  severity TEXT NOT NULL DEFAULT 'warning' CHECK (severity IN ('info','warning','critical')),
  repeat_sec INTEGER NOT NULL DEFAULT 1800,
  channel_ids TEXT NOT NULL DEFAULT '[]',   -- 空数组表示全部启用的渠道
  enabled INTEGER NOT NULL DEFAULT 1,
  created_at INTEGER NOT NULL
);

CREATE TABLE alerts (
  id INTEGER PRIMARY KEY,
  rule_id INTEGER,                      -- 探测自身触发时为 NULL
  device_id INTEGER NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
  key TEXT NOT NULL,                    -- 去重键，见 9.2
  kind TEXT NOT NULL, severity TEXT NOT NULL,
  title TEXT NOT NULL, detail TEXT NOT NULL,
  value REAL,
  fired_at INTEGER NOT NULL,
  resolved_at INTEGER,                  -- NULL 表示进行中
  last_notified_at INTEGER NOT NULL DEFAULT 0,
  acked_by TEXT NOT NULL DEFAULT '', acked_at INTEGER
);
CREATE UNIQUE INDEX alerts_firing ON alerts(key) WHERE resolved_at IS NULL;
CREATE INDEX alerts_fired ON alerts(fired_at);

CREATE TABLE silences (
  id INTEGER PRIMARY KEY,
  scope_type TEXT NOT NULL CHECK (scope_type IN ('global','group','device')),
  scope_value TEXT NOT NULL DEFAULT '',
  starts_at INTEGER NOT NULL, ends_at INTEGER NOT NULL,
  reason TEXT NOT NULL DEFAULT '',
  created_by TEXT NOT NULL, created_at INTEGER NOT NULL
);

CREATE TABLE settings (
  key TEXT PRIMARY KEY, value TEXT NOT NULL
);
