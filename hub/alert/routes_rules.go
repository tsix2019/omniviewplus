package alert

import (
	"context"
	"errors"
	"math"
	"net/http"
	"strconv"
	"strings"

	"github.com/tsix2019/omniviewplus/hub/api"
	"github.com/tsix2019/omniviewplus/hub/display"
	"github.com/tsix2019/omniviewplus/hub/notify"
	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/proto/metrics"
	"github.com/tsix2019/omniviewplus/proto/validate"
)

type ruleJSON struct {
	ID               int64    `json:"id"`
	Name             string   `json:"name"`
	ScopeType        string   `json:"scope_type"`
	ScopeValue       string   `json:"scope_value"`
	Kind             string   `json:"kind"`
	Metric           string   `json:"metric"`
	Label            string   `json:"label"`
	Op               string   `json:"op"`
	Threshold        float64  `json:"threshold"`
	RecoverThreshold *float64 `json:"recover_threshold"`
	DurationSec      int      `json:"duration_sec"`
	DirectionBoth    bool     `json:"direction_both"` // anomaly rules only; false for other kinds
	Severity         string   `json:"severity"`
	RepeatSec        int      `json:"repeat_sec"`
	ChannelIDs       []int64  `json:"channel_ids"`
	Enabled          bool     `json:"enabled"`
	CreatedAt        int64    `json:"created_at"`

	EscalateAfterSec   int64   `json:"escalate_after_sec"`
	EscalateChannelIDs []int64 `json:"escalate_channel_ids"` // never null
}

// ruleInput is the body of POST and PUT. Pointers mark fields whose default is
// not the zero value, and threshold, which is required. The escalation fields
// are pointers because an omitted one keeps the stored value on PUT (older
// clients do not send them); on POST it defaults to 0 / [].
type ruleInput struct {
	Name             string   `json:"name"`
	ScopeType        string   `json:"scope_type"`
	ScopeValue       string   `json:"scope_value"`
	Kind             string   `json:"kind"`
	Metric           string   `json:"metric"`
	Label            string   `json:"label"`
	Op               string   `json:"op"`
	Threshold        *float64 `json:"threshold"`
	RecoverThreshold *float64 `json:"recover_threshold"`
	DurationSec      int      `json:"duration_sec"`
	DirectionBoth    bool     `json:"direction_both"` // anomaly rules only; ignored for other kinds
	Severity         string   `json:"severity"`
	RepeatSec        *int     `json:"repeat_sec"`
	ChannelIDs       []int64  `json:"channel_ids"`
	Enabled          *bool    `json:"enabled"`

	EscalateAfterSec   *int64   `json:"escalate_after_sec"`
	EscalateChannelIDs *[]int64 `json:"escalate_channel_ids"`
}

func toRuleJSON(r *store.AlertRule) ruleJSON {
	ids := r.ChannelIDs
	if ids == nil {
		ids = []int64{}
	}
	escIDs := r.EscalateChannelIDs
	if escIDs == nil {
		escIDs = []int64{}
	}
	return ruleJSON{
		ID: r.ID, Name: r.Name, ScopeType: r.ScopeType, ScopeValue: r.ScopeValue, Kind: r.Kind, Metric: r.Metric,
		Label: r.Label, Op: r.Op, Threshold: r.Threshold, RecoverThreshold: r.RecoverThreshold, DurationSec: r.DurationSec,
		DirectionBoth: r.DirectionBoth, Severity: r.Severity, RepeatSec: r.RepeatSec, ChannelIDs: ids, Enabled: r.Enabled, CreatedAt: r.CreatedAt,
		EscalateAfterSec: r.EscalateAfterSec, EscalateChannelIDs: escIDs,
	}
}

// cleanName is a rule or channel name as stored and shown (see CleanName).
func cleanName(s string) string { return CleanName(s) }

// CleanName is a rule, channel or report name as stored and shown: without
// control or bidi characters, trimmed. The callers' byte limits apply
// afterwards; the rune cap here only bounds the work on an oversized input,
// which the limit then refuses.
func CleanName(s string) string { return strings.TrimSpace(display.Clean(s, 1024)) }

// finite reports whether f is neither NaN nor an infinity. JSON cannot carry
// those values; the check guards every comparison below anyway.
func finite(f float64) bool { return !math.IsNaN(f) && !math.IsInf(f, 0) }

// buildRule validates the input and returns the rule to store. prev is the
// stored rule on PUT (nil on POST): an omitted escalation field keeps its value.
func (e *Engine) buildRule(ctx context.Context, in *ruleInput, prev *store.AlertRule) (store.AlertRule, error) {
	r := store.AlertRule{
		Name: cleanName(in.Name), ScopeType: in.ScopeType, Kind: in.Kind, Metric: in.Metric, Label: in.Label,
		Op: in.Op, RecoverThreshold: in.RecoverThreshold, DurationSec: in.DurationSec,
		Severity: in.Severity, RepeatSec: 1800, Enabled: true,
	}
	if in.RepeatSec != nil {
		r.RepeatSec = *in.RepeatSec
	}
	if in.Enabled != nil {
		r.Enabled = *in.Enabled
	}
	if r.Op == "" {
		r.Op = ">"
	}
	if r.Severity == "" {
		r.Severity = "warning"
	}

	if in.Threshold == nil {
		return r, badRequest("threshold is required")
	}
	r.Threshold = *in.Threshold
	if r.Name == "" || len(r.Name) > 100 {
		return r, badRequest("name must be 1-100 bytes")
	}
	scopeValue, err := e.checkScope(ctx, in.ScopeType, in.ScopeValue)
	if err != nil {
		return r, err
	}
	r.ScopeValue = scopeValue
	if !finite(r.Threshold) {
		return r, badRequest("threshold must be a finite number")
	}

	if metrics.IsClient(r.Metric) {
		// Alerts are visible to viewers and go out to channels. Checked
		// before the kind switch, so it covers anomaly rules too.
		return r, badRequest("client traffic metrics cannot be used in alert rules")
	}
	switch r.Kind {
	case "metric":
		if !validate.MetricName(r.Metric) {
			return r, badRequest("metric is not a valid metric name")
		}
		if len(r.Label) > 128 {
			return r, badRequest("label must be at most 128 bytes")
		}
		if r.Op != ">" && r.Op != "<" {
			return r, badRequest("op must be > or <")
		}
		if rt := r.RecoverThreshold; rt != nil {
			if !finite(*rt) {
				return r, badRequest("recover_threshold must be a finite number")
			}
			if (r.Op == ">" && *rt > r.Threshold) || (r.Op == "<" && *rt < r.Threshold) {
				return r, badRequest("recover_threshold must lie on the recovery side of threshold")
			}
		}
	case "offline":
		if r.Threshold < 1 {
			return r, badRequest("threshold must be at least 1 second for offline rules")
		}
		r.Metric, r.Label, r.Op, r.RecoverThreshold = "", "*", ">", nil
	case "probe":
		if r.Threshold < 1 || r.Threshold > 100 || r.Threshold != math.Trunc(r.Threshold) {
			return r, badRequest("threshold must be an integer between 1 and 100 for probe rules")
		}
		r.Metric, r.Label, r.Op, r.RecoverThreshold = "", "*", ">", nil
	case "anomaly":
		// Only this kind stores direction_both; every other rule keeps false.
		r.DirectionBoth = in.DirectionBoth
		if err := normalizeAnomaly(&r); err != nil {
			return r, badRequest("%s", err.Error())
		}
	default:
		return r, badRequest("kind must be offline, metric, probe or anomaly")
	}
	if r.DurationSec < 0 || r.DurationSec > 86400 {
		return r, badRequest("duration_sec must be between 0 and 86400")
	}
	if r.RepeatSec < 0 || r.RepeatSec > 604800 {
		return r, badRequest("repeat_sec must be between 0 and 604800")
	}
	if !notify.ValidSeverity(r.Severity) {
		return r, badRequest("severity must be info, warning or critical")
	}

	esc := escalation{ChannelIDs: []int64{}}
	if prev != nil {
		esc = escalation{AfterSec: prev.EscalateAfterSec, ChannelIDs: prev.EscalateChannelIDs}
	}
	if in.EscalateAfterSec != nil {
		esc.AfterSec = *in.EscalateAfterSec
	}
	if in.EscalateChannelIDs != nil {
		esc.ChannelIDs = *in.EscalateChannelIDs
	}
	esc, err = normalizeEscalation(esc.AfterSec, esc.ChannelIDs)
	if err != nil {
		return r, badRequest("%s", err.Error())
	}
	r.EscalateAfterSec, r.EscalateChannelIDs = esc.AfterSec, esc.ChannelIDs

	// Channel ids sent in this request must exist. Stored escalation ids kept
	// by an omitted field are not checked again: deleting a channel removes
	// it from every list (store.DeleteChannel).
	var escSent []int64
	if in.EscalateChannelIDs != nil {
		escSent = esc.ChannelIDs
	}
	if len(in.ChannelIDs) > 0 || len(escSent) > 0 {
		channels, err := e.st.ListChannels(ctx)
		if err != nil {
			return r, err
		}
		known := make(map[int64]bool, len(channels))
		for _, c := range channels {
			known[c.ID] = true
		}
		seen := map[int64]bool{}
		for _, id := range in.ChannelIDs {
			if !known[id] {
				return r, badRequest("channel %d does not exist", id)
			}
			if !seen[id] {
				seen[id] = true
				r.ChannelIDs = append(r.ChannelIDs, id)
			}
		}
		for _, id := range escSent {
			if !known[id] {
				return r, badRequest("escalation channel %d does not exist", id)
			}
		}
	}
	return r, nil
}

func (e *Engine) listRules(w http.ResponseWriter, r *http.Request) error {
	rules, err := e.st.ListAlertRules(r.Context())
	if err != nil {
		return err
	}
	out := listJSON[ruleJSON]{Items: make([]ruleJSON, 0, len(rules))}
	for i := range rules {
		out.Items = append(out.Items, toRuleJSON(&rules[i]))
	}
	api.WriteJSON(w, http.StatusOK, out)
	return nil
}

func (e *Engine) createRule(s *api.Server) api.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		var in ruleInput
		if err := api.DecodeJSON(r, &in); err != nil {
			return err
		}
		rule, err := e.buildRule(r.Context(), &in, nil)
		if err != nil {
			return err
		}
		rule.CreatedAt = e.clk.Now().UnixMilli()
		id, err := e.st.CreateAlertRule(r.Context(), &rule)
		if err != nil {
			return err
		}
		rule.ID = id
		s.Audit(r, "rule.create", strconv.FormatInt(id, 10), map[string]any{"name": rule.Name})
		api.WriteJSON(w, http.StatusCreated, toRuleJSON(&rule))
		return nil
	}
}

func (e *Engine) updateRule(s *api.Server) api.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		id, err := pathID(r)
		if err != nil {
			return err
		}
		var in ruleInput
		if err := api.DecodeJSON(r, &in); err != nil {
			return err
		}
		old, err := e.st.GetAlertRule(r.Context(), id)
		if errors.Is(err, store.ErrNotFound) {
			return notFound("rule")
		} else if err != nil {
			return err
		}
		rule, err := e.buildRule(r.Context(), &in, old)
		if err != nil {
			return err
		}
		rule.ID, rule.CreatedAt = id, old.CreatedAt
		if err := e.st.UpdateAlertRule(r.Context(), &rule); errors.Is(err, store.ErrNotFound) {
			return notFound("rule")
		} else if err != nil {
			return err
		}
		s.Audit(r, "rule.update", strconv.FormatInt(id, 10), map[string]any{"name": rule.Name})
		api.WriteJSON(w, http.StatusOK, toRuleJSON(&rule))
		return nil
	}
}

func (e *Engine) deleteRule(s *api.Server) api.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) error {
		id, err := pathID(r)
		if err != nil {
			return err
		}
		old, err := e.st.GetAlertRule(r.Context(), id)
		if errors.Is(err, store.ErrNotFound) {
			return notFound("rule")
		} else if err != nil {
			return err
		}
		if err := e.st.DeleteAlertRule(r.Context(), id); errors.Is(err, store.ErrNotFound) {
			return notFound("rule")
		} else if err != nil {
			return err
		}
		s.Audit(r, "rule.delete", strconv.FormatInt(id, 10), map[string]any{"name": old.Name})
		w.WriteHeader(http.StatusNoContent)
		return nil
	}
}
