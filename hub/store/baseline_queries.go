package store

import (
	"context"

	pmetrics "github.com/tsix2019/omniviewplus/proto/metrics"
)

// HourlyAvgAt returns the avg column of the samples_1h rows of one series
// whose ts is one of tss, ordered by ts ascending. Hours without a row are
// simply absent from the result; an unknown series yields an empty result,
// and so does a per-client series (the anomaly baseline never sees them).
func (s *Store) HourlyAvgAt(ctx context.Context, deviceID int64, metric, label string, tss []int64) ([]float64, error) {
	if len(tss) == 0 || pmetrics.IsClient(metric) {
		return nil, nil
	}
	args := make([]any, 0, len(tss)+3)
	args = append(args, deviceID, metric, label)
	for _, ts := range tss {
		args = append(args, ts)
	}
	return s.floatColumn(ctx, hourlyAvgAtSQL(len(tss)), args...)
}

func hourlyAvgAtSQL(n int) string {
	return `SELECT h.avg FROM series AS s JOIN samples_1h AS h ON h.series_id = s.id
		WHERE s.device_id = ? AND s.metric = ? AND s.label = ? AND h.ts IN (` + placeholders(n) + `) ORDER BY h.ts`
}

// MinuteAvgs returns the avg column of the samples_1m rows of one series with
// fromMS <= ts < toMS, ordered by ts ascending. A per-client series yields
// an empty result.
func (s *Store) MinuteAvgs(ctx context.Context, deviceID int64, metric, label string, fromMS, toMS int64) ([]float64, error) {
	if pmetrics.IsClient(metric) {
		return nil, nil
	}
	return s.floatColumn(ctx, `SELECT m.avg FROM series AS s JOIN samples_1m AS m ON m.series_id = s.id
		WHERE s.device_id = ? AND s.metric = ? AND s.label = ? AND m.ts >= ? AND m.ts < ? ORDER BY m.ts`,
		deviceID, metric, label, fromMS, toMS)
}

func (s *Store) floatColumn(ctx context.Context, query string, args ...any) ([]float64, error) {
	rows, err := s.r.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []float64
	for rows.Next() {
		var v float64
		if err := rows.Scan(&v); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}
