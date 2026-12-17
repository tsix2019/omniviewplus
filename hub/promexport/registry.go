package promexport

import (
	"github.com/tsix2019/omniviewplus/internal/promtext"
	"github.com/tsix2019/omniviewplus/proto/metrics"
)

// registryNames lists the metric names defined in proto/metrics. A family
// whose exported name belongs to one of them takes its HELP from that name,
// whatever look-alike internal names agents send.
func registryNames() []string {
	return append(metrics.All(),
		metrics.TrafficUsed, metrics.TrafficQuotaPct, metrics.TrafficDaysLeft,
		metrics.TempCelsius, metrics.FanRPM,
		metrics.GPUUsage, metrics.GPUMemUsed, metrics.GPUMemTotal, metrics.GPUTemp, metrics.GPUPower,
		metrics.SmartHealth, metrics.SmartTemp, metrics.SmartPowerOnHours, metrics.SmartReallocated,
		metrics.SmartPending, metrics.SmartWearPct, metrics.SmartMediaErrors,
		metrics.PoolHealth, metrics.PoolUsed, metrics.PoolTotal,
		metrics.ContainerState, metrics.ContainerCPU, metrics.ContainerMem, metrics.ContainerMemLimit,
		metrics.ContainerRxBps, metrics.ContainerTxBps, metrics.ContainerRestarts,
		metrics.ContainerCrashed, metrics.ContainerHealth, metrics.ContainerRestartsRecent,
		metrics.SvcFailed, metrics.PkgUpdates,
		metrics.WANUp, metrics.WANLatencyMS, metrics.WANLossPct, metrics.WANMwan3Online,
		metrics.ConntrackCount, metrics.ConntrackMax, metrics.WiFiClients, metrics.DHCPLeases,
	)
}

// registered maps an exported family name to its registry name.
var registered = func() map[string]string {
	m := map[string]string{}
	for _, name := range registryNames() {
		m[promtext.MetricName(name)] = name
	}
	return m
}()

// counterFamilies are the only counters: the two cumulative network totals.
var counterFamilies = map[string]bool{
	promtext.MetricName(metrics.NetRxTotal): true,
	promtext.MetricName(metrics.NetTxTotal): true,
}

// familyType is the TYPE of the exported family name, given any internal
// metric of that family. It depends on the exported name only: the two
// network totals are counters, and for every other family TypeFor's answer
// is the same for all of its internal names (it looks at the exported
// name's "_total" suffix, and says counter only for the two totals).
func familyType(name, metric string) string {
	if counterFamilies[name] {
		return "counter"
	}
	return promtext.TypeFor(metric)
}
