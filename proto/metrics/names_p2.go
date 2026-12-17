package metrics

import (
	"strings"
	"time"
)

// v0.2 metric names. The label of each metric is noted on the right.
const (
	TempCelsius = "temp.celsius" // sensor name, e.g. "coretemp/Package id 0"
	FanRPM      = "fan.rpm"      // fan name, e.g. "nct6798/fan1"

	GPUUsage    = "gpu.usage"     // "<index>:<short model>", percent
	GPUMemUsed  = "gpu.mem_used"  // bytes
	GPUMemTotal = "gpu.mem_total" // bytes
	GPUTemp     = "gpu.temp"      // °C
	GPUPower    = "gpu.power"     // watts

	SmartHealth       = "smart.health" // device name without /dev/; 1 healthy, 0 failing
	SmartTemp         = "smart.temp"   // °C
	SmartPowerOnHours = "smart.power_on_hours"
	SmartReallocated  = "smart.reallocated"  // ATA attribute 5 raw value
	SmartPending      = "smart.pending"      // ATA attribute 197 raw value
	SmartWearPct      = "smart.wear_pct"     // percent of rated life used
	SmartMediaErrors  = "smart.media_errors" // NVMe only

	PoolHealth = "pool.health" // "<type>:<name>"; 0 ok, 1 degraded, 2 failed
	PoolUsed   = "pool.used"   // bytes
	PoolTotal  = "pool.total"  // bytes

	ContainerState    = "container.state"     // container name; 1 running, 0 otherwise
	ContainerCPU      = "container.cpu"       // percent of one core, may exceed 100
	ContainerMem      = "container.mem"       // bytes
	ContainerMemLimit = "container.mem_limit" // bytes
	ContainerRxBps    = "container.rx_bps"    // bytes/second
	ContainerTxBps    = "container.tx_bps"    // bytes/second
	ContainerRestarts = "container.restarts"

	// Phase 6 (v0.8): computed by the agent for the container default rules.
	ContainerCrashed        = "container.crashed"         // 1 exited abnormally (OOM kill, or an exit code other than 0, 137 and 143), 0 otherwise
	ContainerHealth         = "container.health"          // 1 healthy, 0 unhealthy; running containers with a health check (stopped ones report 1)
	ContainerRestartsRecent = "container.restarts_recent" // increase of the restart count over the last 10 minutes

	SvcFailed  = "svc.failed"  // no label; number of failed units
	PkgUpdates = "pkg.updates" // no label; number of upgradable packages
)

// expectedIntervals maps the first segment of a metric name to how often
// that metric is refreshed when it is slower than the report interval.
var expectedIntervals = map[string]time.Duration{
	"smart":     30 * time.Minute,
	"pool":      5 * time.Minute,
	"svc":       5 * time.Minute,
	"pkg":       6 * time.Hour,
	"traffic":   time.Minute,
	"container": 10 * time.Second,
}

// ExpectedInterval returns how often the named metric is expected to be
// updated. 0 means it follows the report interval. The alert engine treats a
// value as missing after 3 × max(report interval, ExpectedInterval(name)).
func ExpectedInterval(name string) time.Duration {
	prefix, _, ok := strings.Cut(name, ".")
	if !ok {
		return 0
	}
	return expectedIntervals[prefix]
}
