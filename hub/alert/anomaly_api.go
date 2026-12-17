package alert

import (
	"errors"
	"fmt"

	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/proto/metrics"
	"github.com/tsix2019/omniviewplus/proto/validate"
)

// Defaults and bounds of anomaly rules (phase 5 spec, section 4).
const (
	anomalyDefaultThreshold = 3.0
	anomalyDefaultDuration  = 900
	anomalyMinDuration      = 60
	// anomalyMinThreshold is the lowest sensitivity. P5-k depends on it: with
	// T >= 1 a deviation of at most the noise floor never breaches.
	anomalyMinThreshold = 1.0
	anomalyMaxThreshold = 10.0
)

// normalizeAnomaly validates the fields of an anomaly rule and fills in its
// defaults in place. r.Op must already carry its default. The upper bound of
// duration_sec (86400) is checked by buildRule for every kind.
func normalizeAnomaly(r *store.AlertRule) error {
	if !validate.MetricName(r.Metric) {
		return errors.New("metric is not a valid metric name")
	}
	// P5-m: states and monotonic metrics have no meaningful weekly baseline.
	// The metric name is safe to echo: it passed validate.MetricName.
	if metricUnits[r.Metric] == unitState {
		return fmt.Errorf("metric %s is a state, not a measurement: anomaly rules cannot judge it; use a metric rule", r.Metric)
	}
	// Preflight B8: per-client metrics identify LAN devices; they never feed a
	// baseline (labels are MACs that come and go).
	if metrics.IsClient(r.Metric) {
		return errors.New("per-client metrics cannot be used by anomaly rules")
	}
	if anomalyMonotonic[r.Metric] {
		return fmt.Errorf("metric %s only grows or counts down over time, so its weekly baseline says nothing: anomaly rules cannot judge it; use a metric rule", r.Metric)
	}
	if anomalyWindowCounts[r.Metric] {
		return fmt.Errorf("metric %s counts the events of the last few minutes and is almost always 0, so its weekly baseline says nothing: anomaly rules cannot judge it; use a metric rule", r.Metric)
	}
	if len(r.Label) > 128 {
		return errors.New("label must be at most 128 bytes")
	}
	if r.Op != ">" && r.Op != "<" {
		return errors.New("op must be > or <")
	}
	if r.Threshold == 0 {
		r.Threshold = anomalyDefaultThreshold
	}
	if !(r.Threshold >= anomalyMinThreshold && r.Threshold <= anomalyMaxThreshold) {
		return errors.New("threshold must be between 1 and 10 standard deviations for anomaly rules")
	}
	if r.DurationSec == 0 {
		r.DurationSec = anomalyDefaultDuration
	}
	if r.DurationSec < anomalyMinDuration {
		return errors.New("duration_sec must be at least 60 for anomaly rules")
	}
	r.RecoverThreshold = nil // the recovery band is always anomalyRecoveryK(threshold)
	return nil
}
