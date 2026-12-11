package collector

import (
	"context"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/tsix2019/omniviewplus/agent/execx/execxtest"
	"github.com/tsix2019/omniviewplus/proto/metrics"
)

const (
	nvidiaCmd = "nvidia-smi --query-gpu=index,name,utilization.gpu,memory.used,memory.total,temperature.gpu,power.draw --format=csv,noheader,nounits"
	intelCmd  = "intel_gpu_top -J -s 500 -o -"
)

func newTestGPU(r *execxtest.Fake, sysRoot string) *gpuCollector {
	c := newGPU()
	c.preset = &DeepOptions{Runner: r, Clock: testClock(), SysRoot: filepath.Join("testdata", "sysfs", sysRoot), Inline: true}
	return c
}

func TestParseNvidiaCSV(t *testing.T) {
	out := parseNvidiaCSV([]byte(fixture(t, "nvidia-smi.csv")))
	if got := sampleValue(t, out, metrics.GPUUsage, "0:RTX 3080"); got != 37 {
		t.Errorf("usage = %v", got)
	}
	if got := sampleValue(t, out, metrics.GPUMemUsed, "0:RTX 3080"); got != 2143*1048576 {
		t.Errorf("mem_used = %v", got)
	}
	if got := sampleValue(t, out, metrics.GPUMemTotal, "0:RTX 3080"); got != 10240*1048576 {
		t.Errorf("mem_total = %v", got)
	}
	if got := sampleValue(t, out, metrics.GPUTemp, "0:RTX 3080"); got != 54 {
		t.Errorf("temp = %v", got)
	}
	if got := sampleValue(t, out, metrics.GPUPower, "0:RTX 3080"); !near(got, 112.35) {
		t.Errorf("power = %v", got)
	}
	if got := sampleValue(t, out, metrics.GPUUsage, "1:Tesla T4"); got != 0 {
		t.Errorf("idle GPU usage = %v, want 0 (must be reported)", got)
	}
	if hasSample(out, metrics.GPUPower, "1:Tesla T4") {
		t.Error("[N/A] power must not produce a sample")
	}
	if len(out) != 9 {
		t.Errorf("len = %d, want 9", len(out))
	}
}

func TestGPUCollectorNvidia(t *testing.T) {
	r := execxtest.New()
	r.Set(nvidiaCmd, fixture(t, "nvidia-smi.csv"), 0)
	c := newTestGPU(r, "empty")
	if u := c.Unsupported(); len(u) != 0 {
		t.Fatalf("Unsupported = %v", u)
	}
	out, err := c.Collect(context.Background(), 0, nil)
	if err != nil || len(out) != 9 {
		t.Fatalf("Collect = %d samples, %v", len(out), err)
	}
}

func TestGPUCollectorAMD(t *testing.T) {
	c := newTestGPU(execxtest.New(), "amdgpu")
	if u := c.Unsupported(); len(u) != 0 {
		t.Fatalf("Unsupported = %v", u)
	}
	out, _ := c.Collect(context.Background(), 0, nil)
	want := map[string]float64{
		metrics.GPUUsage: 23, metrics.GPUMemUsed: 1073741824, metrics.GPUMemTotal: 8589934592,
		metrics.GPUTemp: 62, metrics.GPUPower: 85,
	}
	for m, w := range want {
		if got := sampleValue(t, out, m, "1:Radeon"); !near(got, w) {
			t.Errorf("%s = %v, want %v", m, got, w)
		}
	}
	if len(out) != 5 {
		t.Errorf("len = %d, want 5 (Intel card0 and connector dirs must be ignored): %v", len(out), out)
	}
}

func TestGPUCollectorIntel(t *testing.T) {
	r := execxtest.New()
	r.Set(intelCmd, fixture(t, "intel_gpu_top.json"), -1)
	c := newTestGPU(r, "empty")
	want := []string{metrics.GPUMemUsed, metrics.GPUMemTotal, metrics.GPUTemp}
	if u := c.Unsupported(); !reflect.DeepEqual(u, want) {
		t.Fatalf("Unsupported = %v, want %v", u, want)
	}
	out, _ := c.Collect(context.Background(), 0, nil)
	if got := sampleValue(t, out, metrics.GPUUsage, "0:Intel"); !near(got, 27.4) {
		t.Errorf("usage = %v, want the busiest engine of the last complete sample (27.4)", got)
	}
	if got := sampleValue(t, out, metrics.GPUPower, "0:Intel"); !near(got, 1.84) {
		t.Errorf("power = %v", got)
	}
}

func TestParseIntelTopOldPowerFormat(t *testing.T) {
	out := parseIntelTop([]byte(`[{"power":{"value":3.5,"unit":"W"},"engines":{"Render/3D":{"busy":12.5}}}`))
	if got := sampleValue(t, out, metrics.GPUPower, "0:Intel"); !near(got, 3.5) {
		t.Errorf("power = %v", got)
	}
	if got := sampleValue(t, out, metrics.GPUUsage, "0:Intel"); !near(got, 12.5) {
		t.Errorf("usage = %v", got)
	}
	if out := parseIntelTop([]byte(`[{"engines":`)); out != nil {
		t.Errorf("incomplete output must yield nothing, got %v", out)
	}
}

func TestGPUCollectorNone(t *testing.T) {
	c := newTestGPU(execxtest.New(), "empty")
	if u := c.Unsupported(); !reflect.DeepEqual(u, gpuMetrics) {
		t.Fatalf("Unsupported = %v, want all", u)
	}
	out, err := c.Collect(context.Background(), 0, nil)
	if err != nil || len(out) != 0 {
		t.Fatalf("Collect = %v, %v", out, err)
	}
}

func TestGPUCollectorCommandDisappears(t *testing.T) {
	r := execxtest.New()
	r.Set(nvidiaCmd, fixture(t, "nvidia-smi.csv"), 0)
	c := newTestGPU(r, "empty")
	if out, _ := c.Collect(context.Background(), 0, nil); len(out) != 9 {
		t.Fatalf("first Collect = %d samples", len(out))
	}
	r.SetMissing("nvidia-smi")
	if out, _ := c.Collect(context.Background(), 0, nil); len(out) != 0 {
		t.Fatalf("stale samples returned after the command disappeared: %v", out)
	}
	if u := c.Unsupported(); !reflect.DeepEqual(u, gpuMetrics) {
		t.Fatalf("Unsupported = %v, want all after the command disappeared", u)
	}
}
