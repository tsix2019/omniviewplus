-- Migration 5 (v0.6, phase 4): phones paired with the hub. The two token
-- hashes belong to the ovp_mob_ (full) and ovp_wgt_ (summary only) tokens of
-- the device; deleting the row revokes both. channels.type gains the value
-- 'app'; that column has no CHECK constraint, so the channels table is left
-- alone.
CREATE TABLE mobile_devices (
  id INTEGER PRIMARY KEY,
  user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  name TEXT NOT NULL,
  platform TEXT NOT NULL CHECK (platform IN ('ios','android')),
  app_version TEXT NOT NULL DEFAULT '',
  token_hash TEXT NOT NULL UNIQUE,
  widget_token_hash TEXT NOT NULL UNIQUE,
  push_provider TEXT NOT NULL DEFAULT '' CHECK (push_provider IN ('','apns','fcm')),
  push_token TEXT NOT NULL DEFAULT '',
  push_env TEXT NOT NULL DEFAULT '',
  push_min_severity TEXT NOT NULL DEFAULT 'warning',
  push_privacy TEXT NOT NULL DEFAULT 'full' CHECK (push_privacy IN ('full','generic')),
  last_seen INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL
);
