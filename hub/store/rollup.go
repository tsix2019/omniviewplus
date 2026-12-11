package store

import (
	"context"
	"database/sql"
	"math"
)

// The three rollups are idempotent: each output bucket is rebuilt from all
// of its source rows and written with INSERT OR REPLACE, so re-running a
// window (for example after late samples arrived) replaces the aggregate
// instead of adding to it. The window [fromMS, toMS) is widened to whole
// output buckets first, so a bucket is never replaced by an aggregate of
// only part of its source rows.

// alignWindow widens [fromMS, toMS) to whole buckets of stepMS. ok is false
// when the window is empty. Timestamps are never negative.
func alignWindow(fromMS, toMS, stepMS int64) (from, to int64, ok bool) {
	if fromMS < 0 {
		fromMS = 0
	}
	if toMS <= fromMS {
		return 0, 0, false
	}
	from = fromMS - fromMS%stepMS
	to = toMS
	if r := to % stepMS; r != 0 {
		if to > math.MaxInt64-(stepMS-r) {
			to = math.MaxInt64
		} else {
			to += stepMS - r
		}
	}
	return from, to, true
}

// RollupRawTo1m aggregates samples_raw rows with fromMS <= ts < toMS into
// samples_1m. The series table drives the join so every series is a primary
// key range scan; series without data since fromMS are skipped.
func (s *Store) RollupRawTo1m(ctx context.Context, fromMS, toMS int64) error {
	from, to, ok := alignWindow(fromMS, toMS, minuteMS)
	if !ok {
		return nil
	}
	return s.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT OR REPLACE INTO samples_1m(series_id, ts, avg, max, n)
			SELECT r.series_id, r.ts - r.ts % 60000, AVG(r.value), MAX(r.value), COUNT(*)
			FROM series AS s CROSS JOIN samples_raw AS r
			WHERE r.series_id = s.id AND s.last_ts >= ?1 AND r.ts >= ?1 AND r.ts < ?2
			GROUP BY r.series_id, r.ts - r.ts % 60000`, from, to)
		return err
	})
}

// Rollup1mTo1h aggregates samples_1m into samples_1h; the hourly average is
// weighted by the sample count of each minute.
func (s *Store) Rollup1mTo1h(ctx context.Context, fromMS, toMS int64) error {
	from, to, ok := alignWindow(fromMS, toMS, hourMS)
	if !ok {
		return nil
	}
	return s.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT OR REPLACE INTO samples_1h(series_id, ts, avg, max, n)
			SELECT m.series_id, m.ts - m.ts % 3600000, SUM(m.avg * m.n) / SUM(m.n), MAX(m.max), SUM(m.n)
			FROM series AS s CROSS JOIN samples_1m AS m
			WHERE m.series_id = s.id AND s.last_ts >= ?1 AND m.ts >= ?1 AND m.ts < ?2
			GROUP BY m.series_id, m.ts - m.ts % 3600000`, from, to)
		return err
	})
}

// RollupProbesTo1h aggregates probe_results_raw into probe_results_1h.
// avg_value averages the results that carry a value and is NULL when none does.
func (s *Store) RollupProbesTo1h(ctx context.Context, fromMS, toMS int64) error {
	from, to, ok := alignWindow(fromMS, toMS, hourMS)
	if !ok {
		return nil
	}
	return s.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT OR REPLACE INTO probe_results_1h(probe_id, ts, ok_count, total, avg_latency_ms, avg_value)
			SELECT r.probe_id, r.ts - r.ts % 3600000, SUM(r.ok), COUNT(*), AVG(r.latency_ms), AVG(r.value)
			FROM probes AS p CROSS JOIN probe_results_raw AS r
			WHERE r.probe_id = p.id AND r.ts >= ?1 AND r.ts < ?2
			GROUP BY r.probe_id, r.ts - r.ts % 3600000`, from, to)
		return err
	})
}
