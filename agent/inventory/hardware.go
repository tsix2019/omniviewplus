// Package inventory builds the hardware and IP-address documents of spec
// section 6.1. It never reads serial numbers or hardware UUIDs.
package inventory

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"

	"github.com/shirou/gopsutil/v4/cpu"
	gdisk "github.com/shirou/gopsutil/v4/disk"
	"github.com/shirou/gopsutil/v4/host"
	"github.com/shirou/gopsutil/v4/mem"

	"github.com/tsix2019/omniviewplus/agent/internal/nic"
)

// MaxHardwareBytes is the size limit of the Hardware message payload.
const MaxHardwareBytes = 64 << 10

type hwDoc struct {
	Host   hwHost   `json:"host"`
	CPU    hwCPU    `json:"cpu"`
	Memory hwMemory `json:"memory"`
	Disks  []hwDisk `json:"disks"`
	NICs   []hwNIC  `json:"nics"`
	Board  hwBoard  `json:"board"`
}

type hwHost struct {
	OS              string `json:"os"`
	Platform        string `json:"platform"`
	PlatformVersion string `json:"platform_version"`
	Kernel          string `json:"kernel"`
	Virtualization  string `json:"virtualization"`
}

type hwCPU struct {
	Model   string `json:"model"`
	Cores   int    `json:"cores"`
	Threads int    `json:"threads"`
	MHz     int    `json:"mhz"`
}

type hwMemory struct {
	Total     uint64 `json:"total"`
	SwapTotal uint64 `json:"swap_total"`
}

type hwDisk struct {
	Name       string   `json:"name"`
	Model      string   `json:"model"`
	Size       uint64   `json:"size"`
	Rotational bool     `json:"rotational"`
	Partitions []hwPart `json:"partitions"`
}

type hwPart struct {
	Name   string `json:"name"`
	Mount  string `json:"mount"`
	FSType string `json:"fstype"`
	Size   uint64 `json:"size"`
}

type hwNIC struct {
	Name      string   `json:"name"`
	MAC       string   `json:"mac"`
	MTU       int      `json:"mtu"`
	SpeedMbps int      `json:"speed_mbps"`
	Addrs     []string `json:"addrs"`
}

type hwBoard struct {
	Vendor      string `json:"vendor"`
	Product     string `json:"product"`
	BIOSVersion string `json:"bios_version"`
}

type mount struct{ point, fstype string }

func sysRoot() string {
	if v := os.Getenv("HOST_SYS"); v != "" {
		return v
	}
	return "/sys"
}

// Hardware returns the hardware inventory JSON. Sources that fail are left
// empty; the function only errors when the document cannot be encoded.
func Hardware(ctx context.Context) ([]byte, error) {
	d := &hwDoc{Host: hwHost{OS: runtime.GOOS}, Disks: []hwDisk{}, NICs: []hwNIC{}}

	if p, _, v, err := host.PlatformInformationWithContext(ctx); err == nil {
		d.Host.Platform, d.Host.PlatformVersion = p, v
	}
	if k, err := host.KernelVersionWithContext(ctx); err == nil {
		d.Host.Kernel = k
	}
	if system, role, err := host.VirtualizationWithContext(ctx); err == nil && role == "guest" {
		d.Host.Virtualization = system
	}

	if ci, err := cpu.InfoWithContext(ctx); err == nil && len(ci) > 0 {
		d.CPU.Model = strings.TrimSpace(ci[0].ModelName)
		d.CPU.MHz = int(ci[0].Mhz)
	}
	d.CPU.Cores, _ = cpu.CountsWithContext(ctx, false)
	d.CPU.Threads, _ = cpu.CountsWithContext(ctx, true)

	if vm, err := mem.VirtualMemoryWithContext(ctx); err == nil {
		d.Memory.Total = vm.Total
	}
	if sm, err := mem.SwapMemoryWithContext(ctx); err == nil {
		d.Memory.SwapTotal = sm.Total
	}

	sys := sysRoot()
	parts, _ := gdisk.PartitionsWithContext(ctx, false)
	if runtime.GOOS == "linux" {
		d.Disks = linuxDisks(sys, mountsByDevice(parts))
	} else {
		d.Disks = genericDisks(ctx, parts)
	}
	if ifs, err := systemIfaces(); err == nil {
		d.NICs = nics(sys, ifs)
	}
	d.Board = board(sys, "/proc/device-tree/model")
	return fit(d)
}

// Platform returns the "platform version" string and the kernel version for
// the Hello message.
func Platform(ctx context.Context) (platform, kernel string) {
	p, _, v, _ := host.PlatformInformationWithContext(ctx)
	kernel, _ = host.KernelVersionWithContext(ctx)
	return strings.TrimSpace(p + " " + v), kernel
}

// mountsByDevice indexes mounted filesystems by device base name
// ("/dev/sda1" -> "sda1"), preferring the shortest mountpoint.
func mountsByDevice(parts []gdisk.PartitionStat) map[string]mount {
	out := map[string]mount{}
	for _, p := range parts {
		if p.Device == "" {
			continue
		}
		key := path.Base(strings.ReplaceAll(p.Device, `\`, "/"))
		if cur, ok := out[key]; ok && len(cur.point) <= len(p.Mountpoint) {
			continue
		}
		out[key] = mount{point: p.Mountpoint, fstype: p.Fstype}
	}
	return out
}

func readTrim(p string) string {
	b, err := os.ReadFile(p)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(strings.TrimRight(string(b), "\x00"))
}

func readUint(p string) uint64 {
	v, _ := strconv.ParseUint(readTrim(p), 10, 64)
	return v
}

// linuxDisks lists whole disks from <sys>/block with their partitions.
func linuxDisks(sys string, mounts map[string]mount) []hwDisk {
	out := []hwDisk{}
	entries, _ := os.ReadDir(filepath.Join(sys, "block"))
	for _, e := range entries {
		name := e.Name()
		if isVirtualBlock(name) {
			continue
		}
		base := filepath.Join(sys, "block", name)
		d := hwDisk{
			Name:       name,
			Model:      readTrim(filepath.Join(base, "device", "model")),
			Size:       readUint(filepath.Join(base, "size")) * 512,
			Rotational: readTrim(filepath.Join(base, "queue", "rotational")) == "1",
			Partitions: []hwPart{},
		}
		subs, _ := os.ReadDir(base)
		for _, s := range subs {
			if !strings.HasPrefix(s.Name(), name) {
				continue
			}
			if _, err := os.Stat(filepath.Join(base, s.Name(), "partition")); err != nil {
				continue
			}
			p := hwPart{Name: s.Name(), Size: readUint(filepath.Join(base, s.Name(), "size")) * 512}
			if m, ok := mounts[s.Name()]; ok {
				p.Mount, p.FSType = m.point, m.fstype
			}
			d.Partitions = append(d.Partitions, p)
		}
		// A filesystem directly on the whole device (no partition table).
		if m, ok := mounts[name]; ok && len(d.Partitions) == 0 {
			d.Partitions = append(d.Partitions, hwPart{Name: name, Mount: m.point, FSType: m.fstype, Size: d.Size})
		}
		out = append(out, d)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func isVirtualBlock(name string) bool {
	for _, p := range []string{"loop", "ram", "zram", "dm-", "sr", "fd", "nbd"} {
		if strings.HasPrefix(name, p) {
			return true
		}
	}
	return false
}

// genericDisks is the non-Linux fallback: one entry per mounted volume.
func genericDisks(ctx context.Context, parts []gdisk.PartitionStat) []hwDisk {
	out := []hwDisk{}
	seen := map[string]bool{}
	for _, p := range parts {
		if p.Device == "" || seen[p.Device] {
			continue
		}
		u, err := gdisk.UsageWithContext(ctx, p.Mountpoint)
		if err != nil || u.Total == 0 {
			continue
		}
		seen[p.Device] = true
		out = append(out, hwDisk{
			Name:       p.Device,
			Size:       u.Total,
			Partitions: []hwPart{{Name: p.Device, Mount: p.Mountpoint, FSType: p.Fstype, Size: u.Total}},
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// nics lists physical interfaces; link speed comes from sysfs where present.
func nics(sys string, ifs []iface) []hwNIC {
	out := []hwNIC{}
	for _, i := range ifs {
		if i.Loopback || nic.Virtual(i.Name) {
			continue
		}
		n := hwNIC{Name: i.Name, MAC: i.MAC, MTU: i.MTU, Addrs: append([]string{}, i.Addrs...)}
		if v, err := strconv.Atoi(readTrim(filepath.Join(sys, "class", "net", i.Name, "speed"))); err == nil && v > 0 {
			n.SpeedMbps = v
		}
		out = append(out, n)
	}
	return out
}

// board reads vendor, product and firmware version. It deliberately does not
// read board_serial, product_serial or product_uuid.
func board(sys, deviceTreeModel string) hwBoard {
	id := filepath.Join(sys, "class", "dmi", "id")
	b := hwBoard{
		Vendor:      readTrim(filepath.Join(id, "board_vendor")),
		Product:     readTrim(filepath.Join(id, "board_name")),
		BIOSVersion: readTrim(filepath.Join(id, "bios_version")),
	}
	if b.Product == "" {
		b.Product = readTrim(deviceTreeModel)
	}
	return b
}

// fit encodes the document, shrinking the lists until it fits the limit.
func fit(d *hwDoc) ([]byte, error) {
	for {
		b, err := json.Marshal(d)
		if err != nil || len(b) <= MaxHardwareBytes {
			return b, err
		}
		switch {
		case hasPartitions(d):
			for i := range d.Disks {
				d.Disks[i].Partitions = []hwPart{}
			}
		case len(d.Disks) > 0 && len(d.Disks) >= len(d.NICs):
			d.Disks = d.Disks[:len(d.Disks)/2]
		case len(d.NICs) > 0:
			d.NICs = d.NICs[:len(d.NICs)/2]
		default:
			return nil, errors.New("inventory: hardware document does not fit in 64KiB")
		}
	}
}

func hasPartitions(d *hwDoc) bool {
	for _, disk := range d.Disks {
		if len(disk.Partitions) > 0 {
			return true
		}
	}
	return false
}
