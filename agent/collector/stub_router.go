//go:build !linux && !ovp_no_router

package collector

import "github.com/tsix2019/omniviewplus/proto/metrics"

// The router collector is built only on Linux (decision P3-a). Elsewhere a
// stub reports its metrics as unsupported, as on a Linux host without ubus.
func init() {
	Register(unsupportedOnly{name: "router", metrics: metrics.Router(), why: "only available on Linux (OpenWrt)"})
}
