package collector

import (
	"context"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/tsix2019/omniviewplus/proto/metrics"
)

// sensorsCollector reads temperatures and fan speeds from Linux sysfs.
// Reading sysfs is cheap, so it collects synchronously on every report.
type sensorsCollector struct {
	deepBase
	detect sync.Once
	unsup  []string
}

func (c *sensorsCollector) Name() string { return "sensors" }

func (c *sensorsCollector) read() []Sample {
	root := c.opts().SysRoot
	out := readHwmon(root)
	for _, s := range out {
		if s.Metric == metrics.TempCelsius {
			return out
		}
	}
	// Many ARM boards expose temperatures only as thermal zones.
	return append(out, readThermalZones(root)...)
}

func (c *sensorsCollector) Unsupported() []string {
	c.detect.Do(func() {
		temp, fan := false, false
		for _, s := range c.read() {
			switch s.Metric {
			case metrics.TempCelsius:
				temp = true
			case metrics.FanRPM:
				fan = true
			}
		}
		if !temp {
			c.unsup = append(c.unsup, metrics.TempCelsius)
		}
		if !fan {
			c.unsup = append(c.unsup, metrics.FanRPM)
		}
	})
	return c.unsup
}

func (c *sensorsCollector) Collect(_ context.Context, _ time.Duration, out []Sample) ([]Sample, error) {
	return append(out, c.read()...), nil
}

// numbered returns name for the first occurrence and name#2, name#3… after.
func numbered(seen map[string]int, name string) string {
	seen[name]++
	if n := seen[name]; n > 1 {
		return fmt.Sprintf("%s#%d", name, n)
	}
	return name
}

func readHwmon(sysRoot string) []Sample {
	dirs, _ := filepath.Glob(filepath.Join(sysRoot, "class", "hwmon", "hwmon*"))
	sort.Strings(dirs)
	seen := map[string]int{}
	var out []Sample
	for _, dir := range dirs {
		chip, ok := readTrim(filepath.Join(dir, "name"))
		if !ok || chip == "" {
			chip = filepath.Base(dir)
		}
		chip = numbered(seen, chip)
		out = appendHwmonInputs(out, dir, chip, "temp", metrics.TempCelsius, 1000)
		out = appendHwmonInputs(out, dir, chip, "fan", metrics.FanRPM, 1)
	}
	return out
}

func appendHwmonInputs(out []Sample, dir, chip, prefix, metric string, div float64) []Sample {
	files, _ := filepath.Glob(filepath.Join(dir, prefix+"*_input"))
	sort.Strings(files)
	for _, f := range files {
		raw, ok := readNum(f)
		if !ok {
			continue // sensors that are present but unreadable return an I/O error
		}
		v := raw / div
		if metric == metrics.TempCelsius && (v < -50 || v > 200) {
			continue // unconnected probe
		}
		base := strings.TrimSuffix(filepath.Base(f), "_input")
		label, ok := readTrim(filepath.Join(dir, base+"_label"))
		if !ok || label == "" {
			label = base
		}
		out = append(out, Sample{Metric: metric, Label: clipLabel(chip + "/" + label), Value: v})
	}
	return out
}

func readThermalZones(sysRoot string) []Sample {
	dirs, _ := filepath.Glob(filepath.Join(sysRoot, "class", "thermal", "thermal_zone*"))
	sort.Strings(dirs)
	seen := map[string]int{}
	var out []Sample
	for _, dir := range dirs {
		raw, ok := readNum(filepath.Join(dir, "temp"))
		if !ok {
			continue
		}
		v := raw / 1000
		if v < -50 || v > 200 {
			continue
		}
		typ, ok := readTrim(filepath.Join(dir, "type"))
		if !ok || typ == "" {
			typ = filepath.Base(dir)
		}
		out = append(out, Sample{Metric: metrics.TempCelsius, Label: clipLabel("thermal/" + numbered(seen, typ)), Value: v})
	}
	return out
}
