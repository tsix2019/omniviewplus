-- Migration 9 (v0.8, phase 6 plan 2): the per-channel alert digest (phase 6
-- spec, section 3.1). digest_sec is the merge period in seconds; 0 sends
-- every message at once, as before. It is a plain column, not part of the
-- sealed config, because it does not depend on the channel type. Existing
-- channels get 0.
ALTER TABLE channels ADD COLUMN digest_sec INTEGER NOT NULL DEFAULT 0
  CHECK (digest_sec IN (0, 60, 300, 900, 1800));
