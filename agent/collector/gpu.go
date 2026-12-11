package collector

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/tsix2019/omniviewplus/agent/execx"
	"github.com/tsix2019/omniviewplus/proto/metrics"
)

var nvidiaArgs = []string{
	"--query-gpu=index,name,utilization.gpu,memory.used,memory.total,temperature.gpu,power.draw",
	"--format=csv,noheader,nounits",
}

// intel_gpu_top never exits on its own; it is sampled for this long.
const intelSampleFor = 1500 * time.Millisecond

var intelArgs = []string{"-J", "-s", "500", "-o", "-"}

type gpuCollector struct {
	deepBase
	ref   refresher
	cache sampleCache

	detect sync.Once
	mu     sync.Mutex
	nvidia bool
	amd    bool
	intel  bool
}

func newGPU() *gpuCollector { return &gpuCollector{} }

func (c *gpuCollector) Name() string { return "gpu" }

func (c *gpuCollector) vendors() (nvidia, amd, intel bool) {
	c.detect.Do(func() {
		o := c.opts()
		c.mu.Lock()
		c.nvidia = o.Runner.Look("nvidia-smi")
		c.amd = len(amdCards(o.SysRoot)) > 0
		c.intel = o.Runner.Look("intel_gpu_top")
		c.mu.Unlock()
	})
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.nvidia, c.amd, c.intel
}

func (c *gpuCollector) Unsupported() []string {
	nvidia, amd, intel := c.vendors()
	switch {
	case nvidia || amd:
		return nil
	case intel:
		return []string{metrics.GPUMemUsed, metrics.GPUMemTotal, metrics.GPUTemp}
	default:
		return gpuMetrics
	}
}

func (c *gpuCollector) Collect(_ context.Context, _ time.Duration, out []Sample) ([]Sample, error) {
	nvidia, amd, intel := c.vendors()
	if !nvidia && !amd && !intel {
		return out, nil
	}
	o := c.opts()
	c.ref.kick(o.Clock, o.Inline, c.refresh)
	return c.cache.appendTo(out), nil
}

func (c *gpuCollector) refresh(ctx context.Context) {
	o := c.opts()
	nvidia, amd, intel := c.vendors()
	var out []Sample
	if nvidia {
		res, err := o.Runner.Run(ctx, "nvidia-smi", nvidiaArgs...)
		switch {
		case errors.Is(err, execx.ErrNotFound):
			c.mu.Lock()
			c.nvidia = false
			c.mu.Unlock()
		case err == nil && res.ExitCode == 0:
			out = append(out, parseNvidiaCSV(res.Stdout)...)
		}
	}
	if amd {
		out = append(out, readAMD(o.SysRoot)...)
	}
	if intel {
		res, err := o.Runner.Sample(ctx, intelSampleFor, "intel_gpu_top", intelArgs...)
		switch {
		case errors.Is(err, execx.ErrNotFound):
			c.mu.Lock()
			c.intel = false
			c.mu.Unlock()
		case err == nil:
			out = append(out, parseIntelTop(res.Stdout)...)
		}
	}
	c.cache.set(out, nil)
}

// shortGPUName drops vendor prefixes so the label stays compact.
func shortGPUName(name string) string {
	name = strings.TrimSpace(name)
	for _, p := range []string{"NVIDIA ", "GeForce "} {
		name = strings.TrimPrefix(name, p)
	}
	return name
}

// parseNvidiaCSV parses "index, name, util, mem.used, mem.total, temp, power"
// rows. Fields that are not numbers ("[N/A]") produce no sample.
func parseNvidiaCSV(b []byte) []Sample {
	var out []Sample
	for _, line := range strings.Split(string(b), "\n") {
		f := strings.Split(line, ",")
		if len(f) != 7 {
			continue
		}
		for i := range f {
			f[i] = strings.TrimSpace(f[i])
		}
		label := clipLabel(f[0] + ":" + shortGPUName(f[1]))
		add := func(metric, raw string, scale float64) {
			v, err := strconv.ParseFloat(raw, 64)
			if err != nil {
				return
			}
			out = append(out, Sample{Metric: metric, Label: label, Value: v * scale})
		}
		add(metrics.GPUUsage, f[2], 1)
		add(metrics.GPUMemUsed, f[3], 1048576)
		add(metrics.GPUMemTotal, f[4], 1048576)
		add(metrics.GPUTemp, f[5], 1)
		add(metrics.GPUPower, f[6], 1)
	}
	return out
}

var drmCardRe = regexp.MustCompile(`^card(\d+)$`)

// amdCards lists /sys/class/drm/cardN directories whose PCI vendor is AMD.
func amdCards(sysRoot string) []string {
	dirs, _ := filepath.Glob(filepath.Join(sysRoot, "class", "drm", "card*"))
	sort.Strings(dirs)
	var out []string
	for _, d := range dirs {
		if !drmCardRe.MatchString(filepath.Base(d)) {
			continue
		}
		if v, ok := readTrim(filepath.Join(d, "device", "vendor")); ok && strings.EqualFold(v, "0x1002") {
			out = append(out, d)
		}
	}
	return out
}

func readAMD(sysRoot string) []Sample {
	var out []Sample
	for _, d := range amdCards(sysRoot) {
		label := drmCardRe.FindStringSubmatch(filepath.Base(d))[1] + ":Radeon"
		dev := filepath.Join(d, "device")
		add := func(metric, path string, div float64) bool {
			v, ok := readNum(path)
			if ok {
				out = append(out, Sample{Metric: metric, Label: label, Value: v / div})
			}
			return ok
		}
		add(metrics.GPUUsage, filepath.Join(dev, "gpu_busy_percent"), 1)
		add(metrics.GPUMemUsed, filepath.Join(dev, "mem_info_vram_used"), 1)
		add(metrics.GPUMemTotal, filepath.Join(dev, "mem_info_vram_total"), 1)
		hw, _ := filepath.Glob(filepath.Join(dev, "hwmon", "hwmon*"))
		if len(hw) > 0 {
			sort.Strings(hw)
			add(metrics.GPUTemp, filepath.Join(hw[0], "temp1_input"), 1000)
			if !add(metrics.GPUPower, filepath.Join(hw[0], "power1_average"), 1e6) {
				add(metrics.GPUPower, filepath.Join(hw[0], "power1_input"), 1e6)
			}
		}
	}
	return out
}

// lastJSONObject returns the last complete top-level {...} object in a
// stream such as `[ {...}, {...}, {"trunc` produced by a killed process.
func lastJSONObject(b []byte) []byte {
	depth, start := 0, -1
	inStr, esc := false, false
	var last []byte
	for i, ch := range b {
		if inStr {
			switch {
			case esc:
				esc = false
			case ch == '\\':
				esc = true
			case ch == '"':
				inStr = false
			}
			continue
		}
		switch ch {
		case '"':
			inStr = true
		case '{':
			if depth == 0 {
				start = i
			}
			depth++
		case '}':
			if depth > 0 {
				depth--
				if depth == 0 && start >= 0 {
					last = b[start : i+1]
				}
			}
		}
	}
	return last
}

// parseIntelTop extracts usage (busiest engine) and power from the last
// complete sample of `intel_gpu_top -J` output.
func parseIntelTop(b []byte) []Sample {
	obj := lastJSONObject(b)
	if obj == nil {
		return nil
	}
	var v struct {
		Engines map[string]struct {
			Busy float64 `json:"busy"`
		} `json:"engines"`
		Power *struct {
			GPU   *float64 `json:"GPU"`
			Value *float64 `json:"value"`
		} `json:"power"`
	}
	if err := json.Unmarshal(obj, &v); err != nil || len(v.Engines) == 0 {
		return nil
	}
	busy := 0.0
	for _, e := range v.Engines {
		if e.Busy > busy {
			busy = e.Busy
		}
	}
	const label = "0:Intel"
	out := []Sample{{Metric: metrics.GPUUsage, Label: label, Value: busy}}
	if v.Power != nil {
		switch {
		case v.Power.GPU != nil:
			out = append(out, Sample{Metric: metrics.GPUPower, Label: label, Value: *v.Power.GPU})
		case v.Power.Value != nil:
			out = append(out, Sample{Metric: metrics.GPUPower, Label: label, Value: *v.Power.Value})
		}
	}
	return out
}
