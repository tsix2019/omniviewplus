package store

import "context"

// SeriesKey orders series the way QueryRange returns them.
type SeriesKey struct {
	DeviceID      int64
	Metric, Label string
}

// QueryRangePage is QueryRange for at most limit series that sort after
// `after` (nil = from the start), ordered by device_id, metric, label. next
// is the key of the last series returned when more follow, else nil.
//
// The order is the UNIQUE (device_id, metric, label) key of series with
// SQLite's BINARY collation, used by both ORDER BY and the row-value
// comparison, so a walk never repeats or skips a series that existed when it
// started; one inserted meanwhile shows up only if it sorts after the page
// being read.
//
// Per-client metrics are dropped from the request (genericMetrics), as in
// QueryRange.
func (s *Store) QueryRangePage(ctx context.Context, deviceIDs []int64, metrics []string, label *string,
	fromMS, toMS int64, after *SeriesKey, limit int) (data []SeriesData, next *SeriesKey, err error) {
	metrics = genericMetrics(metrics)
	if len(deviceIDs) == 0 || len(metrics) == 0 || toMS < fromMS || toMS < 0 || limit <= 0 {
		return nil, nil, nil
	}
	if fromMS < 0 {
		fromMS = 0
	}
	where, args := seriesWhere(deviceIDs, metrics, label)
	if after != nil {
		where += ` AND (device_id, metric, label) > (?, ?, ?)`
		args = append(args, after.DeviceID, after.Metric, after.Label)
	}
	args = append(args, limit+1)
	ids, out, err := s.readSeries(ctx, `SELECT id, device_id, metric, label FROM series`+where+
		` ORDER BY device_id, metric, label LIMIT ?`, args...)
	if err != nil {
		return nil, nil, err
	}
	if len(out) > limit {
		ids, out = ids[:limit], out[:limit]
		last := out[limit-1]
		next = &SeriesKey{DeviceID: last.DeviceID, Metric: last.Metric, Label: last.Label}
	}
	if err := s.fillPoints(ctx, out, ids, fromMS, toMS); err != nil {
		return nil, nil, err
	}
	return out, next, nil
}
