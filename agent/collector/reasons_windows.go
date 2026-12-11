//go:build windows

package collector

var _ Explainer = (*winSensors)(nil)

func (c *winSensors) UnsupportedReason() string {
	if len(c.Unsupported()) == 2 {
		return "Windows reports no ACPI thermal zone through WMI (often needs administrator rights); fan speed needs vendor drivers"
	}
	return "fan speed is not available on Windows without vendor drivers"
}
