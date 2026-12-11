//go:build !ovp_no_disk

package collector

import (
	"context"
	"errors"
	"strings"
	"testing"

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
