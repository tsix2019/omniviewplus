//go:build !ovp_no_disk

package collector

import (
	"context"
	"errors"
	"fmt"
	"os"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/shirou/gopsutil/v4/disk"

	"github.com/tsix2019/omniviewplus/proto/validate"
)

// pseudoFS lists filesystem types that are not real storage.
var pseudoFS = map[string]bool{
	"tmpfs": true, "devtmpfs": true, "overlay": true, "overlayfs": true, "aufs": true,
	"squashfs": true, "ramfs": true, "rootfs": true, "proc": true, "sysfs": true,
	"devfs": true, "devpts": true, "cgroup": true, "cgroup2": true, "autofs": true,
	"debugfs": true, "tracefs": true, "securityfs": true, "pstore": true, "bpf": true,
	"configfs": true, "fusectl": true, "hugetlbfs": true, "mqueue": true,
	"binfmt_misc": true, "nsfs": true, "efivarfs": true, "rpc_pipefs": true,
	"selinuxfs": true, "fuse.lxcfs": true, "iso9660": true, "udf": true, "none": true,
}

func realFS(fstype string) bool {
	return fstype != "" && !pseudoFS[strings.ToLower(fstype)]
}

// skipMount hides macOS system volumes that only duplicate the main container.
func skipMount(goos, mountpoint string) bool {
	if goos != "darwin" {
		return false
	}
	return strings.HasPrefix(mountpoint, "/System/Volumes/") && mountpoint != "/System/Volumes/Data"
}

type diskCollector struct {
	goos string
	// root is where the host's / is mounted when the agent runs in a
	// container (HOST_ROOT), or "" on the host itself. Mountpoints come from
	// the host's mountinfo, so they are host paths: statfs needs root in
	// front of them, while the label stays the host path.
	root       string
	partitions func(ctx context.Context) ([]disk.PartitionStat, error)
	usage      func(ctx context.Context, path string) (*disk.UsageStat, error)
}

func init() {
	Register(&diskCollector{
		goos: runtime.GOOS,
		root: hostRoot(runtime.GOOS, os.Getenv("HOST_ROOT")),
		partitions: func(ctx context.Context) ([]disk.PartitionStat, error) {
			return disk.PartitionsWithContext(ctx, false)
		},
		usage: disk.UsageWithContext,
	})
}

// hostRoot returns the HOST_ROOT prefix to use on goos. Only Linux
// containers mount the host's root elsewhere; "" and "/" mean no prefix.
func hostRoot(goos, v string) string {
	if goos != "linux" {
		return ""
	}
	return strings.TrimRight(v, "/")
}

// statfsPath returns the path to statfs for a host mountpoint.
func (d *diskCollector) statfsPath(mountpoint string) string {
	if d.root == "" {
		return mountpoint
	}
	if mountpoint == "/" {
		return d.root
	}
	return d.root + mountpoint
}

func (d *diskCollector) Name() string          { return "disk" }
func (d *diskCollector) Unsupported() []string { return nil }

func (d *diskCollector) Collect(ctx context.Context, _ time.Duration, out []Sample) ([]Sample, error) {
	parts, err := d.partitions(ctx)
	if err != nil && len(parts) == 0 {
		return out, err
	}
	// Shortest mountpoint first, so a device mounted in several places is
	// reported under its most natural path.
	sort.SliceStable(parts, func(i, j int) bool {
		a, b := parts[i].Mountpoint, parts[j].Mountpoint
		if len(a) != len(b) {
			return len(a) < len(b)
		}
		return a < b
	})

	var errs []error
	seen := map[string]bool{}
	for _, p := range parts {
		if !realFS(p.Fstype) || skipMount(d.goos, p.Mountpoint) {
			continue
		}
		if p.Device != "" && seen[p.Device] {
			continue
		}
		u, err := d.usage(ctx, d.statfsPath(p.Mountpoint))
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", p.Mountpoint, err))
			continue
		}
		// Only a mount that could be read stands for its device, so a
		// failed one does not hide the device's other mounts.
		if p.Device != "" {
			seen[p.Device] = true
		}
		if u.Total == 0 {
			continue
		}
		label := validate.CleanString(p.Mountpoint, maxLabelLen)
		out = append(out,
			Sample{nameDiskUsed, label, float64(u.Used)},
			Sample{nameDiskTotal, label, float64(u.Total)},
			Sample{nameDiskUsage, label, clampPct(u.UsedPercent)})
	}
	return out, errors.Join(errs...)
}
