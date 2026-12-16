package store

import (
	"context"
	"database/sql"
	"sort"

	"github.com/tsix2019/omniviewplus/proto/capability"
	pmetrics "github.com/tsix2019/omniviewplus/proto/metrics"
)

// Per-client router traffic is private (phase 5 spec, section 6). The
// generic readers deny it by default:
//
//   - LatestValue, LatestLabels, LatestByDevice (latest values),
//   - QueryRange, QueryRangePage, CountSeries (history; genericMetrics),
//   - LatestAll and PromSnapshot (Prometheus export; latestAll),
//   - HourlyAvgAt and MinuteAvgs (anomaly baselines),
//   - GetSnapshot (the "clients" snapshot), GetInventory and MCPInventory
//     (kind allowlists).
//
// The deny keys on the client. metric prefix (metrics.IsClient) and the
// clients snapshot kind, never on the kind of device: ingest only checks the
// syntax of names, so any agent can send client.* samples.
//
// Only the methods in this file return per-client data, and only package
// hub/clients, which serves operators and above, may call them. A guard test
// in hub/clients enforces that.

// ClientLatest returns the newest value of every client.* series of a
// device from memory, sorted by label (MAC) and then metric.
func (s *Store) ClientLatest(deviceID int64) []Latest {
	s.b.cmu.RLock()
	var out []Latest
	for k, e := range s.b.cache[deviceID] {
		if pmetrics.IsClient(k.metric) && e.ts != 0 {
			out = append(out, Latest{Metric: k.metric, Label: k.label, TS: e.ts, Value: e.value})
		}
	}
	s.b.cmu.RUnlock()
	sort.Slice(out, func(i, j int) bool {
		if out[i].Label != out[j].Label {
			return out[i].Label < out[j].Label
		}
		return out[i].Metric < out[j].Metric
	})
	return out
}

// ClientRange returns the receive and send rate history (client.rx_bps and
// client.tx_bps) of one client, label being its MAC.
func (s *Store) ClientRange(ctx context.Context, deviceID int64, label string, fromMS, toMS int64) ([]SeriesData, error) {
	return s.queryRange(ctx, []int64{deviceID}, []string{pmetrics.ClientRxBPS, pmetrics.ClientTxBPS}, &label, fromMS, toMS)
}

// ClientSnapshot returns the newest clients snapshot of a device and when it
// was stored (Unix ms); ErrNotFound when there is none.
func (s *Store) ClientSnapshot(ctx context.Context, deviceID int64) ([]byte, int64, error) {
	return s.snapshotRow(ctx, deviceID, capability.KindClients)
}

type clientSeriesRow struct {
	id, dev int64
	key     seriesKey
}

// DeleteClientDataBefore applies the separate retention of per-client data:
// it deletes client samples older than cutoffMS from all three sample tables
// and then the client series (with their MAC labels) that were not updated
// since cutoffMS, and the stored clients snapshots not updated since cutoffMS, at most batch rows (or series) per transaction. It returns
// the number of sample rows deleted directly. Other metrics are untouched:
// they keep the general retention (DeleteSamplesBefore).
func (s *Store) DeleteClientDataBefore(ctx context.Context, cutoffMS int64, batch int) (int64, error) {
	if batch <= 0 {
		batch = 1000
	}
	ids, err := s.queryIDs(ctx, `SELECT id FROM series WHERE substr(metric, 1, 7) = 'client.' ORDER BY id`)
	if err != nil {
		return 0, err
	}
	var total int64
	for _, table := range []string{"samples_raw", "samples_1m", "samples_1h"} {
		n, err := s.deleteRowsOf(ctx, table, "series_id", ids, cutoffMS, batch)
		total += n
		if err != nil {
			return total, err
		}
	}

	// The stored clients snapshot (one row per device) follows the same
	// retention: a router that stopped reporting clients keeps no stale list.
	if err := s.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `DELETE FROM device_inventory WHERE kind = ? AND updated_at < ?`,
			capability.KindClients, cutoffMS)
		return err
	}); err != nil {
		return total, err
	}

	stale, err := s.staleClientSeries(ctx, cutoffMS)
	if err != nil {
		return total, err
	}
	for start := 0; start < len(stale); start += batch {
		part := stale[start:min(start+batch, len(stale))]
		var gone []clientSeriesRow
		// The series_delete_samples trigger removes whatever samples remain.
		// last_ts is checked again: a series updated since the read stays.
		err := s.writeThen(ctx, func(tx *sql.Tx) error {
			gone = gone[:0]
			for _, r := range part {
				res, err := tx.ExecContext(ctx, `DELETE FROM series WHERE id = ? AND last_ts < ?`, r.id, cutoffMS)
				if err != nil {
					return err
				}
				if n, err := res.RowsAffected(); err != nil {
					return err
				} else if n > 0 {
					gone = append(gone, r)
				}
			}
			return nil
		}, func() {
			s.b.cmu.Lock()
			for _, r := range gone {
				if e := s.b.cache[r.dev][r.key]; e != nil && e.id == r.id {
					delete(s.b.cache[r.dev], r.key)
				}
			}
			s.b.cmu.Unlock()
		})
		if err != nil {
			return total, err
		}
	}
	return total, nil
}

func (s *Store) staleClientSeries(ctx context.Context, cutoffMS int64) ([]clientSeriesRow, error) {
	rows, err := s.r.QueryContext(ctx,
		`SELECT id, device_id, metric, label FROM series
		 WHERE substr(metric, 1, 7) = 'client.' AND last_ts < ? ORDER BY id`, cutoffMS)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []clientSeriesRow
	for rows.Next() {
		var r clientSeriesRow
		if err := rows.Scan(&r.id, &r.dev, &r.key.metric, &r.key.label); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
