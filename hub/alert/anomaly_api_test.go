package alert

import (
	"strings"
	"testing"

	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/proto/metrics"
)

func TestNormalizeAnomaly(t *testing.T) {
	rt := 80.0
	r := store.AlertRule{Kind: "anomaly", Metric: "cpu.usage", Op: ">", RecoverThreshold: &rt}
	if err := normalizeAnomaly(&r); err != nil {
		t.Fatal(err)
	}
	if r.Threshold != 3 || r.DurationSec != 900 || r.RecoverThreshold != nil {
		t.Fatalf("defaults not applied: %+v", r)
	}

	r = store.AlertRule{Kind: "anomaly", Metric: "disk.usage", Label: "*", Op: "<", Threshold: 2.5, DurationSec: 60, DirectionBoth: true}
	if err := normalizeAnomaly(&r); err != nil || r.Threshold != 2.5 || r.DurationSec != 60 || !r.DirectionBoth {
		t.Fatalf("explicit values changed: %+v (%v)", r, err)
	}

	// The bounds themselves are allowed.
	for _, th := range []float64{1, 10} {
		r = store.AlertRule{Kind: "anomaly", Metric: "cpu.usage", Op: ">", Threshold: th, DurationSec: 86400}
		if err := normalizeAnomaly(&r); err != nil {
			t.Fatalf("threshold %v: %v", th, err)
		}
	}

	bad := []struct {
		name string
		r    store.AlertRule
		want string
	}{
		{"metric", store.AlertRule{Metric: "CPU usage!", Op: ">"}, "metric"},
		{"label", store.AlertRule{Metric: "cpu.usage", Label: strings.Repeat("x", 129), Op: ">"}, "label"},
		{"op", store.AlertRule{Metric: "cpu.usage", Op: ">="}, "op"},
		{"threshold low", store.AlertRule{Metric: "cpu.usage", Op: ">", Threshold: 0.5}, "threshold"},
		{"threshold just below 1", store.AlertRule{Metric: "cpu.usage", Op: ">", Threshold: 0.999}, "threshold"},
		{"threshold high", store.AlertRule{Metric: "cpu.usage", Op: ">", Threshold: 10.5}, "threshold"},
		{"threshold negative", store.AlertRule{Metric: "cpu.usage", Op: ">", Threshold: -3}, "threshold"},
		{"duration short", store.AlertRule{Metric: "cpu.usage", Op: ">", DurationSec: 59}, "duration_sec"},
		{"duration negative", store.AlertRule{Metric: "cpu.usage", Op: ">", DurationSec: -1}, "duration_sec"},
		{"state metric", store.AlertRule{Metric: "wan.up", Op: "<"}, "state"},
		{"pool health", store.AlertRule{Metric: "pool.health", Op: ">"}, "state"},
		{"counter", store.AlertRule{Metric: "uptime", Op: ">"}, "only grows"},
		{"net total", store.AlertRule{Metric: "net.rx_total", Label: "*", Op: ">"}, "only grows"},
		{"power-on hours", store.AlertRule{Metric: "smart.power_on_hours", Op: ">"}, "only grows"},
	}
	for _, c := range bad {
		t.Run(c.name, func(t *testing.T) {
			err := normalizeAnomaly(&c.r)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("err = %v, want one mentioning %q", err, c.want)
			}
		})
	}
}

// P5-m: every state metric of the floor table, and every monotonic metric,
// is refused; every other catalog metric is accepted.
func TestNormalizeAnomalyRefusesStatesAndCounters(t *testing.T) {
	for m := range anomalyMonotonic {
		if _, ok := metricUnits[m]; !ok {
			t.Errorf("monotonic metric %q is not in the catalog table metricUnits", m)
		}
	}
	for _, m := range []string{metrics.Uptime, metrics.NetRxTotal, metrics.NetTxTotal, metrics.SmartPowerOnHours} {
		if !anomalyMonotonic[m] {
			t.Errorf("%s is missing from anomalyMonotonic", m)
		}
	}
	states := 0
	for m, u := range metricUnits {
		r := store.AlertRule{Metric: m, Op: ">"}
		err := normalizeAnomaly(&r)
		switch {
		case u == unitState:
			states++
			if err == nil || !strings.Contains(err.Error(), "state") {
				t.Errorf("state metric %s: err = %v, want a refusal", m, err)
			}
		case anomalyMonotonic[m]:
			if err == nil || !strings.Contains(err.Error(), "only grows") {
				t.Errorf("monotonic metric %s: err = %v, want a refusal", m, err)
			}
		case anomalyWindowCounts[m]:
			if err == nil || !strings.Contains(err.Error(), "last few minutes") {
				t.Errorf("window count %s: err = %v, want a refusal", m, err)
			}
		case err != nil:
			t.Errorf("metric %s: %v, want it accepted", m, err)
		}
	}
	if states != 7 {
		t.Errorf("%d state metrics in the floor table, want 7 (wan.up, wan.mwan3_online, smart.health, pool.health, container.state, container.crashed, container.health)", states)
	}
	// A metric outside the catalog has an unknown unit and is allowed.
	r := store.AlertRule{Metric: "custom.queue_depth", Op: ">"}
	if err := normalizeAnomaly(&r); err != nil {
		t.Fatalf("unknown metric: %v", err)
	}
}

func TestNormalizeAnomalyRefusesClientMetrics(t *testing.T) {
	for _, m := range metrics.ClientNames() {
		r := store.AlertRule{Metric: m, Op: ">"}
		if err := normalizeAnomaly(&r); err == nil || !strings.Contains(err.Error(), "per-client") {
			t.Errorf("%s: err = %v, want a per-client refusal", m, err)
		}
	}
}
