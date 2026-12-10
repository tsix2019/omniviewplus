package metrics

import (
	"regexp"
	"testing"
)

// The same pattern the hub enforces on inbound metric names.
var namePattern = regexp.MustCompile(`^[a-z][a-z0-9_.]{0,63}$`)

func TestAll(t *testing.T) {
	want := []string{
		"cpu.usage", "cpu.core.usage",
		"mem.used", "mem.total", "mem.usage",
		"swap.used", "swap.total",
		"load.1", "load.5", "load.15",
		"uptime",
		"disk.used", "disk.total", "disk.usage",
		"diskio.read_bps", "diskio.write_bps", "diskio.busy",
		"net.rx_bps", "net.tx_bps", "net.rx_total", "net.tx_total",
	}
	got := All()
	if len(got) != len(want) {
		t.Fatalf("All() has %d names, want %d", len(got), len(want))
	}
	seen := map[string]bool{}
	for i, name := range got {
		if name != want[i] {
			t.Errorf("All()[%d] = %q, want %q", i, name, want[i])
		}
		if seen[name] {
			t.Errorf("duplicate metric name %q", name)
		}
		seen[name] = true
		if !namePattern.MatchString(name) {
			t.Errorf("metric name %q does not match %s", name, namePattern)
		}
	}
}

func TestIsPercent(t *testing.T) {
	percent := map[string]bool{
		CPUUsage: true, CPUCoreUsage: true, MemUsage: true, DiskUsage: true, DiskIOBusy: true,
	}
	for _, name := range All() {
		if got := IsPercent(name); got != percent[name] {
			t.Errorf("IsPercent(%q) = %v, want %v", name, got, percent[name])
		}
	}
	if IsPercent("custom.usage") {
		t.Error("IsPercent of an unknown metric = true, want false")
	}
}

func TestLimits(t *testing.T) {
	if MaxLabelLen != 128 || MaxSeriesPerDevice != 2000 || MaxCPUCores != 64 {
		t.Errorf("limits = %d, %d, %d; want 128, 2000, 64", MaxLabelLen, MaxSeriesPerDevice, MaxCPUCores)
	}
}
