package statuspage

import "github.com/tsix2019/omniviewplus/hub/store"

// DeviceUptime is the availability algorithm of the public status pages,
// exported so that the periodic reports (hub/report) use exactly the same
// numbers: the share of [fromMS, toMS) the device was not offline, as a
// percentage floored to two decimals; the window starts no earlier than
// createdAt; nil when the device did not exist during the window.
func DeviceUptime(down []store.DownInterval, createdAt, fromMS, toMS int64) *float64 {
	return deviceUptime(down, createdAt, fromMS, toMS)
}
