//go:build ovp_lite

package collector

// The low-resource build leaves out the heavier collectors. Stubs keep the
// panel honest: their metrics show up as "unsupported".
func init() {
	Register(unsupportedOnly{name: "gpu", metrics: gpuMetrics})
	Register(unsupportedOnly{name: "smart", metrics: smartMetrics})
	Register(unsupportedOnly{name: "pools", metrics: poolsMetrics})
	Register(unsupportedOnly{name: "containers", metrics: containersMetrics})
	Register(unsupportedOnly{name: "services", metrics: servicesMetrics})
}
