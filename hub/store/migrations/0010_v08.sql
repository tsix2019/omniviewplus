-- Migration 10 (v0.8, phase 6 plan 3, polish item 13): the report scheduler
-- also remembers the period of the scheduled send before the last one, so
-- that switching a report weekly -> monthly -> weekly (or back) within a day
-- or two, with a send in between, does not send the earlier period again.
-- SetReportSent moves last_period_* here before it records a new send.
ALTER TABLE reports ADD COLUMN prev_period_start INTEGER;
ALTER TABLE reports ADD COLUMN prev_period_end INTEGER;
