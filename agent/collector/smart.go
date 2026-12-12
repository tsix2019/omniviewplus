package collector

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/tsix2019/omniviewplus/agent/execx"
	"github.com/tsix2019/omniviewplus/proto/capability"
	"github.com/tsix2019/omniviewplus/proto/metrics"
)

const (
	smartInterval = 30 * time.Minute
	smartMaxDisks = 64
	// smartProbeDevices is how many devices the probe tries (all must be denied).
	smartProbeDevices = 3
	// smartProbeBudget bounds the synchronous probe that decides, before the
	// Hello is built, whether smartctl can read disks at all.
	smartProbeBudget = 8 * time.Second
	// smartMaxSnapshot stays below the 256 KiB protocol limit.
	smartMaxSnapshot = 240 << 10
)

// Snapshot structures (see the plan's "snapshot JSON" section).
type smartAttr struct {
	ID     int    `json:"id"`
	Name   string `json:"name"`
	Value  int    `json:"value"`
	Worst  int    `json:"worst"`
	Thresh int    `json:"thresh"`
	Raw    string `json:"raw"`
}

type smartDisk struct {
	Name       string      `json:"name"`
	Model      string      `json:"model"`
	Capacity   int64       `json:"capacity"`
	Interface  string      `json:"interface"`
	RPM        int         `json:"rpm"`
	Supported  bool        `json:"supported"`
	Passed     bool        `json:"passed"`
	Attributes []smartAttr `json:"attributes"`
}

type smartSnapshot struct {
	Disks     []smartDisk `json:"disks"`
	Truncated bool        `json:"truncated,omitempty"`
}

// marshalSmartSnapshot encodes the snapshot within smartMaxSnapshot bytes by
// dropping attribute tables (last disk first) and flagging the result.
func marshalSmartSnapshot(disks []smartDisk) ([]byte, error) {
	snap := smartSnapshot{Disks: disks}
	b, err := json.Marshal(snap)
	for i := len(disks) - 1; err == nil && len(b) > smartMaxSnapshot && i >= 0; i-- {
		snap.Truncated = true
		disks[i].Attributes = []smartAttr{}
		b, err = json.Marshal(snap)
	}
	return b, err
}

// Subset of `smartctl -a --json` that is read. serial_number and wwn are
// deliberately absent.
type ataAttr struct {
	ID     int    `json:"id"`
	Name   string `json:"name"`
	Value  int    `json:"value"`
	Worst  int    `json:"worst"`
	Thresh int    `json:"thresh"`
	Raw    struct {
		Value  int64  `json:"value"`
		String string `json:"string"`
	} `json:"raw"`
}

type nvmeHealth struct {
	CriticalWarning         float64 `json:"critical_warning"`
	AvailableSpare          float64 `json:"available_spare"`
	AvailableSpareThreshold float64 `json:"available_spare_threshold"`
	PercentageUsed          float64 `json:"percentage_used"`
	DataUnitsRead           float64 `json:"data_units_read"`
	DataUnitsWritten        float64 `json:"data_units_written"`
	PowerCycles             float64 `json:"power_cycles"`
	PowerOnHours            float64 `json:"power_on_hours"`
	UnsafeShutdowns         float64 `json:"unsafe_shutdowns"`
	MediaErrors             float64 `json:"media_errors"`
	NumErrLogEntries        float64 `json:"num_err_log_entries"`
}

type smartInfo struct {
	Device struct {
		Protocol string `json:"protocol"`
	} `json:"device"`
	ModelName    string `json:"model_name"`
	UserCapacity struct {
		Bytes int64 `json:"bytes"`
	} `json:"user_capacity"`
	RotationRate int `json:"rotation_rate"`
	SmartStatus  *struct {
		Passed bool `json:"passed"`
	} `json:"smart_status"`
	Temperature *struct {
		Current float64 `json:"current"`
	} `json:"temperature"`
	PowerOnTime *struct {
		Hours float64 `json:"hours"`
	} `json:"power_on_time"`
	ATA *struct {
		Table []ataAttr `json:"table"`
	} `json:"ata_smart_attributes"`
	NVMe *nvmeHealth `json:"nvme_smart_health_information_log"`
}

func smartInterface(protocol string) string {
	switch protocol {
	case "ATA":
		return "sata"
	case "NVMe":
		return "nvme"
	case "SCSI":
		return "scsi"
	default:
		return strings.ToLower(protocol)
	}
}

// ataWear derives "percent of life used" from the first present attribute
// whose normalized value means "percent of life left".
func ataWear(table []ataAttr) (float64, bool) {
	for _, id := range []int{231, 233, 177, 202} {
		for _, a := range table {
			if a.ID != id {
				continue
			}
			w := 100 - float64(a.Value)
			if w < 0 {
				w = 0
			}
			if w > 100 {
				w = 100
			}
			return w, true
		}
	}
	return 0, false
}

func nvmeAttrs(n *nvmeHealth) []smartAttr {
	num := func(v float64) string { return strconv.FormatFloat(v, 'f', 0, 64) }
	rows := []struct {
		name string
		v    float64
	}{
		{"critical_warning", n.CriticalWarning},
		{"available_spare", n.AvailableSpare},
		{"available_spare_threshold", n.AvailableSpareThreshold},
		{"percentage_used", n.PercentageUsed},
		{"data_units_read", n.DataUnitsRead},
		{"data_units_written", n.DataUnitsWritten},
		{"power_cycles", n.PowerCycles},
		{"power_on_hours", n.PowerOnHours},
		{"unsafe_shutdowns", n.UnsafeShutdowns},
		{"media_errors", n.MediaErrors},
		{"num_err_log_entries", n.NumErrLogEntries},
	}
	out := make([]smartAttr, 0, len(rows))
	for _, r := range rows {
		out = append(out, smartAttr{Name: r.name, Raw: num(r.v)})
	}
	return out
}

// parseSmart converts one `smartctl -a --json <dev>` document into a snapshot
// entry and samples. A device without smart_status is reported as unsupported.
func parseSmart(dev string, b []byte) (smartDisk, []Sample, error) {
	var in smartInfo
	if err := json.Unmarshal(b, &in); err != nil {
		return smartDisk{}, nil, err
	}
	label := clipLabel(strings.TrimPrefix(dev, "/dev/"))
	d := smartDisk{
		Name:       label,
		Model:      in.ModelName,
		Capacity:   in.UserCapacity.Bytes,
		Interface:  smartInterface(in.Device.Protocol),
		RPM:        in.RotationRate,
		Attributes: []smartAttr{},
	}
	if in.SmartStatus == nil {
		return d, nil, nil
	}
	d.Supported, d.Passed = true, in.SmartStatus.Passed

	var out []Sample
	add := func(metric string, v float64) {
		out = append(out, Sample{Metric: metric, Label: label, Value: v})
	}
	if d.Passed {
		add(metrics.SmartHealth, 1)
	} else {
		add(metrics.SmartHealth, 0)
	}
	if in.Temperature != nil && in.Temperature.Current >= -50 && in.Temperature.Current <= 200 {
		add(metrics.SmartTemp, in.Temperature.Current)
	}
	if in.PowerOnTime != nil {
		add(metrics.SmartPowerOnHours, in.PowerOnTime.Hours)
	}
	if in.ATA != nil {
		for _, a := range in.ATA.Table {
			d.Attributes = append(d.Attributes, smartAttr{
				ID: a.ID, Name: a.Name, Value: a.Value, Worst: a.Worst, Thresh: a.Thresh, Raw: a.Raw.String,
			})
			switch a.ID {
			case 5:
				add(metrics.SmartReallocated, float64(a.Raw.Value))
			case 197:
				add(metrics.SmartPending, float64(a.Raw.Value))
			}
		}
		if w, ok := ataWear(in.ATA.Table); ok {
			add(metrics.SmartWearPct, w)
		}
	}
	if in.NVMe != nil {
		add(metrics.SmartWearPct, in.NVMe.PercentageUsed)
		add(metrics.SmartMediaErrors, in.NVMe.MediaErrors)
		d.Attributes = append(d.Attributes, nvmeAttrs(in.NVMe)...)
	}
	return d, out, nil
}

// smartDenied reports whether smartctl could not open the device because the
// agent lacks privileges (smartctl exits with a message, not a SMART report).
func smartDenied(b []byte) bool {
	var in struct {
		Smartctl struct {
			Messages []struct {
				String   string `json:"string"`
				Severity string `json:"severity"`
			} `json:"messages"`
		} `json:"smartctl"`
	}
	if json.Unmarshal(b, &in) != nil {
		return false
	}
	for _, m := range in.Smartctl.Messages {
		if m.Severity != "error" {
			continue // warnings and informational messages never mean "denied"
		}
		l := strings.ToLower(m.String)
		// The shape is "Smartctl open device: /dev/sda failed: Permission denied".
		if strings.Contains(l, "open device") && strings.Contains(l, "failed") &&
			(strings.Contains(l, "permission denied") || strings.Contains(l, "operation not permitted")) {
			return true
		}
	}
	return false
}

type smartCollector struct {
	deepBase
	ref   refresher
	cache sampleCache

	detect  sync.Once
	present bool

	// devGlob lists device nodes and sysfs entries (filepath.Glob); tests
	// replace it.
	devGlob func(pattern string) ([]string, error)
}

func newSmart() *smartCollector {
	return &smartCollector{ref: refresher{interval: smartInterval}, devGlob: filepath.Glob}
}

var (
	nvmeControllerRE = regexp.MustCompile(`^/dev/nvme([0-9]+)$`)
	// Entries of /sys/class/nvme/nvmeN: a namespace block device of this
	// controller (nvme<S>n<M>; S is N without native multipath, the
	// subsystem's number with it), or a hidden multipath path device
	// (nvme<S>c<N>n<M>) whose visible head is /dev/nvme<S>n<M>.
	nvmeSysNamespaceRE = regexp.MustCompile(`^nvme([0-9]+)n([0-9]+)$`)
	nvmeSysPathRE      = regexp.MustCompile(`^nvme([0-9]+)c([0-9]+)n([0-9]+)$`)
)

// smartQueryName returns the device to pass to smartctl for a name from
// smartctl --scan. The scan names an NVMe drive by its controller, /dev/nvmeN,
// a character device the kernel creates root:root 0600; --enable-smart grants
// the disk group and CAP_SYS_ADMIN but not CAP_DAC_OVERRIDE, so that open
// fails. A namespace block device is root:disk 0660, and smartctl reads the
// drive's SMART log (which covers the whole controller) through it.
//
// The controller's namespaces are taken from sysfs, /sys/class/nvme/nvmeN,
// not guessed from the number: under native multipath the block device is
// numbered after the subsystem, so /dev/nvmeNn1 can be another controller's
// drive. A path device nvme<S>c<N>n<M> leads to its head /dev/nvme<S>n<M>,
// which is the same drive. The lowest namespace is used. When sysfs ties no
// namespace to the controller, names more than one subsystem, or the device
// node is missing, the scanned name is returned unchanged rather than
// querying a drive that may be another one. Any other name is unchanged.
// glob is filepath.Glob.
func smartQueryName(name string, glob func(string) ([]string, error)) string {
	m := nvmeControllerRE.FindStringSubmatch(name)
	if m == nil {
		return name
	}
	ctrl := m[1]
	entries, err := glob("/sys/class/nvme/nvme" + ctrl + "/nvme*")
	if err != nil {
		return name
	}
	subsys, bestNS := "", -1
	for _, e := range entries {
		base := filepath.Base(e)
		var s, ns string
		if p := nvmeSysPathRE.FindStringSubmatch(base); p != nil {
			if p[2] != ctrl {
				continue // a path of another controller: not tied to this one
			}
			s, ns = p[1], p[3]
		} else if p := nvmeSysNamespaceRE.FindStringSubmatch(base); p != nil {
			s, ns = p[1], p[2]
		} else {
			continue // ng0n1 (generic char device) and other attributes
		}
		if subsys != "" && s != subsys {
			return name // two subsystems for one controller: ambiguous
		}
		n, err := strconv.Atoi(ns)
		if err != nil {
			continue
		}
		subsys = s
		if bestNS < 0 || n < bestNS {
			bestNS = n
		}
	}
	if bestNS < 0 {
		return name
	}
	dev := "/dev/nvme" + subsys + "n" + strconv.Itoa(bestNS)
	if found, err := glob(dev); err != nil || len(found) != 1 || found[0] != dev {
		return name // no device node (for example in a container)
	}
	return dev
}

// queryNames maps the scanned device names to the names smartctl is run on
// (smartQueryName). It skips names that could pass for an option and
// duplicates of the device actually queried, and keeps the scan order. Two
// controllers only map to the same namespace when sysfs puts both in one
// subsystem, that is, one dual-port drive.
func (c *smartCollector) queryNames(scanned []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(scanned))
	for _, n := range scanned {
		// The name goes back to smartctl as an argument: never let it look like an option.
		if n == "" || strings.HasPrefix(n, "-") {
			continue
		}
		q := smartQueryName(n, c.devGlob)
		if seen[q] {
			continue
		}
		seen[q] = true
		out = append(out, q)
	}
	return out
}

// scanNames parses the output of smartctl --scan --json.
func scanNames(stdout []byte) ([]string, bool) {
	var scan struct {
		Devices []struct {
			Name string `json:"name"`
		} `json:"devices"`
	}
	if json.Unmarshal(stdout, &scan) != nil {
		return nil, false
	}
	names := make([]string, 0, len(scan.Devices))
	for _, d := range scan.Devices {
		names = append(names, d.Name)
	}
	return names, true
}

func (c *smartCollector) Name() string { return "smart" }

func (c *smartCollector) available() bool {
	c.detect.Do(func() {
		o := c.opts()
		c.present = o.Runner.Look(o.Smartctl)
		if c.present && c.probeDenied(o) {
			c.cache.kill()
		}
	})
	return c.present && !c.cache.isDead()
}

// probeDenied runs a short synchronous check so that Unsupported() is right
// when the Hello is built: scan, then identify the first device. It reports
// true only when smartctl is missing or was denied access to that device;
// any other failure is inconclusive and left to the background refresh.
func (c *smartCollector) probeDenied(o DeepOptions) bool {
	ctx, cancel := context.WithTimeout(context.Background(), smartProbeBudget)
	defer cancel()
	res, err := o.Runner.Run(ctx, o.Smartctl, "--scan", "--json")
	if errors.Is(err, execx.ErrNotFound) {
		return true
	}
	if err != nil {
		return false
	}
	scanned, ok := scanNames(res.Stdout)
	if !ok {
		return false
	}
	// One odd device (USB bridge, NVMe under a partial grant) must not
	// disable SMART for every disk: only "every probed device denied" counts.
	probed := 0
	for _, name := range c.queryNames(scanned) {
		if probed == smartProbeDevices {
			break
		}
		probed++
		r, err := o.Runner.Run(ctx, o.Smartctl, "-i", "--json", name)
		if errors.Is(err, execx.ErrNotFound) {
			return true
		}
		if err != nil || !smartDenied(r.Stdout) {
			return false
		}
	}
	return probed > 0
}

func (c *smartCollector) Unsupported() []string {
	if !c.available() {
		return smartMetrics
	}
	return nil
}

func (c *smartCollector) Collect(_ context.Context, _ time.Duration, out []Sample) ([]Sample, error) {
	if !c.available() {
		return out, nil
	}
	o := c.opts()
	c.ref.kick(o.Clock, o.Inline, c.refresh)
	return c.cache.appendTo(out), nil
}

func (c *smartCollector) SnapshotKind() string    { return capability.KindSmart }
func (c *smartCollector) SnapshotSupported() bool { return c.available() }
func (c *smartCollector) Snapshot() []byte        { return c.cache.snapshot() }

func (c *smartCollector) refresh(ctx context.Context) {
	o := c.opts()
	res, err := o.Runner.Run(ctx, o.Smartctl, "--scan", "--json")
	if errors.Is(err, execx.ErrNotFound) {
		c.cache.kill()
		return
	}
	if err != nil {
		return // keep the previous data; try again next interval
	}
	scanned, ok := scanNames(res.Stdout)
	if !ok {
		return
	}
	if len(scanned) > smartMaxDisks {
		scanned = scanned[:smartMaxDisks]
	}
	disks := []smartDisk{}
	var samples []Sample
	tried, denied := 0, 0
	for _, name := range c.queryNames(scanned) {
		r, err := o.Runner.Run(ctx, o.Smartctl, "-a", "--json", name)
		if errors.Is(err, execx.ErrNotFound) {
			c.cache.kill()
			return
		}
		if err != nil {
			continue
		}
		tried++
		if smartDenied(r.Stdout) {
			denied++
		}
		disk, ss, err := parseSmart(name, r.Stdout)
		if err != nil {
			continue
		}
		disks = append(disks, disk)
		samples = append(samples, ss...)
	}
	if tried > 0 && denied == tried {
		// Privileges are opt-in at install time: without them smartctl cannot
		// open any disk. Declare the metrics unsupported until restart rather
		// than retrying every interval.
		c.cache.kill()
		return
	}
	sort.Slice(disks, func(i, j int) bool { return disks[i].Name < disks[j].Name })
	snap, err := marshalSmartSnapshot(disks)
	if err != nil {
		return
	}
	c.cache.set(samples, snap)
}
