package store

import (
	"context"
	"strings"

	pmetrics "github.com/tsix2019/omniviewplus/proto/metrics"
)

type Point struct {
	TS       int64
	Avg, Max float64
}

type SeriesData struct {
	DeviceID      int64
	Metric, Label string
	Points        []Point
}

const (
	minuteMS = 60_000
	hourMS   = 3_600_000

	rawRangeMS  = 2 * hourMS  // ranges up to this read samples_raw
	m1RangeMS   = 48 * hourMS // ranges up to this read samples_1m
	m1MaxPoints = 1440
	h1MaxPoints = 1000
)

// notClientSQL is the SQL condition, on the metric column of series, that
// leaves per-client series out. It matches metrics.IsClient: the prefix is
// ASCII, so substr's character count equals HasPrefix's byte count.
const notClientSQL = `substr(metric, 1, 7) <> 'client.'`

// genericMetrics drops the per-client metrics from a list of requested
// metric names. Every generic reader (QueryRange, QueryRangePage,
// CountSeries) passes its request through it: per-client data is denied by
// default and only served by the Client* readers (clients.go). The deny keys
// on the client. prefix, not on the kind of device, because ingest only
// checks the syntax of a name and any agent can send client.* samples.
func genericMetrics(metrics []string) []string {
	out := make([]string, 0, len(metrics))
	for _, m := range metrics {
		if !pmetrics.IsClient(m) {
			out = append(out, m)
		}
	}
	return out
}

func placeholders(n int) string {
	return strings.TrimSuffix(strings.Repeat("?,", n), ",")
}

// seriesWhere builds the WHERE clause (with its leading space) and arguments
// selecting series by devices, metrics and optional label. QueryRange and
// CountSeries share it so they always agree on what a query matches.
func seriesWhere(deviceIDs []int64, metrics []string, label *string) (string, []any) {
	args := make([]any, 0, len(deviceIDs)+len(metrics)+1)
	for _, id := range deviceIDs {
		args = append(args, id)
	}
	for _, m := range metrics {
		args = append(args, m)
	}
	w := ` WHERE device_id IN (` + placeholders(len(deviceIDs)) +
		`) AND metric IN (` + placeholders(len(metrics)) + `)`
	if label != nil {
		w += ` AND label = ?`
		args = append(args, *label)
	}
	return w, args
}

// CountSeries returns how many series QueryRange would return for the same
// arguments. Callers use it to cap a request before reading any samples.
// Per-client metrics are not counted (genericMetrics).
func (s *Store) CountSeries(ctx context.Context, deviceIDs []int64, metrics []string, label *string) (int, error) {
	metrics = genericMetrics(metrics)
	if len(deviceIDs) == 0 || len(metrics) == 0 {
		return 0, nil
	}
	where, args := seriesWhere(deviceIDs, metrics, label)
	var n int
	if err := s.r.QueryRowContext(ctx, `SELECT COUNT(*) FROM series`+where, args...).Scan(&n); err != nil {
		return 0, err
	}
	return n, nil
}

// QueryRange returns the history of every series matching the devices,
// metrics and (optional) label, reading the table that fits the range.
// Per-client metrics are dropped from the request; see ClientRange.
func (s *Store) QueryRange(ctx context.Context, deviceIDs []int64, metrics []string, label *string, fromMS, toMS int64) ([]SeriesData, error) {
	return s.queryRange(ctx, deviceIDs, genericMetrics(metrics), label, fromMS, toMS)
}

// queryRange is QueryRange without the per-client deny. Only QueryRange and
// ClientRange call it.
func (s *Store) queryRange(ctx context.Context, deviceIDs []int64, metrics []string, label *string, fromMS, toMS int64) ([]SeriesData, error) {
	if len(deviceIDs) == 0 || len(metrics) == 0 || toMS < fromMS || toMS < 0 {
		return nil, nil
	}
	// Timestamps are never negative; clamping keeps toMS-fromMS from wrapping.
	if fromMS < 0 {
		fromMS = 0
	}
	where, args := seriesWhere(deviceIDs, metrics, label)
	q := `SELECT id, device_id, metric, label FROM series` + where + ` ORDER BY device_id, metric, label`

	ids, out, err := s.readSeries(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	if err := s.fillPoints(ctx, out, ids, fromMS, toMS); err != nil {
		return nil, err
	}
	return out, nil
}

// readSeries runs a query selecting id, device_id, metric, label from series
// and returns the ids alongside the series they belong to.
func (s *Store) readSeries(ctx context.Context, q string, args ...any) ([]int64, []SeriesData, error) {
	rows, err := s.r.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	var ids []int64
	var out []SeriesData
	for rows.Next() {
		var id int64
		var sd SeriesData
		if err := rows.Scan(&id, &sd.DeviceID, &sd.Metric, &sd.Label); err != nil {
			return nil, nil, err
		}
		ids = append(ids, id)
		out = append(out, sd)
	}
	if err := rows.Close(); err != nil {
		return nil, nil, err
	}
	return ids, out, rows.Err()
}

// fillPoints reads the points of each series (out[i] has the id ids[i]) from
// the table that fits the range. fromMS is already clamped to zero.
func (s *Store) fillPoints(ctx context.Context, out []SeriesData, ids []int64, fromMS, toMS int64) error {
	span := toMS - fromMS
	for i, id := range ids {
		var pts []Point
		var err error
		switch {
		case span <= rawRangeMS:
			pts, err = s.rawPoints(ctx, id, fromMS, toMS)
		case span <= m1RangeMS:
			pts, err = s.aggPoints(ctx, "samples_1m", id, fromMS, toMS, minuteMS, m1MaxPoints)
		default:
			pts, err = s.aggPoints(ctx, "samples_1h", id, fromMS, toMS, hourMS, h1MaxPoints)
		}
		if err != nil {
			return err
		}
		out[i].Points = pts
	}
	return nil
}

func (s *Store) rawPoints(ctx context.Context, seriesID, fromMS, toMS int64) ([]Point, error) {
	rows, err := s.r.QueryContext(ctx,
		`SELECT ts, value FROM samples_raw WHERE series_id = ? AND ts >= ? AND ts <= ? ORDER BY ts`, seriesID, fromMS, toMS)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Point{}
	for rows.Next() {
		var p Point
		if err := rows.Scan(&p.TS, &p.Avg); err != nil {
			return nil, err
		}
		p.Max = p.Avg
		out = append(out, p)
	}
	return out, rows.Err()
}

type aggRow struct {
	ts       int64
	avg, max float64
	n        int64
}

// aggPoints reads one of the downsampled tables. table is a constant chosen
// by QueryRange, never user input.
func (s *Store) aggPoints(ctx context.Context, table string, seriesID, fromMS, toMS, stepMS int64, maxPoints int) ([]Point, error) {
	lower := fromMS - fromMS%stepMS
	rows, err := s.r.QueryContext(ctx,
		`SELECT ts, avg, max, n FROM `+table+` WHERE series_id = ? AND ts >= ? AND ts <= ? ORDER BY ts`, seriesID, lower, toMS)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var raw []aggRow
	for rows.Next() {
		var r aggRow
		if err := rows.Scan(&r.ts, &r.avg, &r.max, &r.n); err != nil {
			return nil, err
		}
		raw = append(raw, r)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return rebucket(raw, stepMS, maxPoints), nil
}

// rebucket merges neighbouring buckets until at most maxPoints remain. The
// merged average is weighted by the sample count of each bucket.
func rebucket(rows []aggRow, stepMS int64, maxPoints int) []Point {
	out := make([]Point, 0, min(len(rows), maxPoints))
	if len(rows) <= maxPoints {
		for _, r := range rows {
			out = append(out, Point{TS: r.ts, Avg: r.avg, Max: r.max})
		}
		return out
	}
	first, last := rows[0].ts, rows[len(rows)-1].ts
	// Buckets sit on an epoch-aligned grid so they do not shift as the window
	// slides. Pick the smallest k whose grid touches at most maxPoints buckets.
	steps := (last-first)/stepMS + 1
	k := (steps + int64(maxPoints) - 1) / int64(maxPoints)
	for ; (last/(k*stepMS) - first/(k*stepMS) + 1) > int64(maxPoints); k++ {
	}
	width := k * stepMS

	cur := int64(-1)
	var sum, mx float64
	var n int64
	emit := func() {
		if n > 0 {
			out = append(out, Point{TS: cur * width, Avg: sum / float64(n), Max: mx})
		}
	}
	for _, r := range rows {
		idx := r.ts / width
		if idx != cur {
			emit()
			cur, sum, n, mx = idx, 0, 0, r.max
		}
		sum += r.avg * float64(r.n)
		n += r.n
		if r.max > mx {
			mx = r.max
		}
	}
	emit()
	return out
}
