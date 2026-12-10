//go:build !ovp_no_host

package collector

import (
	"context"
	"errors"
	"reflect"
	"strconv"
	"testing"
	"time"

	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/load"
	"github.com/shirou/gopsutil/v4/mem"
)

func tick(busy, idle float64) cpu.TimesStat { return cpu.TimesStat{User: busy, Idle: idle} }

func testHost(goos string, ticks *[]cpu.TimesStat) *hostCollector {
	return &hostCollector{
		goos:  goos,
		times: func(context.Context) ([]cpu.TimesStat, error) { return *ticks, nil },
		vmem: func(context.Context) (*mem.VirtualMemoryStat, error) {
			return &mem.VirtualMemoryStat{Total: 1000, Used: 250, UsedPercent: 25}, nil
		},
		swap: func(context.Context) (*mem.SwapMemoryStat, error) {
			return &mem.SwapMemoryStat{Total: 400, Used: 100}, nil
		},
		load:   func(context.Context) (*load.AvgStat, error) { return &load.AvgStat{Load1: 1, Load5: 2, Load15: 3}, nil },
		uptime: func(context.Context) (uint64, error) { return 3600, nil },
	}
}

func TestHostCPUFromTickDeltas(t *testing.T) {
	ticks := []cpu.TimesStat{tick(100, 900), tick(200, 800)}
	h := testHost("linux", &ticks)
	ctx := context.Background()

	first, err := h.Collect(ctx, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := find(first, nameCPUUsage, ""); ok {
		t.Error("the first collection must not report cpu.usage")
	}

	// core 0: +50 busy, +50 idle -> 50%; core 1: +100 busy, +0 idle -> 100%; total 150/200 -> 75%
	ticks = []cpu.TimesStat{tick(150, 950), tick(300, 800)}
	second, err := h.Collect(ctx, 30*time.Second, nil)
	if err != nil {
		t.Fatal(err)
	}
	if v := mustFind(t, second, nameCPUUsage, ""); v != 75 {
		t.Errorf("cpu.usage = %v, want 75", v)
	}
	if v := mustFind(t, second, nameCPUCoreUsage, "0"); v != 50 {
		t.Errorf("core 0 = %v, want 50", v)
	}
	if v := mustFind(t, second, nameCPUCoreUsage, "1"); v != 100 {
		t.Errorf("core 1 = %v, want 100", v)
	}
}

func TestHostMemSwapLoadUptime(t *testing.T) {
	ticks := []cpu.TimesStat{tick(1, 1)}
	out, err := testHost("linux", &ticks).Collect(context.Background(), 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]float64{
		nameMemUsed: 250, nameMemTotal: 1000, nameMemUsage: 25,
		nameSwapUsed: 100, nameSwapTotal: 400,
		nameLoad1: 1, nameLoad5: 2, nameLoad15: 3, nameUptime: 3600,
	}
	for metric, v := range want {
		if got := mustFind(t, out, metric, ""); got != v {
			t.Errorf("%s = %v, want %v", metric, got, v)
		}
	}
}

func TestHostSkipsPerCoreAbove64(t *testing.T) {
	mk := func(busy float64) []cpu.TimesStat {
		ts := make([]cpu.TimesStat, 65)
		for i := range ts {
			ts[i] = tick(busy, 100)
		}
		return ts
	}
	ticks := mk(0)
	h := testHost("linux", &ticks)
	h.Collect(context.Background(), 0, nil)
	ticks = mk(100)
	out, _ := h.Collect(context.Background(), time.Second, nil)
	if v := mustFind(t, out, nameCPUUsage, ""); v != 100 {
		t.Errorf("cpu.usage = %v, want 100", v)
	}
	for i := 0; i < 65; i++ {
		if _, ok := find(out, nameCPUCoreUsage, strconv.Itoa(i)); ok {
			t.Fatal("cpu.core.usage must not be reported above 64 cores")
		}
	}
}

func TestHostWindowsHasNoLoad(t *testing.T) {
	ticks := []cpu.TimesStat{tick(1, 1)}
	h := testHost("windows", &ticks)
	out, _ := h.Collect(context.Background(), 0, nil)
	if _, ok := find(out, nameLoad1, ""); ok {
		t.Error("load.1 must not be reported on Windows")
	}
	if want := []string{nameLoad1, nameLoad5, nameLoad15}; !reflect.DeepEqual(h.Unsupported(), want) {
		t.Errorf("Unsupported = %v, want %v", h.Unsupported(), want)
	}
	if len(testHost("linux", &ticks).Unsupported()) != 0 {
		t.Error("Linux supports every host metric")
	}
}

func TestHostPartialFailure(t *testing.T) {
	ticks := []cpu.TimesStat{tick(1, 1)}
	h := testHost("linux", &ticks)
	h.vmem = func(context.Context) (*mem.VirtualMemoryStat, error) { return nil, errors.New("no meminfo") }
	out, err := h.Collect(context.Background(), 0, nil)
	if err == nil {
		t.Error("the memory failure must be reported")
	}
	if _, ok := find(out, nameUptime, ""); !ok {
		t.Error("uptime must still be collected when memory fails")
	}
	if _, ok := find(out, nameMemTotal, ""); ok {
		t.Error("mem.total must be absent when memory fails")
	}
}

func TestHostIsRegistered(t *testing.T) {
	if got := names(Enabled("host")); got != "host" {
		t.Errorf("Enabled(host) = %q", got)
	}
}
