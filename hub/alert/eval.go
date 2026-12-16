package alert

import (
	"context"
	"fmt"
	"log/slog"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/tsix2019/omniviewplus/hub/store"
)

// startupGrace is how long after start offline rules are not judged, so that
// agents get a chance to reconnect after a hub restart.
const startupGrace = 120 * time.Second

// maxProbeWindow caps how many recent probe results one probe rule reads. The
// threshold is user input; a larger one behaves like this cap.
const maxProbeWindow = 100

// evalOnce runs one evaluation cycle over every device and its effective rules.
// Any read the cycle depends on that fails ends it before the orphan sweep:
// a partial set of live keys would silently resolve real alerts.
func (e *Engine) evalOnce(ctx context.Context) error {
	now := e.clk.Now()
	nowMS := now.UnixMilli()
	devices, err := e.listDevices(ctx)
	if err != nil {
		return err
	}
	rules, err := e.rules(ctx)
	if err != nil {
		return err
	}
	silences, err := e.listSilences(ctx)
	if err != nil {
		return err
	}
	probes, err := e.listProbes(ctx, 0)
	if err != nil {
		return err
	}
	probesByDev := map[int64][]store.Probe{}
	for _, p := range probes {
		probesByDev[p.DeviceID] = append(probesByDev[p.DeviceID], p)
	}
	inGrace := now.Sub(e.startedAt) < startupGrace
	effs := make([][]store.AlertRule, len(devices))
	for i := range devices {
		effs[i] = effectiveRules(rules, &devices[i])
	}
	// Anomaly rules read SQLite; do it before taking the lock (C6).
	anomalies := e.prefetchAnomalies(ctx, nowMS, devices, effs)

	e.mu.Lock()
	defer e.mu.Unlock()
	live := map[string]bool{} // keys that still have an owner in this cycle
	for i := range devices {
		dev := &devices[i]
		sil := silenced(silences, dev, 0, now)
		eff := effs[i]
		// Metric and anomaly rules are evaluated one by one. Offline and probe alerts have
		// dedup keys without a rule id (one alert per device or per probe), so
		// of several such rules at the same level the strictest one decides.
		var offline, probe *store.AlertRule
		for j := range eff {
			r := &eff[j]
			switch r.Kind {
			case "metric":
				e.evalMetric(ctx, nowMS, dev, r, sil, live)
			case "anomaly":
				e.evalAnomaly(ctx, nowMS, dev, r, sil, live, anomalies)
			case "offline":
				offline = stricter(offline, r)
			case "probe":
				probe = stricter(probe, r)
			}
		}
		if offline != nil {
			e.evalOffline(ctx, nowMS, dev, offline, sil, inGrace, live)
		}
		if probe != nil {
			e.evalProbes(ctx, now, dev, probe, probesByDev[dev.ID], silences, live)
		}
	}
	// Probes the hub runs itself have no device (they are bucketed under
	// DeviceID 0 above), so only global probe rules apply to them: a device
	// with ID 0 and no group matches nothing else. Of several the strictest
	// decides, as for devices.
	if hubProbes := probesByDev[0]; len(hubProbes) > 0 {
		hub := &store.Device{Name: hubDeviceName}
		var rule *store.AlertRule
		eff := effectiveRules(rules, hub)
		for j := range eff {
			if eff[j].Kind == "probe" {
				rule = stricter(rule, &eff[j])
			}
		}
		if rule != nil {
			e.evalProbes(ctx, now, hub, rule, hubProbes, silences, live)
		}
	}
	e.sweep(ctx, nowMS, live)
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

// stricter picks the rule with the lower threshold (fewer seconds without a
// report, fewer consecutive failures). On a tie the rule seen first wins, which
// is the one with the lower id because effectiveRules sorts by id.
func stricter(cur, r *store.AlertRule) *store.AlertRule {
	if cur == nil || r.Threshold < cur.Threshold {
		return r
	}
	return cur
}

// evalMetric evaluates one metric rule on one device, once per label.
func (e *Engine) evalMetric(ctx context.Context, nowMS int64, dev *store.Device, r *store.AlertRule, sil bool, live map[string]bool) {
	prefix := fmt.Sprintf("rule:%d:dev:%d:", r.ID, dev.ID)
	own := owner{obj: dev.CreatedAt, rule: r.CreatedAt} // the key embeds both ids
	var series []store.Latest
	if r.Label == "*" {
		series = e.st.LatestLabels(dev.ID, r.Metric)
		sort.Slice(series, func(a, b int) bool { return series[a].Label < series[b].Label })
		// A state whose series is missing from the cache still belongs to this rule.
		for key := range e.states {
			if strings.HasPrefix(key, prefix) {
				live[key] = true
				e.dropReused(ctx, nowMS, key, own)
			}
		}
	} else {
		live[prefix+r.Label] = true
		e.dropReused(ctx, nowMS, prefix+r.Label, own)
		if l, ok := e.st.LatestValue(dev.ID, r.Metric, r.Label); ok {
			series = []store.Latest{l}
		}
	}
	staleMS := noDataWindow(e.reportInterval, r.Metric).Milliseconds()
	for _, l := range series {
		key := prefix + l.Label
		live[key] = true
		if nowMS-l.TS > staleMS {
			continue // no data: neither fire nor resolve
		}
		v := l.Value
		e.step(ctx, nowMS, input{
			key: key, owner: own, dev: dev, rule: r, kind: "metric", severity: r.Severity,
			title: metricTitle(r, dev, l.Label), detail: metricDetail(r, l.Label, v), value: &v,
			facts:  encodeFacts(metricFacts(r, l.Label)),
			breach: breached(r, v), recovered: recoveredValue(r, v), silenced: sil,
		})
	}
}

// evalOffline fires when the device has not reported for more than the rule's
// threshold in seconds, but never for a gap of three report intervals or
// less: last_seen only moves on reports, so a threshold below that would
// flap every device at a long (but allowed) report_interval. Devices that
// never connected are ignored.
func (e *Engine) evalOffline(ctx context.Context, nowMS int64, dev *store.Device, r *store.AlertRule, sil, inGrace bool, live map[string]bool) {
	key := fmt.Sprintf("offline:dev:%d", dev.ID)
	own := owner{obj: dev.CreatedAt}
	live[key] = true
	e.dropReused(ctx, nowMS, key, own)
	if inGrace || dev.LastSeen == 0 {
		return
	}
	threshold := max(r.Threshold, (3 * e.reportInterval).Seconds())
	gapMS := nowMS - dev.LastSeen
	offline := float64(gapMS) > threshold*1000
	e.step(ctx, nowMS, input{
		key: key, owner: own, dev: dev, rule: r, kind: "offline", severity: r.Severity,
		title:  r.Name + ": " + dev.Name,
		detail: fmt.Sprintf("No report for %ds (threshold %ss)", gapMS/1000, fmtNum(threshold)),
		facts:  encodeFacts(offlineFacts(gapMS, threshold)),
		breach: offline, recovered: !offline, silenced: sil,
	})
}

// probeWindow turns a probe rule's threshold into the number of recent results
// to read, clamped to [1, maxProbeWindow].
func probeWindow(threshold float64) int {
	switch {
	case !(threshold >= 1): // also catches NaN
		return 1
	case threshold > maxProbeWindow:
		return maxProbeWindow
	}
	return int(threshold)
}

// hubDeviceName stands in for the device name in the titles and
// notifications of alerts of probes that the hub runs itself. The alert row
// itself has no device (device_id NULL, device_name "").
const hubDeviceName = "hub"

// evalProbes fires for each enabled probe whose latest N results all failed,
// N being the rule's threshold, and resolves on the first success. Silences
// are judged per probe, so that a probe-scoped silence mutes one probe only;
// global, group and device silences still cover every probe of the device.
func (e *Engine) evalProbes(ctx context.Context, now time.Time, dev *store.Device, r *store.AlertRule, probes []store.Probe, silences []store.Silence, live map[string]bool) {
	nowMS := now.UnixMilli()
	need := probeWindow(r.Threshold)
	for i := range probes {
		p := &probes[i]
		if !p.Enabled {
			continue
		}
		key := fmt.Sprintf("probe:%d", p.ID)
		// Marked live before the read: a probe whose results cannot be read
		// keeps its alert as it is rather than being swept.
		own := owner{obj: p.CreatedAt} // a probe never changes device
		live[key] = true
		e.dropReused(ctx, nowMS, key, own)
		recent, err := e.recentProbeOK(ctx, p.ID, need)
		if err != nil {
			slog.Error("alert: reading probe results failed", "probe", p.ID, "err", err)
			continue
		}
		if len(recent) == 0 {
			continue
		}
		allFailed := len(recent) == need
		for _, ok := range recent {
			if ok {
				allFailed = false
			}
		}
		var value *float64 // a copy: the alert outlives this cycle's probe list
		if p.LastValue != nil {
			v := *p.LastValue
			value = &v
		}
		e.step(ctx, nowMS, input{
			key: key, owner: own, dev: dev, rule: r, kind: "probe", severity: p.Severity,
			title:  r.Name + ": " + p.Name + " @ " + dev.Name,
			detail: probeDetail(p, need),
			facts:  encodeFacts(probeFacts(p, need)),
			value:  value,
			breach: allFailed, recovered: recent[0],
			silenced: silenced(silences, dev, p.ID, now),
		})
	}
}

// probeDetail describes a failing probe, with its last value where the kind
// has one: days left for tls and domain, packet loss for icmp. Kinds without
// a target (push, multistep) name only the kind.
func probeDetail(p *store.Probe, need int) string {
	what := p.Kind + " probe"
	if p.Target != "" {
		what += " " + p.Target
	}
	d := fmt.Sprintf("%s failed %d times in a row", what, need)
	if p.LastValue == nil {
		return d
	}
	v := strconv.FormatFloat(*p.LastValue, 'f', -1, 64)
	switch p.Kind {
	case "tls", "domain":
		d += " (days left: " + v + ")"
	case "icmp":
		d += " (packet loss: " + v + "%)"
	}
	return d
}

// dropReused ends the state of key when it was started for other objects
// than own, the key's current owner. SQLite reuses the id of the newest row
// once it is deleted, so a probe, device or rule recreated before the sweep
// saw the key go would otherwise inherit the deleted one's state: its
// failures would only renotify an alert whose row is already resolved or
// gone, and its first success would announce that alert's recovery. A firing
// alert is resolved without a notification, a pending state is dropped; the
// new owner then starts from ok. Created_at is compared for identity, never
// against the clock, so a wall clock stepping backward changes nothing. A
// state without a stamp (adopted, see state.owner) takes own. The caller
// holds e.mu.
func (e *Engine) dropReused(ctx context.Context, nowMS int64, key string, own owner) {
	s := e.states[key]
	switch {
	case s == nil:
	case !s.stamped:
		s.owner, s.stamped = own, true
	case s.owner == own:
	case s.phase == phaseFiring:
		e.resolve(ctx, nowMS, key, s, nil, false)
	default:
		delete(e.states, key)
	}
}

// sweep ends every state whose owner (device, probe or effective rule) is gone:
// pending states are dropped, firing alerts are resolved without a notification.
// Call it only after a complete cycle, so that live lists every owned key.
func (e *Engine) sweep(ctx context.Context, nowMS int64, live map[string]bool) {
	for key, s := range e.states {
		if live[key] {
			continue
		}
		if s.phase == phasePending {
			delete(e.states, key)
			continue
		}
		e.resolve(ctx, nowMS, key, s, nil, false)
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
