package metrics_test

import (
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/proto/metrics"
	"github.com/tsix2019/omniviewplus/proto/validate"
)

func TestP2MetricNames(t *testing.T) {
	want := map[string]string{
		metrics.TempCelsius: "temp.celsius", metrics.FanRPM: "fan.rpm",
		metrics.GPUUsage: "gpu.usage", metrics.GPUMemUsed: "gpu.mem_used", metrics.GPUMemTotal: "gpu.mem_total",
		metrics.GPUTemp: "gpu.temp", metrics.GPUPower: "gpu.power",
		metrics.SmartHealth: "smart.health", metrics.SmartTemp: "smart.temp",
		metrics.SmartPowerOnHours: "smart.power_on_hours", metrics.SmartReallocated: "smart.reallocated",
		metrics.SmartPending: "smart.pending", metrics.SmartWearPct: "smart.wear_pct",
		metrics.SmartMediaErrors: "smart.media_errors",
		metrics.PoolHealth:       "pool.health", metrics.PoolUsed: "pool.used", metrics.PoolTotal: "pool.total",
		metrics.ContainerState: "container.state", metrics.ContainerCPU: "container.cpu",
		metrics.ContainerMem: "container.mem", metrics.ContainerMemLimit: "container.mem_limit",
		metrics.ContainerRxBps: "container.rx_bps", metrics.ContainerTxBps: "container.tx_bps",
		metrics.ContainerRestarts: "container.restarts",
		metrics.SvcFailed:         "svc.failed", metrics.PkgUpdates: "pkg.updates",
	}
	if len(want) != 26 {
		t.Fatalf("want 26 distinct names, got %d (duplicate constant value?)", len(want))
	}
	for got, w := range want {
		if got != w {
			t.Errorf("constant = %q, want %q", got, w)
		}
		if !validate.MetricName(got) {
			t.Errorf("%q is rejected by validate.MetricName", got)
		}
	}
}

func TestExpectedInterval(t *testing.T) {
	cases := []struct {
		name string
		want time.Duration
	}{
		{metrics.SmartHealth, 30 * time.Minute},
		{metrics.SmartTemp, 30 * time.Minute},
		{metrics.PoolHealth, 5 * time.Minute},
		{metrics.PoolUsed, 5 * time.Minute},
		{metrics.SvcFailed, 5 * time.Minute},
		{metrics.PkgUpdates, 6 * time.Hour},
		{"traffic.used", time.Minute},
		{"traffic.days_left", time.Minute},
		{metrics.ContainerState, 10 * time.Second},
		{metrics.ContainerCPU, 10 * time.Second},
		// Everything else follows the report interval.
		{metrics.TempCelsius, 0},
		{metrics.FanRPM, 0},
		{metrics.GPUUsage, 0},
		{metrics.CPUUsage, 0},
		{metrics.DiskUsage, 0},
		{"probe.latency_ms", 0},
		{"", 0},
		// Only a whole first segment counts as the prefix.
		{"smart", 0},
		{"smartx.health", 0},
		{"pools.health", 0},
		{"containers.count", 0},
	}
	for _, c := range cases {
		if got := metrics.ExpectedInterval(c.name); got != c.want {
			t.Errorf("ExpectedInterval(%q) = %v, want %v", c.name, got, c.want)
		}
	}
}
