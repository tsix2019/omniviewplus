package metrics_test

import (
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/proto/metrics"
	"github.com/tsix2019/omniviewplus/proto/validate"
)

// Phase 6 spec 2.1: the three metrics of the container default rules.
func TestContainerAlertMetricNames(t *testing.T) {
	want := map[string]string{
		metrics.ContainerCrashed:        "container.crashed",
		metrics.ContainerHealth:         "container.health",
		metrics.ContainerRestartsRecent: "container.restarts_recent",
	}
	if len(want) != 3 {
		t.Fatalf("want 3 distinct names, got %d (duplicate constant value?)", len(want))
	}
	for got, w := range want {
		if got != w {
			t.Errorf("constant = %q, want %q", got, w)
		}
		if !validate.MetricName(got) {
			t.Errorf("%q is rejected by validate.MetricName", got)
		}
		// The container collector refreshes every 10 seconds (the "container" prefix).
		if d := metrics.ExpectedInterval(got); d != 10*time.Second {
			t.Errorf("ExpectedInterval(%q) = %v, want 10s", got, d)
		}
		if metrics.IsPercent(got) {
			t.Errorf("%q must not count as a percentage", got)
		}
	}
}
