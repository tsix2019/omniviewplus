-- Migration 7 (v0.7, phase 5 plan 2): scheduled weekly and monthly reports.
-- channel_ids is a JSON id list ('[]' = every enabled channel). The generated
-- documents are kept in settings under "report:<id>:<period_start>".
CREATE TABLE reports (
  id INTEGER PRIMARY KEY,
  name TEXT NOT NULL,
  period TEXT NOT NULL CHECK (period IN ('weekly','monthly')),
  send_weekday INTEGER NOT NULL DEFAULT 1,   -- weekly: 1-7, Monday is 1
  send_day INTEGER NOT NULL DEFAULT 1,       -- monthly: 1-28
  send_minute INTEGER NOT NULL DEFAULT 540,  -- minute of the day; 540 is 09:00
  tz TEXT NOT NULL DEFAULT 'UTC',
  scope_type TEXT NOT NULL CHECK (scope_type IN ('global','group','device')),
  scope_value TEXT NOT NULL DEFAULT '',
  channel_ids TEXT NOT NULL DEFAULT '[]',
  locale TEXT NOT NULL DEFAULT 'en',
  enabled INTEGER NOT NULL DEFAULT 1,
  last_sent_at INTEGER,
  last_period_start INTEGER,                 -- start of the period the last scheduled send reported
  last_period_end INTEGER,                   -- end of that period
  created_at INTEGER NOT NULL
);
