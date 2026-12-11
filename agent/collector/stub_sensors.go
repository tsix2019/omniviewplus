//go:build !linux && !windows

package collector

func init() { Register(unsupportedOnly{name: "sensors", metrics: sensorsMetrics}) }
