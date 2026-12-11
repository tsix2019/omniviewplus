package collector

import (
	"context"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/tsix2019/omniviewplus/proto/metrics"
)

func newTestSensors(root string) *sensorsCollector {
	c := &sensorsCollector{}
	c.preset = &DeepOptions{SysRoot: filepath.Join("testdata", "sysfs", root)}
	return c
}

func TestSensorsHwmon(t *testing.T) {
	c := newTestSensors("pc")
	if u := c.Unsupported(); len(u) != 0 {
		t.Fatalf("Unsupported = %v, want none", u)
	}
	out, err := c.Collect(context.Background(), 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	temps := map[string]float64{
		"coretemp/Package id 0": 45,
		"coretemp/Core 0":       43,
		"nct6798/temp1":         38.5,
		"nvme/Composite":        36.85,
		"nvme#2/Composite":      41.85,
	}
	for label, want := range temps {
		if got := sampleValue(t, out, metrics.TempCelsius, label); !near(got, want) {
			t.Errorf("temp %q = %v, want %v", label, got, want)
		}
	}
	if got := sampleValue(t, out, metrics.FanRPM, "nct6798/fan1"); got != 1180 {
		t.Errorf("fan1 = %v", got)
	}
	if got := sampleValue(t, out, metrics.FanRPM, "nct6798/fan2"); got != 0 {
		t.Errorf("fan2 = %v (a stopped fan must be reported as 0)", got)
	}
	if hasSample(out, metrics.TempCelsius, "nct6798/temp2") {
		t.Error("bogus 255°C reading was not discarded")
	}
	if len(out) != 7 {
		t.Errorf("len(out) = %d, want 7: %v", len(out), out)
	}
}

func TestSensorsThermalZoneFallback(t *testing.T) {
	c := newTestSensors("sbc")
	if u := c.Unsupported(); !reflect.DeepEqual(u, []string{metrics.FanRPM}) {
		t.Fatalf("Unsupported = %v, want [fan.rpm]", u)
	}
	out, _ := c.Collect(context.Background(), 0, nil)
	if got := sampleValue(t, out, metrics.TempCelsius, "thermal/cpu-thermal"); !near(got, 51.234) {
		t.Errorf("temp = %v", got)
	}
	if len(out) != 1 {
		t.Errorf("len(out) = %d, want 1", len(out))
	}
}

func TestSensorsNothingFound(t *testing.T) {
	c := newTestSensors("empty")
	if u := c.Unsupported(); !reflect.DeepEqual(u, sensorsMetrics) {
		t.Fatalf("Unsupported = %v, want %v", u, sensorsMetrics)
	}
	out, err := c.Collect(context.Background(), 0, []Sample{{Metric: "keep"}})
	if err != nil || len(out) != 1 {
		t.Fatalf("Collect = %v, %v; existing samples must be preserved and nothing added", out, err)
	}
}
