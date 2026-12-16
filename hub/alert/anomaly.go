package alert

import (
	"context"
	"fmt"
	"log/slog"
	"math"
	"strings"
	"time"

	"github.com/tsix2019/omniviewplus/hub/baseline"
	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/proto/metrics"
)

// The store is the baselines' source.
var _ baseline.Source = (*store.Store)(nil)

// anomalyWindow is how far back the current value of an anomaly rule looks:
// the five complete minutes before the current one.
const anomalyWindow = 5 * time.Minute

// anomalyVerdict compares the current value with the baseline. The high side
// is watched when op is ">" or both is set, the low side when op is "<" or
// both is set. A watched side is breached strictly beyond mean ± threshold
// sigma and has recovered once the value is back within mean ±
// anomalyRecoveryK(threshold) sigma, inclusive. In between neither holds.
func anomalyVerdict(cur float64, b baseline.Baseline, threshold float64, op string, both bool) (breach, recovered bool) {
	lo, hi := b.Band(threshold)
	rlo, rhi := b.Band(anomalyRecoveryK(threshold))
	high := both || op != "<"
	low := both || op == "<"
	breach = (high && cur > hi) || (low && cur < lo)
	recovered = (!high || cur <= rhi) && (!low || cur >= rlo)
	return breach, recovered
}

// anomalyRecoveryK is the width, in sigmas, of the recovery band of a rule
// with sensitivity threshold: max(T-1, T/2) (decision P5-q). That is T-1
// for T >= 2. Below 2 it keeps the band from shrinking to (nearly) the mean
// itself: at T=1 a band of T-1 = 0 sigma would need the 5-minute average to
// equal the mean exactly, so a rule watching both sides would never resolve.
func anomalyRecoveryK(threshold float64) float64 {
	return math.Max(threshold-1, threshold/2)
}

// anomalyDetail states the current value, the baseline mean and the expected range.
func anomalyDetail(r *store.AlertRule, label string, cur float64, b baseline.Baseline) string {
	name := r.Metric
	if label != "" {
		name += "{" + label + "}"
	}
	lo, hi := b.Band(r.Threshold)
	return fmt.Sprintf("%s = %s (baseline mean %s, expected %s to %s, sensitivity %s)",
		name, fmtNum(cur), fmtNum(b.Mean), fmtNum(lo), fmtNum(hi), fmtNum(r.Threshold))
}

// anomalyFacts describes an anomaly alert on one label: the numbers of
// anomalyDetail, rounded as it rounds them. The value itself is the alert's value.
func anomalyFacts(r *store.AlertRule, label string, b baseline.Baseline) Facts {
	round := func(v float64) *float64 { v = math.Round(v*100) / 100; return &v }
	lo, hi := b.Band(r.Threshold)
	th := r.Threshold
	return Facts{
		Metric: r.Metric, Label: label, Op: r.Op, DirectionBoth: r.DirectionBoth, DurationSec: r.DurationSec,
		Sensitivity: &th, Mean: round(b.Mean), Lo: round(lo), Hi: round(hi),
	}
}

// anomalySeries names one series an anomaly rule judges.
type anomalySeries struct {
	dev           int64
	metric, label string
}

// anomalyObs is what was read for one series before the cycle took e.mu.
type anomalyObs struct {
	b      baseline.Baseline // with the noise floor applied (anomalySigma)
	judged bool              // the baseline has enough samples
	cur    float64           // the current value; valid when hasCur
	hasCur bool
	err    error // reading the baseline or the current value failed
}

// anomalyData holds the reads of one cycle for its anomaly rules: the labels
// of each wildcard rule's metric and the observation of each series.
type anomalyData struct {
	labels map[anomalySeries][]string // keyed with an empty label
	obs    map[anomalySeries]anomalyObs
}

// anomalyLabels lists the labels an anomaly rule judges on a device: every
// label of the metric in the latest-value cache (sorted) for "*", else the
// rule's own label.
func (e *Engine) anomalyLabels(devID int64, r *store.AlertRule) []string {
	if r.Label != "*" {
		return []string{r.Label}
	}
	var labels []string
	for _, l := range e.st.LatestLabels(devID, r.Metric) { // sorted by label
		labels = append(labels, l.Label)
	}
	return labels
}

// prefetchAnomalies reads the baseline and the current value of every series
// that an anomaly rule in effs judges. effs[i] are the effective rules of
// devices[i]. It runs before evalOnce takes e.mu, so that these SQLite reads
// never hold up the API calls that need the engine (C6). Series without a
// usable baseline are not asked for their current value.
func (e *Engine) prefetchAnomalies(ctx context.Context, nowMS int64, devices []store.Device, effs [][]store.AlertRule) *anomalyData {
	d := &anomalyData{labels: map[anomalySeries][]string{}, obs: map[anomalySeries]anomalyObs{}}
	for i := range devices {
		dev := &devices[i]
		for j := range effs[i] {
			r := &effs[i][j]
			if r.Kind != "anomaly" {
				continue
			}
			if metrics.IsClient(r.Metric) {
				// Never judged (the API refuses such rules, and the store
				// denies client.* reads anyway): skip the reads and the
				// baseline cache entry they would leave.
				continue
			}
			labels := e.anomalyLabels(dev.ID, r)
			if r.Label == "*" {
				d.labels[anomalySeries{dev: dev.ID, metric: r.Metric}] = labels
			}
			for _, label := range labels {
				k := anomalySeries{dev: dev.ID, metric: r.Metric, label: label}
				if _, done := d.obs[k]; !done {
					d.obs[k] = e.observeAnomaly(ctx, nowMS, k)
				}
			}
		}
	}
	e.logAnomalyErrors(ctx, d)
	return d
}

// anomalyErrLogEvery limits how often failing anomaly reads are logged.
const anomalyErrLogEvery = time.Minute

// logAnomalyErrors logs the failed reads of one cycle as a single line with
// the number of series affected, at most once per anomalyErrLogEvery while
// the failures last. A cycle without failures resets the limit, so that a
// new failure is logged right away. Only the goroutine that runs evalOnce
// calls it.
func (e *Engine) logAnomalyErrors(ctx context.Context, d *anomalyData) {
	if ctx.Err() != nil {
		return // shutting down: the reads failed because ctx ended
	}
	failed := 0
	var first error
	for _, o := range d.obs {
		if o.err != nil {
			failed++
			if first == nil {
				first = o.err
			}
		}
	}
	if failed == 0 {
		e.anomalyErrLog = time.Time{}
		return
	}
	now := e.clk.Now()
	if !e.anomalyErrLog.IsZero() && now.Sub(e.anomalyErrLog) < anomalyErrLogEvery {
		return
	}
	e.anomalyErrLog = now
	slog.Error("alert: reading anomaly baselines or current values failed; those series are not judged", "series", failed, "err", first)
}

// observeAnomaly reads one series' baseline and, if it is usable, its current value.
func (e *Engine) observeAnomaly(ctx context.Context, nowMS int64, k anomalySeries) anomalyObs {
	b, ok, err := e.base.Get(ctx, k.dev, k.metric, k.label, nowMS)
	if err != nil || !ok {
		return anomalyObs{err: err}
	}
	o := anomalyObs{b: anomalySigma(b, k.metric), judged: true}
	o.cur, o.hasCur, o.err = e.anomalyCurrent(ctx, k.dev, k.metric, k.label, nowMS)
	return o
}

// anomalyCurrent returns the mean of the per-minute averages of the five
// complete minutes before nowMS. ok is false when that window holds no data.
func (e *Engine) anomalyCurrent(ctx context.Context, deviceID int64, metric, label string, nowMS int64) (float64, bool, error) {
	end := nowMS - nowMS%60_000
	vals, err := e.minuteAvgs(ctx, deviceID, metric, label, end-anomalyWindow.Milliseconds(), end)
	if err != nil || len(vals) == 0 {
		return 0, false, err
	}
	var sum float64
	for _, v := range vals {
		sum += v
	}
	return sum / float64(len(vals)), true, nil
}

// evalAnomaly evaluates one anomaly rule on one device, once per label, from
// the reads of prefetchAnomalies. The caller holds e.mu. A series without a
// usable baseline or without recent data is left alone: it neither fires
// nor resolves, and stays alive.
func (e *Engine) evalAnomaly(ctx context.Context, nowMS int64, dev *store.Device, r *store.AlertRule, sil bool, live map[string]bool, data *anomalyData) {
	prefix := fmt.Sprintf("rule:%d:dev:%d:", r.ID, dev.ID)
	own := owner{obj: dev.CreatedAt, rule: r.CreatedAt} // the key embeds both ids
	var labels []string
	if r.Label == "*" {
		labels = data.labels[anomalySeries{dev: dev.ID, metric: r.Metric}]
		// A state whose series is missing from the cache still belongs to this rule.
		for key := range e.states {
			if strings.HasPrefix(key, prefix) {
				live[key] = true
				e.dropReused(ctx, nowMS, key, own)
			}
		}
	} else {
		labels = []string{r.Label}
	}
	for _, label := range labels {
		key := prefix + label
		live[key] = true
		e.dropReused(ctx, nowMS, key, own)
		o, ok := data.obs[anomalySeries{dev: dev.ID, metric: r.Metric, label: label}]
		if !ok {
			continue // not prefetched (cannot happen: same rules, same labels)
		}
		if o.err != nil {
			continue // logged by prefetchAnomalies, rate-limited
		}
		if !o.judged || !o.hasCur {
			continue // fewer than baseline.MinSamples samples, or no data in the last five minutes
		}
		breach, recovered := anomalyVerdict(o.cur, o.b, r.Threshold, r.Op, r.DirectionBoth)
		v := o.cur
		e.step(ctx, nowMS, input{
			key: key, owner: own, dev: dev, rule: r, kind: "anomaly", severity: r.Severity,
			title: metricTitle(r, dev, label), detail: anomalyDetail(r, label, o.cur, o.b), value: &v,
			facts:  encodeFacts(anomalyFacts(r, label, o.b)),
			breach: breach, recovered: recovered, silenced: sil,
		})
	}
}

// newBaselineCache is the engine's baseline cache over the store.
func newBaselineCache(st *store.Store) *baseline.Cache {
	return baseline.NewCache(st, metrics.IsPercent)
}
