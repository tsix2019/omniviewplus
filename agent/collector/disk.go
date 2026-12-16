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
	"sync"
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
	// FreeBSD: descriptor, process and Linux-emulation filesystems, message
	// queues, and nullfs re-mounts that would count a filesystem twice.
	"fdescfs": true, "procfs": true, "linprocfs": true, "linsysfs": true,
	"nullfs": true, "mqueuefs": true,
}

// FUSE filesystems other than the listed ones (sshfs, rclone, s3fs, ...) count
// as real storage and are collected. A hung FUSE daemon can block statfs
// indefinitely, which is why the calls run under a timeout and one at a time
// per path (see statfsTimeout).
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
	// timeout bounds the statfs calls of one collection together.
	timeout time.Duration

	mu       sync.Mutex
	inflight map[string]bool // statfs paths whose call has not returned yet
}

// statfsTimeout is the time one collection waits for statfs calls. statfs on
// a hard NFS or CIFS mount whose server is gone blocks and cannot be
// cancelled, and collection runs on the transport loop, so it must not wait
// for such a mount.
const statfsTimeout = 5 * time.Second

func init() {
	Register(&diskCollector{
		goos: runtime.GOOS,
		root: hostRoot(runtime.GOOS, os.Getenv("HOST_ROOT")),
		partitions: func(ctx context.Context) ([]disk.PartitionStat, error) {
			return disk.PartitionsWithContext(ctx, false)
		},
		usage:   disk.UsageWithContext,
		timeout: statfsTimeout,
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

// inFlight reports whether a statfs call on path has not returned yet.
func (d *diskCollector) inFlight(path string) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.inflight[path]
}

// statfsCall is one statfs started by a collection.
type statfsCall struct {
	done chan statfsResult // buffered; nil when the call was not started
	err  error             // why it was not started
}

type statfsResult struct {
	u   *disk.UsageStat
	err error
}

// startStatfs runs d.usage(path) in a goroutine. A call cannot be
// interrupted, so one that does not return in time keeps running; until it
// returns, path is in flight and later collections skip it instead of
// starting another call. So a hung mount costs one goroutine, not one per
// collection.
func (d *diskCollector) startStatfs(ctx context.Context, path string) statfsCall {
	if ctx.Err() != nil {
		return statfsCall{err: errCancelled}
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.inflight[path] {
		return statfsCall{err: errors.New("statfs from an earlier collection has not returned yet")}
	}
	if d.inflight == nil {
		d.inflight = map[string]bool{}
	}
	d.inflight[path] = true
	done := make(chan statfsResult, 1)
	go func() {
		u, err := d.usage(ctx, path)
		d.mu.Lock()
		delete(d.inflight, path)
		d.mu.Unlock()
		done <- statfsResult{u, err}
	}()
	return statfsCall{done: done}
}

func started(calls map[string]statfsCall, path string) bool {
	_, ok := calls[path]
	return ok
}

var errCancelled = errors.New("collection cancelled before statfs returned")

// wait returns the call's result, or an error once sctx is done. parent tells
// a cancelled collection from one whose statfs budget ran out. A result that
// is already there always wins, so the outcome does not depend on the order
// in which calls are waited for.
func (d *diskCollector) wait(parent, sctx context.Context, c statfsCall) (*disk.UsageStat, error) {
	if c.done == nil {
		return nil, c.err
	}
	select {
	case r := <-c.done:
		return r.u, r.err
	case <-sctx.Done():
	}
	select {
	case r := <-c.done:
		return r.u, r.err
	default:
	}
	if parent.Err() != nil {
		return nil, errCancelled
	}
	return nil, fmt.Errorf("statfs did not return within %s", d.timeout)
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

	// Start statfs on every candidate mount at once and wait for all of them
	// against one deadline, so a slow or hung mount delays the collection by
	// at most one timeout and never uses up the time of the mounts after it.
	sctx := ctx
	if d.timeout > 0 {
		var cancel context.CancelFunc
		sctx, cancel = context.WithTimeout(ctx, d.timeout)
		defer cancel()
	}
	var cands []disk.PartitionStat
	calls := map[string]statfsCall{} // by statfs path: a path listed twice is called once
	for _, p := range parts {
		if !realFS(p.Fstype) || skipMount(d.goos, p.Mountpoint) {
			continue
		}
		cands = append(cands, p)
		if path := d.statfsPath(p.Mountpoint); !started(calls, path) {
			calls[path] = d.startStatfs(sctx, path)
		}
	}
	results := make(map[string]statfsResult, len(calls))
	for path, c := range calls {
		u, err := d.wait(ctx, sctx, c)
		results[path] = statfsResult{u, err}
	}

	// Results are used in mountpoint order: the shortest mount that could be
	// read stands for its device, so a failed one does not hide the device's
	// other mounts.
	var errs []error
	seen := map[string]bool{}
	for _, p := range cands {
		if p.Device != "" && seen[p.Device] {
			continue
		}
		r := results[d.statfsPath(p.Mountpoint)]
		if r.err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", p.Mountpoint, r.err))
			continue
		}
		if p.Device != "" {
			seen[p.Device] = true
		}
		if r.u.Total == 0 {
			continue
		}
		label := validate.CleanString(p.Mountpoint, maxLabelLen)
		out = append(out,
			Sample{nameDiskUsed, label, float64(r.u.Used)},
			Sample{nameDiskTotal, label, float64(r.u.Total)},
			Sample{nameDiskUsage, label, clampPct(r.u.UsedPercent)})
	}
	return out, errors.Join(errs...)
}
