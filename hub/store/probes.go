package store

import (
	"context"
	"database/sql"
	"math"

	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
)

type Probe struct {
	ID, DeviceID            int64
	Name, Kind, Target      string
	IntervalSec, TimeoutSec int
	Expect                  string
	ExpectStatus            int
	Severity                string
	Enabled                 bool
	LastOK                  *bool
	LastCheckedAt           int64
}

// ListProbes returns the probes of one device, or of all devices when deviceID is 0.
func (s *Store) ListProbes(ctx context.Context, deviceID int64) ([]Probe, error) {
	q := `SELECT id, device_id, name, kind, target, interval_sec, timeout_sec, expect, expect_status,
		severity, enabled, last_ok, last_checked_at FROM probes`
	var args []any
	if deviceID != 0 {
		q += ` WHERE device_id = ?`
		args = append(args, deviceID)
	}
	q += ` ORDER BY id`
	rows, err := s.r.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Probe
	for rows.Next() {
		var p Probe
		var lastOK sql.NullBool
		if err := rows.Scan(&p.ID, &p.DeviceID, &p.Name, &p.Kind, &p.Target, &p.IntervalSec, &p.TimeoutSec,
			&p.Expect, &p.ExpectStatus, &p.Severity, &p.Enabled, &lastOK, &p.LastCheckedAt); err != nil {
			return nil, err
		}
		if lastOK.Valid {
			v := lastOK.Bool
			p.LastOK = &v
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// maxProbeSpreadMS bounds how far apart two results of one report may be placed.
const maxProbeSpreadMS = 3_600_000

// probeTimes maps the results of one report to hub time: the newest result
// is placed at recvMS-ageMS and the others keep their distance to it. Only
// differences of the agent clock are used, never its absolute value.
func probeTimes(rs []*ovpv1.ProbeResult, recvMS int64, ageMS uint32) []int64 {
	base := recvMS - int64(ageMS)
	newest := int64(math.MinInt64)
	for _, r := range rs {
		if c := r.GetCheckedAtMs(); c > newest {
			newest = c
		}
	}
	out := make([]int64, len(rs))
	for i, r := range rs {
		off := int64(maxProbeSpreadMS)
		if d := newest - r.GetCheckedAtMs(); d >= 0 && d < maxProbeSpreadMS {
			off = d
		}
		out[i] = base - off
	}
	return out
}

// NormalizeProbeTimes rewrites CheckedAtMs of every result to hub time, the
// same value AppendProbeResults stores. Applying it twice changes nothing.
func NormalizeProbeTimes(rs []*ovpv1.ProbeResult, recvMS int64, ageMS uint32) {
	for i, ts := range probeTimes(rs, recvMS, ageMS) {
		rs[i].CheckedAtMs = ts
	}
}

// AppendProbeResults queues the probe results of one report for the next
// batch commit. Results for probes that do not belong to deviceID are
// discarded at commit time.
func (s *Store) AppendProbeResults(deviceID int64, rs []*ovpv1.ProbeResult, recvMS int64, ageMS uint32) {
	if len(rs) == 0 {
		return
	}
	ts := probeTimes(rs, recvMS, ageMS)
	rows := make([]probeRow, len(rs))
	for i, r := range rs {
		rows[i] = probeRow{
			deviceID: deviceID, probeID: r.GetProbeId(), ts: ts[i],
			ok: r.GetOk(), latencyMS: r.GetLatencyMs(), detail: r.GetDetail(),
		}
	}
	b := &s.b
	b.mu.Lock()
	if len(b.probes)+len(rows) > pendingMax {
		b.overflow += uint64(len(rows))
	} else {
		b.probes = append(b.probes, rows...)
	}
	b.mu.Unlock()
}
