package alert

import (
	"testing"
	"time"
)

func TestNoDataWindow(t *testing.T) {
	const report = 30 * time.Second
	cases := []struct {
		metric string
		report time.Duration
		want   time.Duration
	}{
		// Ordinary metrics follow the report interval, exactly as in phase 1.
		{"cpu.usage", report, 90 * time.Second},
		{"net.rx_bytes", 5 * time.Second, 15 * time.Second},
		// Slow metrics use their expected interval (phase-2 spec 7.2.1).
		{"smart.health", report, 90 * time.Minute},
		{"pool.health", report, 15 * time.Minute},
		{"svc.failed", report, 15 * time.Minute},
		{"pkg.updates", report, 18 * time.Hour},
		{"traffic.quota_pct", report, 3 * time.Minute},
		// The larger of the two wins.
		{"traffic.quota_pct", 5 * time.Minute, 15 * time.Minute},
		{"svc.failed", 10 * time.Minute, 30 * time.Minute},
	}
	for _, c := range cases {
		if got := noDataWindow(c.report, c.metric); got != c.want {
			t.Errorf("noDataWindow(%v, %q) = %v, want %v", c.report, c.metric, got, c.want)
		}
	}
}
