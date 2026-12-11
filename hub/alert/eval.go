package alert

import (
	"context"
	"fmt"
	"log/slog"
	"math"
	"sort"
	"strconv"
	"time"

	"github.com/tsix2019/omniviewplus/hub/store"
)

// evalOnce runs one evaluation cycle over every device and its effective rules.
func (e *Engine) evalOnce(ctx context.Context) error {
	nowMS := e.clk.Now().UnixMilli()
	devices, err := e.st.ListDevices(ctx)
	if err != nil {
		return err
	}
	rules, err := e.rules(ctx)
	if err != nil {
		return err
	}
	silences, err := e.st.ListSilences(ctx)
	if err != nil {
		return err
	}

	e.mu.Lock()
	defer e.mu.Unlock()
	for i := range devices {
		dev := &devices[i]
		sil := silenced(silences, dev, nowMS)
		eff := effectiveRules(rules, dev)
		for j := range eff {
			if eff[j].Kind == "metric" {
				e.evalMetric(ctx, nowMS, dev, &eff[j], sil)
			}
		}
	}
	return nil
}

// rules returns the current rule set. When it cannot be read it returns the
// last good set, so one corrupt row does not stop every alert; the error is
// logged at most once per rulesErrLogEvery. Without any good set it fails.
func (e *Engine) rules(ctx context.Context) ([]store.AlertRule, error) {
	rules, err := e.st.ListAlertRules(ctx)
	e.mu.Lock()
	defer e.mu.Unlock()
	if err == nil {
		e.lastRules = rules
		e.lastRulesErrLog = time.Time{} // a new failure is logged right away
		return rules, nil
	}
	if e.lastRules == nil {
		return nil, err
	}
	now := e.clk.Now()
	if e.lastRulesErrLog.IsZero() || now.Sub(e.lastRulesErrLog) >= rulesErrLogEvery {
		e.lastRulesErrLog = now
		slog.Error("alert: reading the rules failed, evaluating with the last good rule set", "err", err)
	}
	return e.lastRules, nil
}

// evalMetric evaluates one metric rule on one device, once per label.
func (e *Engine) evalMetric(ctx context.Context, nowMS int64, dev *store.Device, r *store.AlertRule, sil bool) {
	var series []store.Latest
	if r.Label == "*" {
		series = e.st.LatestLabels(dev.ID, r.Metric)
		sort.Slice(series, func(a, b int) bool { return series[a].Label < series[b].Label })
	} else if l, ok := e.st.LatestValue(dev.ID, r.Metric, r.Label); ok {
		series = []store.Latest{l}
	}
	staleMS := (3 * e.reportInterval).Milliseconds()
	for _, l := range series {
		if nowMS-l.TS > staleMS {
			continue // no data: neither fire nor resolve
		}
		v := l.Value
		e.step(ctx, nowMS, input{
			key: fmt.Sprintf("rule:%d:dev:%d:%s", r.ID, dev.ID, l.Label),
			dev: dev, rule: r, kind: "metric", severity: r.Severity,
			title: metricTitle(r, dev, l.Label), detail: metricDetail(r, l.Label, v), value: &v,
			breach: breached(r, v), recovered: recoveredValue(r, v), silenced: sil,
		})
	}
}

func breached(r *store.AlertRule, v float64) bool {
	if r.Op == "<" {
		return v < r.Threshold
	}
	return v > r.Threshold
}

// recoveredValue applies the hysteresis: with a recover threshold the value
// must cross it strictly; without one, recovery is simply "no longer breached".
func recoveredValue(r *store.AlertRule, v float64) bool {
	if r.RecoverThreshold == nil {
		return !breached(r, v)
	}
	if r.Op == "<" {
		return v > *r.RecoverThreshold
	}
	return v < *r.RecoverThreshold
}

func fmtNum(v float64) string {
	return strconv.FormatFloat(math.Round(v*100)/100, 'f', -1, 64)
}

func metricTitle(r *store.AlertRule, dev *store.Device, label string) string {
	t := r.Name + ": " + dev.Name
	if label != "" {
		t += " (" + label + ")"
	}
	return t
}

func metricDetail(r *store.AlertRule, label string, v float64) string {
	name := r.Metric
	if label != "" {
		name += "{" + label + "}"
	}
	s := fmt.Sprintf("%s = %s (threshold %s %s", name, fmtNum(v), r.Op, fmtNum(r.Threshold))
	if r.DurationSec > 0 {
		s += fmt.Sprintf(" for %ds", r.DurationSec)
	}
	return s + ")"
}
