package alert

import (
	"strings"
	"testing"

	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/proto/metrics"
)

// Phase 6 spec 2.1: anomaly rules refuse the three container alert metrics.
// container.crashed and container.health are states; container.restarts_recent
// counts the restarts of the last 10 minutes and is 0 almost always.
func TestNormalizeAnomalyRefusesContainerAlertMetrics(t *testing.T) {
	cases := []struct{ metric, want string }{
		{metrics.ContainerCrashed, "state"},
		{metrics.ContainerHealth, "state"},
		{metrics.ContainerRestartsRecent, "last few minutes"},
	}
	for _, c := range cases {
		r := store.AlertRule{Kind: "anomaly", Metric: c.metric, Label: "*", Op: ">"}
		err := normalizeAnomaly(&r)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err = %v, want a refusal mentioning %q", c.metric, err, c.want)
		}
	}
	if got := metricUnits[metrics.ContainerRestartsRecent]; got != unitCount {
		t.Errorf("container.restarts_recent has unit class %v, want unitCount", got)
	}
	for m := range anomalyWindowCounts {
		if _, ok := metricUnits[m]; !ok {
			t.Errorf("window count %q is not in the catalog table metricUnits", m)
		}
		if anomalyMonotonic[m] || metricUnits[m] == unitState {
			t.Errorf("%q is listed twice: window counts are neither states nor monotonic", m)
		}
	}
}
