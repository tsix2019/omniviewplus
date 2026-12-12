package metrics_test

import (
	"reflect"
	"testing"

	"github.com/tsix2019/omniviewplus/proto/metrics"
	"github.com/tsix2019/omniviewplus/proto/validate"
)

func TestRouterMetricNames(t *testing.T) {
	want := []string{
		"wan.up", "wan.latency_ms", "wan.loss_pct", "wan.mwan3_online",
		"conntrack.count", "conntrack.max", "wifi.clients", "dhcp.leases",
	}
	got := metrics.Router()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Router() = %v, want %v", got, want)
	}
	for _, n := range got {
		if !validate.MetricName(n) {
			t.Errorf("%q is rejected by validate.MetricName", n)
		}
	}
	got[0] = "mutated"
	if metrics.Router()[0] != metrics.WANUp {
		t.Error("Router must return a fresh slice")
	}
}
