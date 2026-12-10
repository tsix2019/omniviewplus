package collector

import "github.com/tsix2019/omniviewplus/proto/metrics"

// Metric names emitted by this package: short local aliases for the
// constants of proto/metrics (spec section 19.1).
const (
	nameCPUUsage     = metrics.CPUUsage
	nameCPUCoreUsage = metrics.CPUCoreUsage
	nameMemUsed      = metrics.MemUsed
	nameMemTotal     = metrics.MemTotal
	nameMemUsage     = metrics.MemUsage
	nameSwapUsed     = metrics.SwapUsed
	nameSwapTotal    = metrics.SwapTotal
	nameLoad1        = metrics.Load1
	nameLoad5        = metrics.Load5
	nameLoad15       = metrics.Load15
	nameUptime       = metrics.Uptime
	nameDiskUsed     = metrics.DiskUsed
	nameDiskTotal    = metrics.DiskTotal
	nameDiskUsage    = metrics.DiskUsage
	nameDiskIORead   = metrics.DiskIOReadBPS
	nameDiskIOWrite  = metrics.DiskIOWriteBPS
	nameDiskIOBusy   = metrics.DiskIOBusy
	nameNetRx        = metrics.NetRxBPS
	nameNetTx        = metrics.NetTxBPS
	nameNetRxTotal   = metrics.NetRxTotal
	nameNetTxTotal   = metrics.NetTxTotal
)

var allNames = []string{
	nameCPUUsage, nameCPUCoreUsage, nameMemUsed, nameMemTotal, nameMemUsage,
	nameSwapUsed, nameSwapTotal, nameLoad1, nameLoad5, nameLoad15, nameUptime,
	nameDiskUsed, nameDiskTotal, nameDiskUsage,
	nameDiskIORead, nameDiskIOWrite, nameDiskIOBusy,
	nameNetRx, nameNetTx, nameNetRxTotal, nameNetTxTotal,
}

// maxLabelLen is the label length limit of spec section 5.
const maxLabelLen = metrics.MaxLabelLen
