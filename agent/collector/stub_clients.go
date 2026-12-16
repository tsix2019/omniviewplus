//go:build !linux && !ovp_no_router

package collector

import "github.com/tsix2019/omniviewplus/proto/metrics"

// Per-client traffic needs nlbwmon, which only exists on Linux (OpenWrt).
func init() {
	Register(unsupportedOnly{name: "clients", metrics: metrics.ClientNames(), why: "only available on Linux (OpenWrt)"})
}
