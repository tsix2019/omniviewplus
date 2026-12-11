//go:build linux

package collector

// Windows registers its WMI collector in sensors_windows.go; other platforms
// get the stub from stub_sensors.go.
func init() { Register(&sensorsCollector{}) }
