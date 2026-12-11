package metrics_test

import (
	"testing"

	"github.com/tsix2019/omniviewplus/proto/metrics"
	"github.com/tsix2019/omniviewplus/proto/validate"
)

func TestTrafficMetricNames(t *testing.T) {
	want := map[string]string{
		metrics.TrafficUsed:     "traffic.used",
		metrics.TrafficQuotaPct: "traffic.quota_pct",
		metrics.TrafficDaysLeft: "traffic.days_left",
	}
	for got, w := range want {
		if got != w {
			t.Errorf("constant = %q, want %q", got, w)
		}
		if !validate.MetricName(got) {
			t.Errorf("%q is not a valid metric name", got)
		}
	}
}
