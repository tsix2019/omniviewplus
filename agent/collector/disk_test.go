//go:build !ovp_no_disk

package collector

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/shirou/gopsutil/v4/disk"
)

func testDisk(goos string, parts []disk.PartitionStat) *diskCollector {
	return &diskCollector{
		goos:       goos,
		partitions: func(context.Context) ([]disk.PartitionStat, error) { return parts, nil },
		usage: func(_ context.Context, path string) (*disk.UsageStat, error) {
			switch path {
			case "/data":
				return nil, errors.New("stale handle")
			case "/empty":
				return &disk.UsageStat{}, nil
			}
			return &disk.UsageStat{Total: 1000, Used: 400, UsedPercent: 40}, nil
		},
	}
}

func TestDiskFiltersAndDeduplicates(t *testing.T) {
	d := testDisk("linux", []disk.PartitionStat{
		{Device: "/dev/sda1", Mountpoint: "/var/lib/docker/binds", Fstype: "ext4"}, // same device, longer path
		{Device: "/dev/sda1", Mountpoint: "/", Fstype: "ext4"},
		{Device: "tmpfs", Mountpoint: "/run", Fstype: "tmpfs"},
		{Device: "overlay", Mountpoint: "/var/lib/docker/overlay2/x/merged", Fstype: "overlay"},
		{Device: "/dev/loop0", Mountpoint: "/snap/core/1", Fstype: "squashfs"},
		{Device: "/dev/sdb1", Mountpoint: "/data", Fstype: "xfs"},
		{Device: "/dev/sdc1", Mountpoint: "/empty", Fstype: "ext4"},
	})
	out, err := d.Collect(context.Background(), 0, nil)
	if err == nil || !strings.Contains(err.Error(), "/data") {
		t.Errorf("err = %v, want it to name /data", err)
	}
	if len(out) != 3 {
		t.Fatalf("got %d samples, want 3 for the single real mount: %v", len(out), out)
	}
	if mustFind(t, out, nameDiskUsed, "/") != 400 || mustFind(t, out, nameDiskTotal, "/") != 1000 || mustFind(t, out, nameDiskUsage, "/") != 40 {
		t.Errorf("wrong values: %v", out)
	}
}

func TestDiskRealFS(t *testing.T) {
	for _, fs := range []string{"ext4", "xfs", "btrfs", "zfs", "NTFS", "apfs", "vfat", "f2fs", "ubifs", "jffs2"} {
		if !realFS(fs) {
			t.Errorf("%s should count as a real filesystem", fs)
		}
	}
	for _, fs := range []string{"", "tmpfs", "devtmpfs", "overlay", "squashfs", "proc", "sysfs", "cgroup2", "devfs", "autofs", "iso9660"} {
		if realFS(fs) {
			t.Errorf("%s should be excluded", fs)
		}
	}
}

func TestDiskDarwinSystemVolumes(t *testing.T) {
	d := testDisk("darwin", []disk.PartitionStat{
		{Device: "/dev/disk3s1s1", Mountpoint: "/", Fstype: "apfs"},
		{Device: "/dev/disk3s5", Mountpoint: "/System/Volumes/Data", Fstype: "apfs"},
		{Device: "/dev/disk3s6", Mountpoint: "/System/Volumes/VM", Fstype: "apfs"},
		{Device: "/dev/disk3s2", Mountpoint: "/System/Volumes/Preboot", Fstype: "apfs"},
	})
	out, _ := d.Collect(context.Background(), 0, nil)
	if len(out) != 6 {
		t.Fatalf("got %d samples, want 6 (/ and /System/Volumes/Data): %v", len(out), out)
	}
	if _, ok := find(out, nameDiskTotal, "/System/Volumes/VM"); ok {
		t.Error("/System/Volumes/VM must be skipped")
	}
}

func TestDiskIsRegistered(t *testing.T) {
	if got := names(Enabled("disk")); got != "disk" {
		t.Errorf("Enabled(disk) = %q", got)
	}
}

// recordingDisk returns a collector whose statfs records the paths it was
// called with and fails for the paths in fail.
func recordingDisk(root string, parts []disk.PartitionStat, fail map[string]bool) (*diskCollector, *[]string) {
	var paths []string
	return &diskCollector{
		goos:       "linux",
		root:       root,
		partitions: func(context.Context) ([]disk.PartitionStat, error) { return parts, nil },
		usage: func(_ context.Context, path string) (*disk.UsageStat, error) {
			paths = append(paths, path)
			if fail[path] {
				return nil, errors.New("permission denied")
			}
			return &disk.UsageStat{Total: 1000, Used: 400, UsedPercent: 40}, nil
		},
	}, &paths
}

func TestDiskHostRoot(t *testing.T) {
	parts := []disk.PartitionStat{
		{Device: "/dev/sda1", Mountpoint: "/", Fstype: "ext4"},
		{Device: "/dev/sda2", Mountpoint: "/boot", Fstype: "ext4"},
		{Device: "/dev/sdb1", Mountpoint: "/data", Fstype: "xfs"},
	}
	for _, tc := range []struct {
		root string
		want []string
	}{
		{"/host/root", []string{"/host/root", "/host/root/boot", "/host/root/data"}},
		{"", []string{"/", "/boot", "/data"}},
	} {
		d, paths := recordingDisk(tc.root, parts, nil)
		out, err := d.Collect(context.Background(), 0, nil)
		if err != nil {
			t.Fatalf("root %q: %v", tc.root, err)
		}
		if strings.Join(*paths, " ") != strings.Join(tc.want, " ") {
			t.Errorf("root %q: statfs paths = %v, want %v", tc.root, *paths, tc.want)
		}
		for _, label := range []string{"/", "/boot", "/data"} {
			if _, ok := find(out, nameDiskTotal, label); !ok {
				t.Errorf("root %q: no %s sample labelled %q: %v", tc.root, nameDiskTotal, label, out)
			}
		}
	}
}

func TestDiskHostRootValue(t *testing.T) {
	for _, tc := range []struct{ goos, v, want string }{
		{"linux", "/host/root", "/host/root"},
		{"linux", "/host/root/", "/host/root"},
		{"linux", "/", ""},
		{"linux", "", ""},
		{"darwin", "/host/root", ""},
		{"windows", `C:\host`, ""},
	} {
		if got := hostRoot(tc.goos, tc.v); got != tc.want {
			t.Errorf("hostRoot(%q, %q) = %q, want %q", tc.goos, tc.v, got, tc.want)
		}
	}
}

func TestDiskFailedMountDoesNotHideDevice(t *testing.T) {
	d, _ := recordingDisk("", []disk.PartitionStat{
		{Device: "/dev/sdb1", Mountpoint: "/mnt", Fstype: "ext4"},
		{Device: "/dev/sdb1", Mountpoint: "/srv/data", Fstype: "ext4"},
		{Device: "/dev/sdb1", Mountpoint: "/srv/other", Fstype: "ext4"},
	}, map[string]bool{"/mnt": true})
	out, err := d.Collect(context.Background(), 0, nil)
	if err == nil || !strings.Contains(err.Error(), "/mnt") {
		t.Errorf("err = %v, want it to name /mnt", err)
	}
	if len(out) != 3 {
		t.Fatalf("got %d samples, want 3 for /srv/data only: %v", len(out), out)
	}
	if _, ok := find(out, nameDiskTotal, "/srv/data"); !ok {
		t.Errorf("the device's next mount must be reported after the first failed: %v", out)
	}
}

func TestDiskHungMountTimesOutAndIsSkippedWhileInFlight(t *testing.T) {
	release := make(chan struct{})
	var mu sync.Mutex
	calls := map[string]int{}
	d := &diskCollector{
		goos:    "linux",
		timeout: 50 * time.Millisecond,
		partitions: func(context.Context) ([]disk.PartitionStat, error) {
			return []disk.PartitionStat{
				{Device: "/dev/sda1", Mountpoint: "/", Fstype: "ext4"},
				{Device: "srv:/export", Mountpoint: "/mnt/nfs", Fstype: "nfs4"},
			}, nil
		},
		usage: func(_ context.Context, path string) (*disk.UsageStat, error) {
			mu.Lock()
			calls[path]++
			mu.Unlock()
			if path == "/mnt/nfs" {
				<-release // a hard NFS mount whose server is gone: ctx cannot stop it
			}
			return &disk.UsageStat{Total: 1000, Used: 400, UsedPercent: 40}, nil
		},
	}
	count := func(path string) int {
		mu.Lock()
		defer mu.Unlock()
		return calls[path]
	}

	collect := func() ([]Sample, error) {
		t.Helper()
		done := make(chan struct{})
		var out []Sample
		var err error
		go func() {
			out, err = d.Collect(context.Background(), 0, nil)
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatal("Collect is blocked by the hung mount")
		}
		return out, err
	}

	out, err := collect()
	if err == nil || !strings.Contains(err.Error(), "/mnt/nfs") {
		t.Errorf("err = %v, want a timeout naming /mnt/nfs", err)
	}
	if _, ok := find(out, nameDiskTotal, "/"); !ok {
		t.Errorf("the healthy mount must still be reported: %v", out)
	}

	// The first call is still blocked: the next collections must not start
	// another one for the same mount.
	for range 3 {
		if _, err := collect(); err == nil || !strings.Contains(err.Error(), "/mnt/nfs") {
			t.Errorf("err = %v, want it to name the in-flight /mnt/nfs", err)
		}
	}
	if n := count("/mnt/nfs"); n != 1 {
		t.Errorf("statfs on the hung mount ran %d times, want 1 while it is in flight", n)
	}
	if n := count("/"); n != 4 {
		t.Errorf("statfs on / ran %d times, want 4", n)
	}

	// Once the mount answers again it is collected normally.
	close(release)
	deadline := time.Now().Add(5 * time.Second)
	for d.inFlight("/mnt/nfs") {
		if time.Now().After(deadline) {
			t.Fatal("the finished statfs is still marked in flight")
		}
		time.Sleep(time.Millisecond)
	}
	out, err = collect()
	if err != nil {
		t.Errorf("err = %v after the mount recovered", err)
	}
	if _, ok := find(out, nameDiskTotal, "/mnt/nfs"); !ok {
		t.Errorf("the recovered mount must be reported: %v", out)
	}
	if n := count("/mnt/nfs"); n != 2 {
		t.Errorf("statfs on /mnt/nfs ran %d times, want 2", n)
	}
}

func TestDiskTimeoutIsSharedByOneCollection(t *testing.T) {
	release := make(chan struct{})
	defer close(release)
	var parts []disk.PartitionStat
	for _, m := range []string{"/mnt/a", "/mnt/b", "/mnt/c", "/mnt/d"} {
		parts = append(parts, disk.PartitionStat{Device: "srv:" + m, Mountpoint: m, Fstype: "nfs"})
	}
	d := &diskCollector{
		goos:       "linux",
		timeout:    100 * time.Millisecond,
		partitions: func(context.Context) ([]disk.PartitionStat, error) { return parts, nil },
		usage: func(context.Context, string) (*disk.UsageStat, error) {
			<-release // one NFS server with several exports went away
			return &disk.UsageStat{Total: 1}, nil
		},
	}
	start := time.Now()
	if _, err := d.Collect(context.Background(), 0, nil); err == nil {
		t.Error("want an error for the hung mounts")
	}
	if el := time.Since(start); el > 300*time.Millisecond {
		t.Errorf("Collect took %v, want about one timeout (100ms) for all hung mounts together", el)
	}
}
