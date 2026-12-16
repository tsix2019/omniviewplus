package store

import (
	"context"
	"database/sql"
	"encoding/json"
)

// EscalationCandidate is a firing alert that is neither acknowledged nor escalated yet.
type EscalationCandidate struct {
	AlertID     int64
	RuleID      int64  // 0 when the alert row has no rule_id
	DeviceID    int64  // 0 when the alert has no device (alerts.device_id IS NULL)
	DeviceName  string // "" when there is no device
	DeviceGroup string // "" when there is no device or the device has no group
	Key         string // dedup key of the alert; "probe:<probe id>" for probe alerts
	Kind        string // offline | metric | probe | anomaly
	Severity    string
	Title       string
	Detail      string
	FiredAt     int64 // Unix ms
}

// Ref returns the reference of the candidate's row (see AlertRef).
func (c EscalationCandidate) Ref() AlertRef {
	return AlertRef{ID: c.AlertID, Key: c.Key, FiredAt: c.FiredAt}
}

// EscalationRule is the part of an enabled alert rule the escalator needs.
type EscalationRule struct {
	ID         int64
	ScopeType  string
	ScopeValue string
	Kind       string
	Metric     string
	Threshold  float64 // picks one probe rule of several, as the engine does
	AfterSec   int64   // escalate_after_sec; 0 = never escalate
	ChannelIDs []int64 // escalate_channel_ids; never nil
	// BadChannelIDs is set when escalate_channel_ids cannot be decoded.
	// ChannelIDs is then empty, which would mean "every channel": a rule
	// with this flag must not escalate.
	BadChannelIDs bool
}

// ListEscalationCandidates returns firing, unacknowledged, not yet escalated alerts ordered by id.
func (s *Store) ListEscalationCandidates(ctx context.Context) ([]EscalationCandidate, error) {
	rows, err := s.Reader().QueryContext(ctx, `
		SELECT a.id, COALESCE(a.rule_id, 0), COALESCE(a.device_id, 0), COALESCE(d.name, ''), COALESCE(d.grp, ''),
		       a."key", a.kind, a.severity, a.title, a.detail, a.fired_at
		FROM alerts a LEFT JOIN devices d ON d.id = a.device_id
		WHERE a.resolved_at IS NULL AND a.acked_at IS NULL AND a.escalated_at IS NULL
		ORDER BY a.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []EscalationCandidate
	for rows.Next() {
		var c EscalationCandidate
		if err := rows.Scan(&c.AlertID, &c.RuleID, &c.DeviceID, &c.DeviceName, &c.DeviceGroup,
			&c.Key, &c.Kind, &c.Severity, &c.Title, &c.Detail, &c.FiredAt); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// ListEscalationRules returns every enabled rule ordered by id.
func (s *Store) ListEscalationRules(ctx context.Context) ([]EscalationRule, error) {
	rows, err := s.Reader().QueryContext(ctx, `
		SELECT id, scope_type, scope_value, kind, metric, threshold, escalate_after_sec, escalate_channel_ids
		FROM alert_rules WHERE enabled = 1 ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []EscalationRule
	for rows.Next() {
		var r EscalationRule
		var ids string
		if err := rows.Scan(&r.ID, &r.ScopeType, &r.ScopeValue, &r.Kind, &r.Metric, &r.Threshold, &r.AfterSec, &ids); err != nil {
			return nil, err
		}
		// A corrupt list is flagged, not read as empty (= every channel),
		// and does not fail the other rules. "null" reads as empty, as in
		// scanAlertRule.
		if err := json.Unmarshal([]byte(ids), &r.ChannelIDs); err != nil {
			r.ChannelIDs, r.BadChannelIDs = nil, true
		}
		if r.ChannelIDs == nil {
			r.ChannelIDs = []int64{}
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// MarkAlertEscalated sets escalated_at unless the alert was resolved, acknowledged
// or escalated in the meantime, or its row is gone (even when the id was
// reused, see AlertRef); it reports whether the row was updated.
func (s *Store) MarkAlertEscalated(ctx context.Context, ref AlertRef, atMS int64) (bool, error) {
	var marked bool
	err := s.Write(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `UPDATE alerts SET escalated_at = ?
			WHERE id = ? AND "key" = ? AND fired_at = ?
			AND escalated_at IS NULL AND resolved_at IS NULL AND acked_at IS NULL`, atMS, ref.ID, ref.Key, ref.FiredAt)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		marked = n == 1
		return err
	})
	return marked, err
}
