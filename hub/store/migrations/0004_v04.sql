-- Migration 4 (v0.4). This one file is shared by three plans and runs as a
-- single transaction that moves PRAGMA user_version from 3 to 4:
--   * plan p2-04 (below): dashboards, status_pages, status_incidents and the
--     display indexes on alerts;
--   * plan p2-05 (appended after it): users.oidc_subject and its users_oidc
--     index;
--   * plan p2-07 (appended last): alerts.facts.
-- The parts do not depend on each other's order. Migration 4 is not released
-- before v0.4 ships, so every part must be in this file before then; do not
-- add a 0005 for any of them.

-- ===== plan p2-04: dashboards and public status pages =====
CREATE TABLE dashboards (
  id INTEGER PRIMARY KEY,
  name TEXT NOT NULL,
  owner_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  shared INTEGER NOT NULL DEFAULT 0,
  layout TEXT NOT NULL,
  created_at INTEGER NOT NULL, updated_at INTEGER NOT NULL
);

CREATE TABLE status_pages (
  id INTEGER PRIMARY KEY,
  slug TEXT NOT NULL UNIQUE COLLATE NOCASE,
  title TEXT NOT NULL,
  description TEXT NOT NULL DEFAULT '',
  domain TEXT NOT NULL DEFAULT '' COLLATE NOCASE,
  published INTEGER NOT NULL DEFAULT 0,
  items TEXT NOT NULL DEFAULT '[]',
  theme TEXT NOT NULL DEFAULT 'auto',
  created_at INTEGER NOT NULL, updated_at INTEGER NOT NULL
);
-- Slugs and domains are unique regardless of ASCII case (host names are
-- case-insensitive); lookups by slug or domain fold case as well.
CREATE UNIQUE INDEX status_pages_domain ON status_pages(domain COLLATE NOCASE) WHERE domain <> '';

CREATE TABLE status_incidents (
  id INTEGER PRIMARY KEY,
  page_id INTEGER NOT NULL REFERENCES status_pages(id) ON DELETE CASCADE,
  title TEXT NOT NULL,
  status TEXT NOT NULL CHECK (status IN ('investigating','identified','monitoring','resolved')),
  body TEXT NOT NULL,
  created_at INTEGER NOT NULL, updated_at INTEGER NOT NULL
);
-- ListStatusIncidents: a page's incidents, newest first.
CREATE INDEX status_incidents_page ON status_incidents(page_id, id);

-- Status page uptime reads one device's offline history (key, fired_at);
-- the attention list reads the alerts that are neither resolved nor
-- acknowledged. Neither may scan the whole retained alert history.
CREATE INDEX alerts_key_fired ON alerts(key, fired_at);
CREATE INDEX alerts_open_fired ON alerts(fired_at) WHERE resolved_at IS NULL AND acked_at IS NULL;

-- ===== plan p2-05: users.oidc_subject =====
ALTER TABLE users ADD COLUMN oidc_subject TEXT NOT NULL DEFAULT '';
CREATE UNIQUE INDEX users_oidc ON users(oidc_subject) WHERE oidc_subject <> '';

-- ===== plan p2-07: structured alert facts for localized text (D38, D40) =====
-- JSON written by hub/alert when an alert fires; '' for alerts fired before.
ALTER TABLE alerts ADD COLUMN facts TEXT NOT NULL DEFAULT '';
