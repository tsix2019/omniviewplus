package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
)

// ProbeStep is one step of a multistep probe. Headers and Body are stored as
// given (agents need them in clear); the REST layer masks them for viewers
// and read-only tokens (decision D10, plan p2-02 Task 17).
type ProbeStep struct {
	Method       string            `json:"method,omitempty"`
	URL          string            `json:"url"`
	Headers      map[string]string `json:"headers,omitempty"`
	Body         string            `json:"body,omitempty"`
	ExpectStatus int               `json:"expect_status,omitempty"`
	Expect       string            `json:"expect,omitempty"`
	JSONPath     string            `json:"json_path,omitempty"`
	JSONExpect   string            `json:"json_expect,omitempty"`
	Extract      map[string]string `json:"extract,omitempty"`
}

// ProbeParams is the JSON document stored in probes.params: everything a
// probe kind needs beyond the phase-1 columns.
type ProbeParams struct {
	JSONPath   string      `json:"json_path,omitempty"`
	JSONExpect string      `json:"json_expect,omitempty"`
	Steps      []ProbeStep `json:"steps,omitempty"`
	MinDays    int         `json:"min_days,omitempty"`
	Count      int         `json:"count,omitempty"`
	DNSType    string      `json:"dns_type,omitempty"`
	DNSServer  string      `json:"dns_server,omitempty"`
	GraceSec   int         `json:"grace_sec,omitempty"`
}

// Spec returns the wire form of the probe definition.
func (p *Probe) Spec() *ovpv1.ProbeSpec {
	sp := &ovpv1.ProbeSpec{
		Id: p.ID, Kind: p.Kind, Target: p.Target,
		IntervalSec: uint32(p.IntervalSec), TimeoutSec: uint32(p.TimeoutSec),
		Expect: p.Expect, ExpectStatus: uint32(p.ExpectStatus),
		JsonPath: p.Params.JSONPath, JsonExpect: p.Params.JSONExpect,
		MinDays: uint32(p.Params.MinDays), Count: uint32(p.Params.Count),
		DnsType: p.Params.DNSType, DnsServer: p.Params.DNSServer,
	}
	for _, st := range p.Params.Steps {
		sp.Steps = append(sp.Steps, &ovpv1.HttpStep{
			Method: st.Method, Url: st.URL, Headers: st.Headers, Body: st.Body,
			ExpectStatus: uint32(st.ExpectStatus), Expect: st.Expect,
			JsonPath: st.JSONPath, JsonExpect: st.JSONExpect, Extract: st.Extract,
		})
	}
	return sp
}

const probeSelect = `SELECT id, COALESCE(device_id, 0), name, kind, target, interval_sec, timeout_sec, expect,
	expect_status, severity, enabled, last_ok, last_checked_at, runner, params, last_value, created_at FROM probes`

func scanProbe(sc interface{ Scan(dest ...any) error }) (Probe, error) {
	var (
		p         Probe
		lastOK    sql.NullBool
		lastValue sql.NullFloat64
		params    string
	)
	if err := sc.Scan(&p.ID, &p.DeviceID, &p.Name, &p.Kind, &p.Target, &p.IntervalSec, &p.TimeoutSec, &p.Expect,
		&p.ExpectStatus, &p.Severity, &p.Enabled, &lastOK, &p.LastCheckedAt, &p.Runner, &params, &lastValue, &p.CreatedAt); err != nil {
		return p, err
	}
	if lastOK.Valid {
		v := lastOK.Bool
		p.LastOK = &v
	}
	if lastValue.Valid {
		v := lastValue.Float64
		p.LastValue = &v
	}
	if params != "" {
		if err := json.Unmarshal([]byte(params), &p.Params); err != nil {
			return p, fmt.Errorf("store: probe %d has invalid params: %w", p.ID, err)
		}
	}
	return p, nil
}

func (s *Store) queryProbes(ctx context.Context, tail string, args ...any) ([]Probe, error) {
	rows, err := s.r.QueryContext(ctx, probeSelect+tail, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Probe
	for rows.Next() {
		p, err := scanProbe(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *Store) queryProbe(ctx context.Context, tail string, args ...any) (*Probe, error) {
	p, err := scanProbe(s.r.QueryRowContext(ctx, probeSelect+tail, args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &p, nil
}

// ListHubProbes returns the probes the hub runs itself, by id.
func (s *Store) ListHubProbes(ctx context.Context) ([]Probe, error) {
	return s.queryProbes(ctx, ` WHERE runner = 'hub' ORDER BY id`)
}

// ProbeByID returns one probe, or ErrNotFound.
func (s *Store) ProbeByID(ctx context.Context, id int64) (*Probe, error) {
	return s.queryProbe(ctx, ` WHERE id = ?`, id)
}

// ProbeByPushTokenHash returns the push probe with this token hash, or ErrNotFound.
func (s *Store) ProbeByPushTokenHash(ctx context.Context, hash string) (*Probe, error) {
	if hash == "" {
		return nil, ErrNotFound
	}
	return s.queryProbe(ctx, ` WHERE push_token_hash = ?`, hash)
}

// AddProbe inserts p and returns its id. DeviceID 0 makes it a hub probe.
// pushTokenHash is stored for push probes, which are hub probes; for every
// other probe it must be "" (an error otherwise).
func (s *Store) AddProbe(ctx context.Context, p *Probe, pushTokenHash string) (int64, error) {
	if pushTokenHash != "" && (p.Kind != "push" || p.DeviceID != 0) {
		return 0, errors.New("store: a push token hash belongs to a hub push probe only")
	}
	params, err := json.Marshal(p.Params)
	if err != nil {
		return 0, err
	}
	runner, device := "agent", any(p.DeviceID)
	if p.DeviceID == 0 {
		runner, device = "hub", nil
	}
	var token any
	if pushTokenHash != "" {
		token = pushTokenHash
	}
	created := p.CreatedAt
	if created == 0 {
		created = s.nowMS()
	}
	var id int64
	err = s.Write(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `INSERT INTO probes(device_id, name, kind, target, interval_sec, timeout_sec,
			expect, expect_status, severity, enabled, created_at, runner, params, push_token_hash)
			VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			device, p.Name, p.Kind, p.Target, p.IntervalSec, p.TimeoutSec,
			p.Expect, p.ExpectStatus, p.Severity, p.Enabled, created, runner, string(params), token)
		if err != nil {
			return err
		}
		id, err = res.LastInsertId()
		return err
	})
	return id, err
}

// ReplaceProbe updates the editable columns of probe p.ID. Kind, device and
// runner never change. The last result (last_ok, last_checked_at,
// last_value) is reset because it belonged to the previous definition. It
// replaced the phase-1 UpdateProbe, which could rewrite the kind.
func (s *Store) ReplaceProbe(ctx context.Context, p *Probe) error {
	params, err := json.Marshal(p.Params)
	if err != nil {
		return err
	}
	return s.Write(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `UPDATE probes SET name = ?, target = ?, interval_sec = ?, timeout_sec = ?,
			expect = ?, expect_status = ?, severity = ?, enabled = ?, params = ?,
			last_ok = NULL, last_checked_at = 0, last_value = NULL WHERE id = ?`,
			p.Name, p.Target, p.IntervalSec, p.TimeoutSec, p.Expect, p.ExpectStatus, p.Severity, p.Enabled,
			string(params), p.ID)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotFound
		}
		return nil
	})
}

func probeValue(r *ovpv1.ProbeResult) sql.NullFloat64 {
	return sql.NullFloat64{Float64: r.GetValue(), Valid: r.GetHasValue()}
}

// RecordProbeResult writes one probe result synchronously, bypassing the
// batch buffer. deviceID is the reporter (0 for the hub); a result for a
// probe owned by someone else is silently ignored. While sample writes are
// paused by the disk guard the result is dropped.
func (s *Store) RecordProbeResult(ctx context.Context, deviceID int64, r *ovpv1.ProbeResult, tsMS int64) error {
	if s.SampleWritesPaused() {
		return nil
	}
	row := probeRow{
		deviceID: deviceID, probeID: r.GetProbeId(), ts: tsMS,
		ok: r.GetOk(), latencyMS: r.GetLatencyMs(), detail: r.GetDetail(), value: probeValue(r),
	}
	return s.Write(ctx, func(tx *sql.Tx) error {
		return commitProbes(tx, []probeRow{row})
	})
}
