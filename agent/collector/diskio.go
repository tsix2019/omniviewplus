//go:build !ovp_no_diskio

package collector

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/shirou/gopsutil/v4/disk"

	"github.com/tsix2019/omniviewplus/proto/validate"
)

type ioState struct{ read, write, busy counter }

type diskioCollector struct {
	goos      string
	counters  func(ctx context.Context) (map[string]disk.IOCountersStat, error)
	wholeDisk func(name string) bool
	prev      map[string]*ioState
}

func init() {
	whole := func(string) bool { return true }
	switch runtime.GOOS {
	case "linux":
		sys := os.Getenv("HOST_SYS") // set when /sys of the host is mounted elsewhere (containers)
		if sys == "" {
			sys = "/sys"
		}
		whole = linuxWholeDisk(sys)
	case "freebsd":
		whole = freebsdWholeDisk
	}
	Register(&diskioCollector{
		goos: runtime.GOOS,
		counters: func(ctx context.Context) (map[string]disk.IOCountersStat, error) {
			return disk.IOCountersWithContext(ctx)
		},
		wholeDisk: whole,
		prev:      map[string]*ioState{},
	})
}

// freebsdDisk matches the disk drivers listed by kern.devstat. Optical
// drives (cd*), CAM pass-through devices (pass*) and memory disks (md*)
// appear there too but are not storage worth charting.
var freebsdDisk = regexp.MustCompile(`^(ada|da|nvd|nda|vtbd|xbd|mmcsd|mfid|mfisyspd|aacd|amrd|ipsd|twed)[0-9]+$`)

func freebsdWholeDisk(name string) bool { return freebsdDisk.MatchString(name) }

// linuxWholeDisk reports whether name is a whole physical disk: it has an
// entry under <sys>/block (partitions do not) and is not a virtual device.
func linuxWholeDisk(sys string) func(string) bool {
	virtual := []string{"loop", "ram", "zram", "dm-", "sr", "fd", "nbd"}
	return func(name string) bool {
		for _, p := range virtual {
			if strings.HasPrefix(name, p) {
				return false
			}
		}
		_, err := os.Stat(filepath.Join(sys, "block", strings.ReplaceAll(name, "/", "!")))
		return err == nil
	}
}

func (c *diskioCollector) Name() string { return "diskio" }

func (c *diskioCollector) busySupported() bool { return c.goos != "windows" && c.goos != "darwin" }

func (c *diskioCollector) Unsupported() []string {
	if c.busySupported() {
		return nil
	}
	return []string{nameDiskIOBusy}
}

func (c *diskioCollector) Collect(ctx context.Context, elapsed time.Duration, out []Sample) ([]Sample, error) {
	stats, err := c.counters(ctx)
	if err != nil {
		return out, err
	}
	devs := make([]string, 0, len(stats))
	for name := range stats {
		if c.wholeDisk(name) {
			devs = append(devs, name)
		}
	}
	sort.Strings(devs)

	// IoTime is in milliseconds, so the busy percentage divides by whole
	// milliseconds; a sub-millisecond interval yields no busy sample.
	elapsedMs := elapsed.Milliseconds()

	for _, name := range devs {
		s := stats[name]
		st := c.prev[name]
		if st == nil {
			st = &ioState{}
			c.prev[name] = st
		}
		label := validate.CleanString(name, maxLabelLen)
		if d, ok := st.read.delta(s.ReadBytes); ok {
			if v, ok := perSecond(d, elapsed); ok {
				out = append(out, Sample{nameDiskIORead, label, v})
			}
		}
		if d, ok := st.write.delta(s.WriteBytes); ok {
			if v, ok := perSecond(d, elapsed); ok {
				out = append(out, Sample{nameDiskIOWrite, label, v})
			}
		}
		if d, ok := st.busy.delta(s.IoTime); ok && c.busySupported() && elapsedMs > 0 {
			out = append(out, Sample{nameDiskIOBusy, label, clampPct(float64(d) / float64(elapsedMs) * 100)})
		}
	}

	for name := range c.prev {
		if _, ok := stats[name]; !ok {
			delete(c.prev, name)
		}
	}
	return out, nil
}
