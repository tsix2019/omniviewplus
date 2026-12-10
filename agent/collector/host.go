//go:build !ovp_no_host

package collector

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"strconv"
	"time"

	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/host"
	"github.com/shirou/gopsutil/v4/load"
	"github.com/shirou/gopsutil/v4/mem"
)

// maxCores is the limit above which per-core usage is not reported.
const maxCores = 64

type cpuTick struct{ total, idle float64 }

type hostCollector struct {
	goos   string
	times  func(ctx context.Context) ([]cpu.TimesStat, error) // one entry per logical CPU
	vmem   func(ctx context.Context) (*mem.VirtualMemoryStat, error)
	swap   func(ctx context.Context) (*mem.SwapMemoryStat, error)
	load   func(ctx context.Context) (*load.AvgStat, error)
	uptime func(ctx context.Context) (uint64, error)
	prev   []cpuTick
}

func init() {
	Register(&hostCollector{
		goos:   runtime.GOOS,
		times:  func(ctx context.Context) ([]cpu.TimesStat, error) { return cpu.TimesWithContext(ctx, true) },
		vmem:   mem.VirtualMemoryWithContext,
		swap:   mem.SwapMemoryWithContext,
		load:   load.AvgWithContext,
		uptime: host.UptimeWithContext,
	})
}

func (h *hostCollector) Name() string { return "host" }

func (h *hostCollector) Unsupported() []string {
	if h.goos == "windows" {
		return []string{nameLoad1, nameLoad5, nameLoad15}
	}
	return nil
}

func (h *hostCollector) Collect(ctx context.Context, _ time.Duration, out []Sample) ([]Sample, error) {
	var errs []error

	if ts, err := h.times(ctx); err != nil {
		errs = append(errs, fmt.Errorf("cpu: %w", err))
	} else {
		out = h.cpu(ts, out)
	}

	if vm, err := h.vmem(ctx); err != nil {
		errs = append(errs, fmt.Errorf("mem: %w", err))
	} else {
		out = append(out,
			Sample{nameMemUsed, "", float64(vm.Used)},
			Sample{nameMemTotal, "", float64(vm.Total)},
			Sample{nameMemUsage, "", clampPct(vm.UsedPercent)})
	}

	if sm, err := h.swap(ctx); err != nil {
		errs = append(errs, fmt.Errorf("swap: %w", err))
	} else {
		out = append(out,
			Sample{nameSwapUsed, "", float64(sm.Used)},
			Sample{nameSwapTotal, "", float64(sm.Total)})
	}

	if h.goos != "windows" {
		if la, err := h.load(ctx); err != nil {
			errs = append(errs, fmt.Errorf("load: %w", err))
		} else {
			out = append(out,
				Sample{nameLoad1, "", la.Load1},
				Sample{nameLoad5, "", la.Load5},
				Sample{nameLoad15, "", la.Load15})
		}
	}

	if up, err := h.uptime(ctx); err != nil {
		errs = append(errs, fmt.Errorf("uptime: %w", err))
	} else {
		out = append(out, Sample{nameUptime, "", float64(up)})
	}

	return out, errors.Join(errs...)
}

// cpu turns per-CPU tick counters into usage percentages using the delta
// against the previous call. The first call only records the counters.
func (h *hostCollector) cpu(ts []cpu.TimesStat, out []Sample) []Sample {
	cur := make([]cpuTick, len(ts))
	for i, t := range ts {
		cur[i] = cpuTick{
			total: t.User + t.System + t.Idle + t.Nice + t.Iowait + t.Irq + t.Softirq + t.Steal,
			idle:  t.Idle + t.Iowait,
		}
	}
	prev := h.prev
	h.prev = cur
	if len(cur) == 0 || len(prev) != len(cur) {
		return out
	}

	var sumTotal, sumIdle float64
	for i := range cur {
		dTotal := cur[i].total - prev[i].total
		dIdle := cur[i].idle - prev[i].idle
		sumTotal += dTotal
		sumIdle += dIdle
		if len(cur) <= maxCores && dTotal > 0 {
			out = append(out, Sample{nameCPUCoreUsage, strconv.Itoa(i), clampPct((dTotal - dIdle) / dTotal * 100)})
		}
	}
	if sumTotal > 0 {
		out = append(out, Sample{nameCPUUsage, "", clampPct((sumTotal - sumIdle) / sumTotal * 100)})
	}
	return out
}
