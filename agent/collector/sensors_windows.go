//go:build windows

package collector

import (
	"context"
	"sync"
	"time"

	"github.com/shirou/gopsutil/v4/sensors"

	"github.com/tsix2019/omniviewplus/proto/metrics"
)

// winSensors reads ACPI thermal zones through WMI
// (root/wmi, MSAcpi_ThermalZoneTemperature) via gopsutil. Fan speed is not
// available on Windows without vendor drivers.
type winSensors struct {
	detect sync.Once
	unsup  []string
}

func (c *winSensors) Name() string { return "sensors" }

func (c *winSensors) read(ctx context.Context) []Sample {
	// gopsutil may return partial results together with a warnings error.
	stats, _ := sensors.TemperaturesWithContext(ctx)
	var out []Sample
	for _, s := range stats {
		if s.Temperature < -50 || s.Temperature > 200 {
			continue
		}
		out = append(out, Sample{Metric: metrics.TempCelsius, Label: clipLabel(s.SensorKey), Value: s.Temperature})
	}
	return out
}

func (c *winSensors) Unsupported() []string {
	c.detect.Do(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		c.unsup = []string{metrics.FanRPM}
		if len(c.read(ctx)) == 0 {
			c.unsup = []string{metrics.TempCelsius, metrics.FanRPM}
		}
	})
	return c.unsup
}

func (c *winSensors) Collect(ctx context.Context, _ time.Duration, out []Sample) ([]Sample, error) {
	if len(c.Unsupported()) == 2 {
		return out, nil
	}
	return append(out, c.read(ctx)...), nil
}

func init() { Register(&winSensors{}) }
