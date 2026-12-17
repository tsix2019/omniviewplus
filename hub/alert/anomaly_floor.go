package alert

import (
	"github.com/tsix2019/omniviewplus/hub/baseline"
	"github.com/tsix2019/omniviewplus/proto/metrics"
)

// Decision P5-k: a series that sits at or near zero (idle load, unused swap,
// an error counter) has a baseline sigma of about 0, and the spec's floors
// (5 % of |mean|, 2 for percentages) cannot lift it, so any small rise would
// be anomalous. anomalySigma therefore raises sigma to a per-unit noise floor.
// Sensitivities are at least 1 (normalizeAnomaly), so a deviation of at most
// the floor never breaches, and the recovery band scales with it.

// unitClass is the unit of a metric, as the catalog in proto/metrics states it.
type unitClass int

const (
	unitOther       unitClass = iota // not in the catalog: the unit is unknown
	unitPercent                      // 0-100 (some may exceed 100)
	unitBytes                        // a size in bytes
	unitBytesPerSec                  // a rate in bytes per second
	unitLoad                         // a load average
	unitCount                        // a number of things or events
	unitMillis                       // a duration in milliseconds
	unitSeconds                      // a duration in seconds
	unitCelsius                      // a temperature in °C
	unitWatts                        // a power in W
	unitRPM                          // a fan speed in revolutions per minute
	unitDays                         // a number of days
	unitState                        // an enumerated state (0/1 or 0/1/2)
)

// anomalyNoiseFloors is the smallest sigma an anomaly baseline is judged with,
// per unit class, in the metric's own unit. At the default sensitivity 3 a
// series must leave its baseline by three times this before it is judged
// anomalous. The values are deliberately conservative: anomaly rules should
// report real changes of behaviour, and smaller changes are what threshold
// rules are for.
var anomalyNoiseFloors = map[unitClass]float64{
	unitPercent:     baseline.PercentFloor, // 2 points, the spec's floor; IsPercent metrics have it already
	unitBytes:       64 << 20,              // 64 MiB
	unitBytesPerSec: 128 << 10,             // 128 KiB/s (about 1 Mbit/s)
	unitLoad:        0.5,
	unitCount:       1,
	unitMillis:      5,
	unitSeconds:     60,
	unitCelsius:     2,
	unitWatts:       5,
	unitRPM:         100,
	unitDays:        1,
	// The API refuses anomaly rules on state metrics (P5-m, normalizeAnomaly),
	// so this floor only applies to rules stored by other means. It does not
	// make them meaningful: a 0<->1 flip stays within even the T=1 band, but
	// pool.health 0->2 (ok -> failed) breaches at any sensitivity below 2.
	unitState: 1,
	unitOther: 1, // one unit of whatever the metric counts
}

// anomalyMonotonic lists the catalog metrics that only move one way over the
// weeks a baseline spans: cumulative counters (they reset only when the
// device, agent, container or billing cycle restarts) and countdowns.
// Comparing them with their mean 1-4 weeks ago says nothing about the
// device's behaviour, so anomaly rules refuse them (P5-m, normalizeAnomaly);
// threshold rules are what they are for. State metrics are refused through
// their unit class, unitState, in metricUnits.
var anomalyMonotonic = map[string]bool{
	metrics.Uptime:            true, // seconds since boot
	metrics.NetRxTotal:        true, // bytes since agent start
	metrics.NetTxTotal:        true,
	metrics.SmartPowerOnHours: true,
	metrics.SmartReallocated:  true, // ATA raw counts: sectors are never un-reallocated
	metrics.SmartMediaErrors:  true, // NVMe lifetime error count
	metrics.SmartWearPct:      true, // percent of rated life used, only grows
	metrics.ContainerRestarts: true, // restarts since the container was created
	metrics.TrafficUsed:       true, // bytes used in the current billing cycle
	metrics.TrafficDaysLeft:   true, // counts down to the expiry
}

// anomalyWindowCounts lists the catalog metrics that count events in a short
// sliding window. Such a value is 0 at almost every hour of the week, so its
// baseline is 0 with the noise floor as sigma, and an anomaly rule would only
// say what a threshold rule says more simply. Anomaly rules refuse them for
// the same reason as states and monotonic counters (phase 6 spec 2.1, P5-m).
var anomalyWindowCounts = map[string]bool{
	metrics.ContainerRestartsRecent: true, // restarts in the last 10 minutes
}

// metricUnits is the unit class of every metric of the catalog in proto/metrics.
var metricUnits = map[string]unitClass{
	metrics.CPUUsage: unitPercent, metrics.CPUCoreUsage: unitPercent,
	metrics.MemUsed: unitBytes, metrics.MemTotal: unitBytes, metrics.MemUsage: unitPercent,
	metrics.SwapUsed: unitBytes, metrics.SwapTotal: unitBytes,
	metrics.Load1: unitLoad, metrics.Load5: unitLoad, metrics.Load15: unitLoad,
	metrics.Uptime:   unitSeconds,
	metrics.DiskUsed: unitBytes, metrics.DiskTotal: unitBytes, metrics.DiskUsage: unitPercent,
	metrics.DiskIOReadBPS: unitBytesPerSec, metrics.DiskIOWriteBPS: unitBytesPerSec, metrics.DiskIOBusy: unitPercent,
	metrics.NetRxBPS: unitBytesPerSec, metrics.NetTxBPS: unitBytesPerSec,
	metrics.NetRxTotal: unitBytes, metrics.NetTxTotal: unitBytes,

	metrics.TrafficUsed: unitBytes, metrics.TrafficQuotaPct: unitPercent, metrics.TrafficDaysLeft: unitDays,

	metrics.TempCelsius: unitCelsius, metrics.FanRPM: unitRPM,
	metrics.GPUUsage: unitPercent, metrics.GPUMemUsed: unitBytes, metrics.GPUMemTotal: unitBytes,
	metrics.GPUTemp: unitCelsius, metrics.GPUPower: unitWatts,
	metrics.SmartHealth: unitState, metrics.SmartTemp: unitCelsius, metrics.SmartPowerOnHours: unitCount,
	metrics.SmartReallocated: unitCount, metrics.SmartPending: unitCount, metrics.SmartWearPct: unitPercent,
	metrics.SmartMediaErrors: unitCount,
	metrics.PoolHealth:       unitState, metrics.PoolUsed: unitBytes, metrics.PoolTotal: unitBytes,
	metrics.ContainerState: unitState, metrics.ContainerCPU: unitPercent,
	metrics.ContainerMem: unitBytes, metrics.ContainerMemLimit: unitBytes,
	metrics.ContainerRxBps: unitBytesPerSec, metrics.ContainerTxBps: unitBytesPerSec,
	metrics.ContainerRestarts: unitCount,
	metrics.ContainerCrashed:  unitState, metrics.ContainerHealth: unitState,
	metrics.ContainerRestartsRecent: unitCount,
	metrics.SvcFailed:               unitCount, metrics.PkgUpdates: unitCount,

	metrics.WANUp: unitState, metrics.WANLatencyMS: unitMillis, metrics.WANLossPct: unitPercent,
	metrics.WANMwan3Online: unitState, metrics.ConntrackCount: unitCount, metrics.ConntrackMax: unitCount,
	metrics.WiFiClients: unitCount, metrics.DHCPLeases: unitCount,
}

// anomalyNoiseFloor returns the smallest sigma the metric is judged with.
func anomalyNoiseFloor(metric string) float64 {
	return anomalyNoiseFloors[metricUnits[metric]] // an unknown metric is unitOther
}

// anomalySigma returns b with its sigma raised to the metric's noise floor.
// A NaN sigma (which a baseline of finite samples cannot have) becomes the floor too.
func anomalySigma(b baseline.Baseline, metric string) baseline.Baseline {
	if f := anomalyNoiseFloor(metric); !(b.Sigma >= f) {
		b.Sigma = f
	}
	return b
}
