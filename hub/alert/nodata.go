package alert

import (
	"time"

	"github.com/tsix2019/omniviewplus/proto/metrics"
)

// noDataWindow is how old the latest value of a metric may be before the engine
// treats the series as having no data (the rule then neither fires nor resolves).
// Phase 1 used 3 × the report interval for every metric; slow collectors
// (SMART every 30 min, pools and services every 5 min, ...) would never be
// evaluated under that rule, so the window follows the metric's expected
// update interval when that is longer (phase-2 spec 7.2.1).
func noDataWindow(report time.Duration, metric string) time.Duration {
	return 3 * max(report, metrics.ExpectedInterval(metric))
}
