package alert

import (
	"context"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/tsix2019/omniviewplus/hub/notify"
	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/clock"
)

// escalationSender is the part of *notify.Dispatcher the escalator uses.
type escalationSender interface {
	Send(channelIDs []int64, msg notify.Message)
}

// escalator sends one "escalated" notification for alerts that keep firing
// unacknowledged for longer than their rule's escalate_after_sec. It works
// purely from the database, independent of the engine's in-memory state, so it
// behaves the same after a restart. The engine runs one pass per evaluation
// cycle (tick).
type escalator struct {
	st        *store.Store
	n         escalationSender
	clk       clock.Clock
	publicURL string

	// silenced reports whether notifications for the alert's device or probe
	// are currently silenced. nil means "never silenced". The engine answers
	// with silenced(silences, dev, probeID, now).
	// deviceID 0 means "alert without a device": device and group silences
	// cannot apply. probeID is 0 unless the alert is a probe alert.
	silenced func(ctx context.Context, deviceID, probeID int64) bool

	// badListLogged rate-limits the log of a rule whose escalation channel
	// list is corrupt: rule id -> when it was last logged.
	badListLogged map[int64]time.Time
}

// badListLogEvery is how often a rule with a corrupt escalation channel list
// is logged while one of its alerts waits for escalation.
const badListLogEvery = time.Hour

func newEscalator(st *store.Store, n escalationSender, clk clock.Clock, publicURL string) *escalator {
	return &escalator{st: st, n: n, clk: clk, publicURL: publicURL, badListLogged: map[int64]time.Time{}}
}

// tick performs one escalation pass.
func (x *escalator) tick(ctx context.Context) error {
	cands, err := x.st.ListEscalationCandidates(ctx)
	if err != nil || len(cands) == 0 {
		return err
	}
	rules, err := x.st.ListEscalationRules(ctx)
	if err != nil {
		return err
	}
	now := x.clk.Now()
	for _, c := range cands {
		r, ok := escalationRuleFor(c, rules)
		if !ok || r.AfterSec <= 0 {
			continue
		}
		if now.UnixMilli()-c.FiredAt < r.AfterSec*1000 {
			continue
		}
		if r.BadChannelIDs {
			// Fail closed: the empty list would reach every channel.
			x.logBadList(r.ID, now)
			continue
		}
		// DeviceID is 0 for an alert without a device; then only a global
		// silence or one for the alert's probe can be in effect.
		if x.silenced != nil && x.silenced(ctx, c.DeviceID, candidateProbeID(c)) {
			continue // not marked: escalates once the silence ends, if still firing
		}
		// Database first: only a row we actually updated is notified, so an alert
		// is escalated at most once even across restarts.
		marked, err := x.st.MarkAlertEscalated(ctx, c.Ref(), now.UnixMilli())
		if err != nil {
			return err
		}
		if marked {
			x.n.Send(r.ChannelIDs, x.message(c, now))
		}
	}
	return nil
}

// logBadList logs a rule with a corrupt escalation channel list, at most once
// per badListLogEvery per rule.
func (x *escalator) logBadList(ruleID int64, now time.Time) {
	if last, ok := x.badListLogged[ruleID]; ok && now.Sub(last) < badListLogEvery {
		return
	}
	x.badListLogged[ruleID] = now
	slog.Error("alert: rule has a corrupt escalate_channel_ids, not escalating its alerts", "rule", ruleID)
}

// escalationRuleFor finds the rule that governs an alert. An alert with a
// rule id uses that rule (none if it was disabled or deleted). Only probe
// alerts are fired without a rule id; for them it picks the rule the engine
// fired them with, by the engine's own rules: of the enabled rules of the
// same kind, each at the most specific scope level of its (kind, metric)
// (scopeSpecificity, as effectiveRules), the one with the lowest threshold,
// and of equal thresholds the lowest id (stricter in eval.go). An alert without a
// device is resolved against the engine's stand-in for the hub: ID 0 and no
// group.
func escalationRuleFor(c store.EscalationCandidate, rules []store.EscalationRule) (store.EscalationRule, bool) {
	if c.RuleID != 0 {
		for _, r := range rules {
			if r.ID == c.RuleID {
				return r, true
			}
		}
		return store.EscalationRule{}, false
	}
	dev := &store.Device{ID: c.DeviceID, Group: c.DeviceGroup}
	top := map[string]int{} // most specific level per metric, as effectiveRules
	for _, r := range rules {
		if r.Kind != c.Kind {
			continue
		}
		if s := scopeSpecificity(r.ScopeType, r.ScopeValue, dev); s > top[r.Metric] {
			top[r.Metric] = s
		}
	}
	var best store.EscalationRule
	found := false
	for _, r := range rules { // ordered by id, so ties keep the lowest id
		if r.Kind != c.Kind {
			continue
		}
		if s := scopeSpecificity(r.ScopeType, r.ScopeValue, dev); s == 0 || s != top[r.Metric] {
			continue
		}
		if !found || r.Threshold < best.Threshold {
			best, found = r, true
		}
	}
	return best, found
}

// candidateProbeID returns the probe a probe alert belongs to, or 0 for any
// other alert. Probe alerts carry the dedup key "probe:<probe id>" (phase 1);
// a suffix after the id, if a later plan adds one, is ignored.
func candidateProbeID(c store.EscalationCandidate) int64 {
	rest, ok := strings.CutPrefix(c.Key, "probe:")
	if c.Kind != "probe" || !ok {
		return 0
	}
	if i := strings.IndexByte(rest, ':'); i >= 0 {
		rest = rest[:i]
	}
	id, err := strconv.ParseInt(rest, 10, 64)
	if err != nil || id < 0 {
		return 0
	}
	return id
}

// message builds the escalation notification. An alert without a device (a
// probe the hub runs itself) names the "hub" and links to the probes page,
// like the engine's own messages for it.
func (x *escalator) message(c store.EscalationCandidate, now time.Time) notify.Message {
	firing := time.Duration(now.UnixMilli()-c.FiredAt) * time.Millisecond
	body := fmt.Sprintf("Firing for %s and not acknowledged.", firing.Round(time.Second))
	if c.Detail != "" {
		body = c.Detail + "\n" + body
	}
	device, page := c.DeviceName, "/alerts"
	if c.DeviceID == 0 {
		device, page = hubDeviceName, "/probes"
	}
	link := ""
	if x.publicURL != "" {
		link = strings.TrimRight(x.publicURL, "/") + page
	}
	return notify.Message{
		Event: notify.EventEscalated, Severity: c.Severity, Title: c.Title,
		Body: body, Device: device, URL: link, At: now, AlertID: c.AlertID,
	}
}
