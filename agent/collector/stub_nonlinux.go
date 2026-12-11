//go:build !linux && !ovp_lite

package collector

// pools, containers and services are Linux-only.
func init() {
	Register(unsupportedOnly{name: "pools", metrics: poolsMetrics})
	Register(unsupportedOnly{name: "containers", metrics: containersMetrics})
	Register(unsupportedOnly{name: "services", metrics: servicesMetrics})
}
