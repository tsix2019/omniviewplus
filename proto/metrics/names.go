// Package metrics defines the metric names shared by the agent, the hub and
// the alert engine. A series is identified by device + metric name + label.
package metrics

// Metric names. The comment gives the label and the unit.
const (
	CPUUsage     = "cpu.usage"      // no label; percent
	CPUCoreUsage = "cpu.core.usage" // label: core index ("0", "1", ...); percent

	MemUsed  = "mem.used"  // no label; bytes
	MemTotal = "mem.total" // no label; bytes
	MemUsage = "mem.usage" // no label; percent

	SwapUsed  = "swap.used"  // no label; bytes
	SwapTotal = "swap.total" // no label; bytes

	Load1  = "load.1"  // no label; unsupported on Windows
	Load5  = "load.5"  // no label; unsupported on Windows
	Load15 = "load.15" // no label; unsupported on Windows

	Uptime = "uptime" // no label; seconds

	DiskUsed  = "disk.used"  // label: mount point; bytes
	DiskTotal = "disk.total" // label: mount point; bytes
	DiskUsage = "disk.usage" // label: mount point; percent

	DiskIOReadBPS  = "diskio.read_bps"  // label: device name; bytes per second
	DiskIOWriteBPS = "diskio.write_bps" // label: device name; bytes per second
	DiskIOBusy     = "diskio.busy"      // label: device name; percent; unsupported on Windows and macOS

	NetRxBPS   = "net.rx_bps"   // label: interface name, "" for the sum; bytes per second
	NetTxBPS   = "net.tx_bps"   // label: interface name, "" for the sum; bytes per second
	NetRxTotal = "net.rx_total" // label: interface name, "" for the sum; bytes since agent start
	NetTxTotal = "net.tx_total" // label: interface name, "" for the sum; bytes since agent start
)

// Limits of the metric model.
const (
	MaxLabelLen        = 128  // characters in a label
	MaxSeriesPerDevice = 2000 // new series beyond this are dropped by the hub
	MaxCPUCores        = 64   // cpu.core.usage is not reported above this core count
)

// All returns every metric name defined in this package, in display order.
func All() []string {
	return []string{
		CPUUsage, CPUCoreUsage,
		MemUsed, MemTotal, MemUsage,
		SwapUsed, SwapTotal,
		Load1, Load5, Load15,
		Uptime,
		DiskUsed, DiskTotal, DiskUsage,
		DiskIOReadBPS, DiskIOWriteBPS, DiskIOBusy,
		NetRxBPS, NetTxBPS, NetRxTotal, NetTxTotal,
	}
}

// IsPercent reports whether the metric is a percentage in the range 0-100.
func IsPercent(name string) bool {
	switch name {
	case CPUUsage, CPUCoreUsage, MemUsage, DiskUsage, DiskIOBusy:
		return true
	}
	return false
}

// Derived by the hub traffic ledger (phase 2, v0.3). Label is always empty.
const (
	TrafficUsed     = "traffic.used"      // bytes used in the current billing cycle
	TrafficQuotaPct = "traffic.quota_pct" // percent of quota used; may exceed 100
	TrafficDaysLeft = "traffic.days_left" // days until the service expires; negative once expired
)
