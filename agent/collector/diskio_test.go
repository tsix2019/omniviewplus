//go:build !ovp_no_diskio

package collector

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/shirou/gopsutil/v4/disk"
)

func testDiskIO(goos string, cur *map[string]disk.IOCountersStat) *diskioCollector {
	return &diskioCollector{
		goos:      goos,
		counters:  func(context.Context) (map[string]disk.IOCountersStat, error) { return *cur, nil },
		wholeDisk: func(name string) bool { return name == "sda" || name == "nvme0n1" },
		prev:      map[string]*ioState{},
	}
}

func TestDiskIORates(t *testing.T) {
	cur := map[string]disk.IOCountersStat{
		"sda":  {ReadBytes: 1000, WriteBytes: 2000, IoTime: 100},
		"sda1": {ReadBytes: 900, WriteBytes: 1900, IoTime: 90},
	}
	c := testDiskIO("linux", &cur)
	first, err := c.Collect(context.Background(), 0, nil)
	if err != nil || len(first) != 0 {
		t.Fatalf("first collection: %v %v, want no samples", first, err)
	}

	cur = map[string]disk.IOCountersStat{
		"sda":  {ReadBytes: 2000, WriteBytes: 2500, IoTime: 5100},
		"sda1": {ReadBytes: 1900, WriteBytes: 2400, IoTime: 5090},
	}
	out, _ := c.Collect(context.Background(), 10*time.Second, nil)
	if len(out) != 3 {
		t.Fatalf("got %d samples, want 3 (whole disk only): %v", len(out), out)
	}
	if v := mustFind(t, out, nameDiskIORead, "sda"); v != 100 {
		t.Errorf("read_bps = %v, want 100", v)
	}
	if v := mustFind(t, out, nameDiskIOWrite, "sda"); v != 50 {
		t.Errorf("write_bps = %v, want 50", v)
	}
	if v := mustFind(t, out, nameDiskIOBusy, "sda"); v != 50 { // 5000ms busy in 10000ms
		t.Errorf("busy = %v, want 50", v)
	}
}

func TestDiskIOCounterResetAndNewDisk(t *testing.T) {
	cur := map[string]disk.IOCountersStat{"sda": {ReadBytes: 5000, WriteBytes: 5000}}
	c := testDiskIO("linux", &cur)
	c.Collect(context.Background(), 0, nil)

	cur = map[string]disk.IOCountersStat{
		"sda":     {ReadBytes: 10, WriteBytes: 6000}, // read counter reset
		"nvme0n1": {ReadBytes: 1, WriteBytes: 1},     // appears for the first time
	}
	out, _ := c.Collect(context.Background(), 10*time.Second, nil)
	if _, ok := find(out, nameDiskIORead, "sda"); ok {
		t.Error("a reset counter must not produce a rate")
	}
	if v := mustFind(t, out, nameDiskIOWrite, "sda"); v != 100 {
		t.Errorf("write_bps = %v, want 100", v)
	}
	if _, ok := find(out, nameDiskIOWrite, "nvme0n1"); ok {
		t.Error("a disk seen for the first time must not produce a rate")
	}
}

func TestDiskIOBusyUnsupported(t *testing.T) {
	for _, goos := range []string{"windows", "darwin"} {
		cur := map[string]disk.IOCountersStat{"sda": {IoTime: 1}}
		c := testDiskIO(goos, &cur)
		c.Collect(context.Background(), 0, nil)
		cur = map[string]disk.IOCountersStat{"sda": {IoTime: 500}}
		out, _ := c.Collect(context.Background(), time.Second, nil)
		if _, ok := find(out, nameDiskIOBusy, "sda"); ok {
			t.Errorf("%s: diskio.busy must not be reported", goos)
		}
		if !reflect.DeepEqual(c.Unsupported(), []string{nameDiskIOBusy}) {
			t.Errorf("%s: Unsupported = %v", goos, c.Unsupported())
		}
	}
	cur := map[string]disk.IOCountersStat{}
	if len(testDiskIO("linux", &cur).Unsupported()) != 0 {
		t.Error("Linux supports diskio.busy")
	}
}

func TestLinuxWholeDisk(t *testing.T) {
	sys := t.TempDir()
	for _, name := range []string{"sda", "nvme0n1", "loop0", "dm-0", "zram0"} {
		if err := os.MkdirAll(filepath.Join(sys, "block", name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	whole := linuxWholeDisk(sys)
	for name, want := range map[string]bool{
		"sda": true, "nvme0n1": true, "sda1": false, "nvme0n1p2": false,
		"loop0": false, "dm-0": false, "zram0": false,
	} {
		if got := whole(name); got != want {
			t.Errorf("wholeDisk(%q) = %v, want %v", name, got, want)
		}
	}
}

func TestDiskIOIsRegistered(t *testing.T) {
	if got := names(Enabled("diskio")); got != "diskio" {
		t.Errorf("Enabled(diskio) = %q", got)
	}
}
