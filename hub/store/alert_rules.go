package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
)

// AlertRule is one row of the alert_rules table.
type AlertRule struct {
	ID               int64
	Name             string
	ScopeType        string // global | group | device
	ScopeValue       string // "" | group name | device id as decimal string
	Kind             string // offline | metric | probe | anomaly
	Metric           string // empty unless Kind is "metric" or "anomaly"
	Label            string // "*" = every label separately
	Op               string // ">" | "<"
	Threshold        float64
	RecoverThreshold *float64 // nil = same as Threshold
	DurationSec      int
	Severity         string  // info | warning | critical
	RepeatSec        int     // 0 = never repeat
	ChannelIDs       []int64 // empty = all enabled channels; never nil when read back
	Enabled          bool
	CreatedAt        int64
	// EscalateAfterSec > 0 escalates an alert of this rule once when it keeps
	// firing unacknowledged that long; 0 = never.
	EscalateAfterSec int64
	// EscalateChannelIDs receive the escalation; empty = all enabled
	// channels; never nil when read back.
	EscalateChannelIDs []int64
	DirectionBoth      bool // kind "anomaly" only: report deviations above and below the baseline
}

const alertRuleCols = `id,name,scope_type,scope_value,kind,metric,label,op,threshold,recover_threshold,` +
	`duration_sec,severity,repeat_sec,channel_ids,enabled,created_at,escalate_after_sec,escalate_channel_ids,direction_both`

func channelIDsJSON(ids []int64) string {
	if len(ids) == 0 {
		return "[]"
	}
	b, _ := json.Marshal(ids)
	return string(b)
}

func scanAlertRule(sc interface{ Scan(dest ...any) error }) (AlertRule, error) {
	var r AlertRule
	var ids, escIDs string
	err := sc.Scan(&r.ID, &r.Name, &r.ScopeType, &r.ScopeValue, &r.Kind, &r.Metric, &r.Label, &r.Op, &r.Threshold,
		&r.RecoverThreshold, &r.DurationSec, &r.Severity, &r.RepeatSec, &ids, &r.Enabled, &r.CreatedAt,
		&r.EscalateAfterSec, &escIDs, &r.DirectionBoth)
	if err != nil {
		return r, err
	}
	// A corrupt channel list must not read back as empty: empty means "all channels".
	if err := json.Unmarshal([]byte(ids), &r.ChannelIDs); err != nil {
		return r, fmt.Errorf("alert rule %d: decode channel_ids: %w", r.ID, err)
	}
	if r.ChannelIDs == nil {
		r.ChannelIDs = []int64{}
	}
	if err := json.Unmarshal([]byte(escIDs), &r.EscalateChannelIDs); err != nil {
		return r, fmt.Errorf("alert rule %d: decode escalate_channel_ids: %w", r.ID, err)
	}
	if r.EscalateChannelIDs == nil {
		r.EscalateChannelIDs = []int64{}
	}
	return r, nil
}

func (s *Store) CreateAlertRule(ctx context.Context, r *AlertRule) (int64, error) {
	var id int64
	err := s.Write(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx,
			`INSERT INTO alert_rules(name,scope_type,scope_value,kind,metric,label,op,threshold,recover_threshold,
				duration_sec,severity,repeat_sec,channel_ids,enabled,created_at,escalate_after_sec,escalate_channel_ids,direction_both)
			 VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			r.Name, r.ScopeType, r.ScopeValue, r.Kind, r.Metric, r.Label, r.Op, r.Threshold, r.RecoverThreshold,
			r.DurationSec, r.Severity, r.RepeatSec, channelIDsJSON(r.ChannelIDs), r.Enabled, r.CreatedAt,
			r.EscalateAfterSec, channelIDsJSON(r.EscalateChannelIDs), r.DirectionBoth)
		if err != nil {
			return err
		}
		id, err = res.LastInsertId()
		return err
	})
	return id, err
}

// UpdateAlertRule overwrites every column except id and created_at.
func (s *Store) UpdateAlertRule(ctx context.Context, r *AlertRule) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx,
			`UPDATE alert_rules SET name=?,scope_type=?,scope_value=?,kind=?,metric=?,label=?,op=?,threshold=?,
				recover_threshold=?,duration_sec=?,severity=?,repeat_sec=?,channel_ids=?,enabled=?,
				escalate_after_sec=?,escalate_channel_ids=?,direction_both=? WHERE id=?`,
			r.Name, r.ScopeType, r.ScopeValue, r.Kind, r.Metric, r.Label, r.Op, r.Threshold, r.RecoverThreshold,
			r.DurationSec, r.Severity, r.RepeatSec, channelIDsJSON(r.ChannelIDs), r.Enabled,
			r.EscalateAfterSec, channelIDsJSON(r.EscalateChannelIDs), r.DirectionBoth, r.ID)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotFound
		}
		return nil
	})
}

// DeleteAlertRule deletes rule id and, in the same transaction, resolves its
// open alerts: those whose key starts with "rule:<id>:" (hub/alert's key of a
// metric rule). Otherwise a hub restarted before its sweep would load them
// as firing and hand them to a new rule that reuses the id. Offline alerts
// carry a rule_id too, but their key "offline:dev:<n>" is shared by every
// offline rule, so they are left to the engine.
func (s *Store) DeleteAlertRule(ctx context.Context, id int64) error {
	return s.Write(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `DELETE FROM alert_rules WHERE id=?`, id)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return ErrNotFound
		}
		// A range instead of LIKE: it uses alerts_key_fired and has no
		// wildcards. ';' is the character after ':', and the trailing ':'
		// keeps "rule:5:" from matching "rule:50:".
		prefix := fmt.Sprintf("rule:%d:", id)
		_, err = tx.ExecContext(ctx, `UPDATE alerts SET resolved_at=? WHERE resolved_at IS NULL AND "key" >= ? AND "key" < ?`,
			s.nowMS(), prefix, prefix[:len(prefix)-1]+";")
		return err
	})
}

func (s *Store) GetAlertRule(ctx context.Context, id int64) (*AlertRule, error) {
	r, err := scanAlertRule(s.Reader().QueryRowContext(ctx, `SELECT `+alertRuleCols+` FROM alert_rules WHERE id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &r, nil
}

// ListAlertRules returns every rule, enabled or not, ordered by id. The result is never nil.
func (s *Store) ListAlertRules(ctx context.Context) ([]AlertRule, error) {
	rows, err := s.Reader().QueryContext(ctx, `SELECT `+alertRuleCols+` FROM alert_rules ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AlertRule{}
	for rows.Next() {
		r, err := scanAlertRule(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
