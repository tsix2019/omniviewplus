package collector

import (
	"context"
	"encoding/json"
	"path"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/agent/execx/execxtest"
	"github.com/tsix2019/omniviewplus/internal/clock"
	"github.com/tsix2019/omniviewplus/proto/metrics"
)

func TestParseSmartSATA(t *testing.T) {
	d, ss, err := parseSmart("/dev/sda", []byte(fixture(t, "smart-sata.json")))
	if err != nil {
		t.Fatal(err)
	}
	if d.Name != "sda" || d.Model != "WDC WD40EFRX-68N32N0" || d.Capacity != 4000787030016 ||
		d.Interface != "sata" || d.RPM != 5400 || !d.Supported || !d.Passed {
		t.Fatalf("disk = %+v", d)
	}
	if len(d.Attributes) != 9 {
		t.Fatalf("attributes = %d, want 9", len(d.Attributes))
	}
	want5 := smartAttr{ID: 5, Name: "Reallocated_Sector_Ct", Value: 200, Worst: 200, Thresh: 140, Raw: "8"}
	if d.Attributes[3] != want5 {
		t.Fatalf("attribute 5 = %+v", d.Attributes[3])
	}
	want := map[string]float64{
		metrics.SmartHealth: 1, metrics.SmartTemp: 34, metrics.SmartPowerOnHours: 26280,
		metrics.SmartReallocated: 8, metrics.SmartPending: 2,
	}
	for m, w := range want {
		if got := sampleValue(t, ss, m, "sda"); got != w {
			t.Errorf("%s = %v, want %v", m, got, w)
		}
	}
	if hasSample(ss, metrics.SmartWearPct, "sda") || hasSample(ss, metrics.SmartMediaErrors, "sda") {
		t.Error("a hard disk must not report wear or media errors")
	}
}

func TestParseSmartNVMe(t *testing.T) {
	d, ss, err := parseSmart("/dev/nvme0", []byte(fixture(t, "smart-nvme.json")))
	if err != nil {
		t.Fatal(err)
	}
	if d.Name != "nvme0" || d.Interface != "nvme" || d.RPM != 0 || d.Capacity != 1000204886016 || !d.Supported || !d.Passed {
		t.Fatalf("disk = %+v", d)
	}
	if len(d.Attributes) != 11 {
		t.Fatalf("attributes = %d, want 11", len(d.Attributes))
	}
	if a := d.Attributes[3]; a.Name != "percentage_used" || a.Raw != "3" || a.ID != 0 {
		t.Fatalf("attribute[3] = %+v", a)
	}
	want := map[string]float64{
		metrics.SmartHealth: 1, metrics.SmartTemp: 38, metrics.SmartPowerOnHours: 4342,
		metrics.SmartWearPct: 3, metrics.SmartMediaErrors: 0,
	}
	for m, w := range want {
		if got := sampleValue(t, ss, m, "nvme0"); got != w {
			t.Errorf("%s = %v, want %v", m, got, w)
		}
	}
	if hasSample(ss, metrics.SmartReallocated, "nvme0") || hasSample(ss, metrics.SmartPending, "nvme0") {
		t.Error("NVMe must not report ATA-only metrics")
	}
}

func TestParseSmartUnsupported(t *testing.T) {
	d, ss, err := parseSmart("/dev/sdc", []byte(fixture(t, "smart-unsupported.json")))
	if err != nil {
		t.Fatal(err)
	}
	if d.Name != "sdc" || d.Supported || d.Passed || len(ss) != 0 {
		t.Fatalf("disk = %+v samples = %v", d, ss)
	}
	if d.Attributes == nil {
		t.Fatal("attributes must be an empty slice, not nil (JSON [] instead of null)")
	}
}

func TestParseSmartFailing(t *testing.T) {
	_, ss, err := parseSmart("/dev/sdb", []byte(`{"device":{"protocol":"ATA"},"smart_status":{"passed":false}}`))
	if err != nil {
		t.Fatal(err)
	}
	if got := sampleValue(t, ss, metrics.SmartHealth, "sdb"); got != 0 {
		t.Fatalf("health = %v, want 0", got)
	}
}

func TestAtaWear(t *testing.T) {
	if _, ok := ataWear([]ataAttr{{ID: 5, Value: 100}}); ok {
		t.Error("no wear attribute must yield ok=false")
	}
	if w, ok := ataWear([]ataAttr{{ID: 177, Value: 94}}); !ok || w != 6 {
		t.Errorf("177 → %v %v, want 6", w, ok)
	}
	if w, ok := ataWear([]ataAttr{{ID: 177, Value: 94}, {ID: 231, Value: 97}}); !ok || w != 3 {
		t.Errorf("231 must win over 177: %v %v", w, ok)
	}
	if w, _ := ataWear([]ataAttr{{ID: 233, Value: 253}}); w != 0 {
		t.Errorf("out-of-range value must clamp to 0, got %v", w)
	}
}

func newTestSmart(r *execxtest.Fake, clk clock.Clock) *smartCollector {
	c := newSmart()
	c.preset = &DeepOptions{Runner: r, Clock: clk, Inline: true}
	c.devGlob = fakeDevGlob() // no namespace devices: the test host's /dev must not matter
	return c
}

// fakeDevGlob answers filepath.Glob from a fixed list of paths (device nodes
// and sysfs entries). path.Match keeps '*' inside one element on every OS.
func fakeDevGlob(devs ...string) func(string) ([]string, error) {
	return func(pattern string) ([]string, error) {
		var out []string
		for _, d := range devs {
			if ok, err := path.Match(pattern, d); err != nil {
				return nil, err
			} else if ok {
				out = append(out, d)
			}
		}
		return out, nil
	}
}

// smartctl --scan names an NVMe drive by its controller, /dev/nvmeN, a
// root-only character device. The collector queries a namespace block device
// of that controller instead (group disk, which --enable-smart grants). The
// controller's own namespaces are read from /sys/class/nvme/nvmeN, never
// guessed from the number: under native multipath the block device is
// numbered after the subsystem, so /dev/nvmeNn1 may be another drive.
func TestSmartQueryNameMapsNVMeControllerToNamespace(t *testing.T) {
	glob := fakeDevGlob(
		// No multipath: the namespaces carry the controller's number.
		"/sys/class/nvme/nvme0/nvme0n1", "/sys/class/nvme/nvme0/nvme0n2", "/sys/class/nvme/nvme0/ng0n1",
		"/dev/nvme0", "/dev/nvme0n1", "/dev/nvme0n1p1", "/dev/nvme0n1p2", "/dev/nvme0n2",
		// The lowest namespace, compared as a number.
		"/sys/class/nvme/nvme1/nvme1n3", "/sys/class/nvme/nvme1/nvme1n10",
		"/dev/nvme1", "/dev/nvme1n3", "/dev/nvme1n10",
		// A controller without any namespace.
		"/dev/nvme2",
		// nvme12 must not be taken for nvme1's.
		"/sys/class/nvme/nvme12/nvme12n1", "/dev/nvme12", "/dev/nvme12n1",
		"/dev/sda", "/dev/sda1",
	)
	for _, tc := range []struct{ in, want string }{
		{"/dev/nvme0", "/dev/nvme0n1"},
		{"/dev/nvme1", "/dev/nvme1n3"},
		{"/dev/nvme2", "/dev/nvme2"}, // nothing to map to: keep the scanned name
		{"/dev/nvme12", "/dev/nvme12n1"},
		{"/dev/nvme0n1", "/dev/nvme0n1"}, // already a namespace
		{"/dev/sda", "/dev/sda"},         // SATA and SCSI are unchanged
		{"/dev/sdc", "/dev/sdc"},
		{"/dev/bus/0", "/dev/bus/0"},
		{"/dev/nvme", "/dev/nvme"},
		{"/dev/nvme0x", "/dev/nvme0x"},
		{"nvme0", "nvme0"},
	} {
		if got := smartQueryName(tc.in, glob); got != tc.want {
			t.Errorf("smartQueryName(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
	failing := func(string) ([]string, error) { return nil, filepath.ErrBadPattern }
	if got := smartQueryName("/dev/nvme0", failing); got != "/dev/nvme0" {
		t.Errorf("with a failing glob: %q, want the scanned name", got)
	}
}

// Native NVMe multipath: the block device is named after the subsystem,
// nvme<subsys>n<ns>, and the controller lists a hidden path device
// nvme<subsys>c<ctrl>n<ns>. The mapping follows sysfs to the right drive;
// where sysfs does not tie a namespace to the controller, it keeps the
// controller name rather than query another drive.
func TestSmartQueryNameUnderNVMeMultipath(t *testing.T) {
	glob := fakeDevGlob(
		// Crossed numbering: controller 0 is in subsystem 1, controller 1 in subsystem 0.
		"/sys/class/nvme/nvme0/nvme1c0n1", "/sys/class/nvme/nvme1/nvme0c1n1",
		"/dev/nvme0", "/dev/nvme1", "/dev/nvme0n1", "/dev/nvme1n1",
		// A kernel with multipath on and a drive that cannot do multipath:
		// a visible namespace named after subsystem 3 under controller 2.
		"/sys/class/nvme/nvme2/nvme3n1", "/dev/nvme2", "/dev/nvme3n1",
		// The head device node is missing (an agent in a container without it).
		"/sys/class/nvme/nvme4/nvme4c4n1", "/dev/nvme4",
		// Paths into two subsystems: ambiguous.
		"/sys/class/nvme/nvme5/nvme5c5n1", "/sys/class/nvme/nvme5/nvme6c5n1",
		"/dev/nvme5", "/dev/nvme5n1", "/dev/nvme6n1",
		// A path entry that names another controller is not this one's.
		"/sys/class/nvme/nvme7/nvme7c8n1", "/dev/nvme7", "/dev/nvme7n1",
		// Two controllers of one dual-port drive (subsystem 8).
		"/sys/class/nvme/nvme8/nvme8c8n1", "/sys/class/nvme/nvme9/nvme8c9n1",
		"/dev/nvme8", "/dev/nvme9", "/dev/nvme8n1", "/dev/nvme9n1",
		// No sysfs entry at all, but a block device with the same number:
		// it cannot be tied to the controller.
		"/dev/nvme10", "/dev/nvme10n1",
	)
	for _, tc := range []struct{ in, want string }{
		{"/dev/nvme0", "/dev/nvme1n1"},
		{"/dev/nvme1", "/dev/nvme0n1"},
		{"/dev/nvme2", "/dev/nvme3n1"},
		{"/dev/nvme4", "/dev/nvme4"},
		{"/dev/nvme5", "/dev/nvme5"},
		{"/dev/nvme7", "/dev/nvme7"},
		{"/dev/nvme8", "/dev/nvme8n1"},
		{"/dev/nvme9", "/dev/nvme8n1"},
		{"/dev/nvme10", "/dev/nvme10"},
	} {
		if got := smartQueryName(tc.in, glob); got != tc.want {
			t.Errorf("smartQueryName(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}

	// Every drive is queried once: the crossed controllers keep both drives,
	// and the dual-port drive's two controllers are one drive.
	c := newSmart()
	c.devGlob = glob
	got := c.queryNames([]string{"/dev/nvme0", "/dev/nvme1", "/dev/nvme8", "/dev/nvme9", "/dev/nvme10", "/dev/sda"})
	want := []string{"/dev/nvme1n1", "/dev/nvme0n1", "/dev/nvme8n1", "/dev/nvme10", "/dev/sda"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("queryNames = %v, want %v", got, want)
	}
}

func TestSmartCollectorQueriesNVMeNamespace(t *testing.T) {
	r, clk := execxtest.New(), testClock()
	r.Set("smartctl --scan --json", fixture(t, "smart-scan.json"), 0)
	r.Set("smartctl -a --json /dev/sda", fixture(t, "smart-sata.json"), 0)
	r.Set("smartctl -a --json /dev/sdc", fixture(t, "smart-unsupported.json"), 1)
	// The controller would be denied under --enable-smart; the namespace is readable.
	r.Set("smartctl -a --json /dev/nvme0", fixture(t, "smart-denied.json"), 2)
	r.Set("smartctl -i --json /dev/nvme0", fixture(t, "smart-denied-i.json"), 2)
	r.Set("smartctl -a --json /dev/nvme0n1", fixture(t, "smart-nvme.json"), 4)
	c := newTestSmart(r, clk)
	c.devGlob = fakeDevGlob("/sys/class/nvme/nvme0/nvme0n1", "/dev/nvme0", "/dev/nvme0n1", "/dev/nvme0n1p1")
	if u := c.Unsupported(); len(u) != 0 {
		t.Fatalf("Unsupported = %v", u)
	}
	out, err := c.Collect(context.Background(), 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(out) != 10 {
		t.Fatalf("samples = %d, want 10 (5 SATA + 5 NVMe): %v", len(out), out)
	}
	if n := r.Count("smartctl -a --json /dev/nvme0n1"); n != 1 {
		t.Fatalf("namespace queried %d times, want 1", n)
	}
	if n := r.Count("smartctl -a --json /dev/nvme0") - r.Count("smartctl -a --json /dev/nvme0n1"); n != 0 {
		t.Fatalf("the controller device was queried %d times", n)
	}
	var v smartSnapshot
	if err := json.Unmarshal(c.Snapshot(), &v); err != nil {
		t.Fatal(err)
	}
	names := []string{}
	for _, d := range v.Disks {
		names = append(names, d.Name)
	}
	if !reflect.DeepEqual(names, []string{"nvme0n1", "sda", "sdc"}) {
		t.Fatalf("disks = %v", names)
	}
}

// The probe before the Hello opens the namespace too, so an NVMe-only host
// whose controller node is root-only still reports SMART as supported.
func TestSmartProbeUsesNVMeNamespace(t *testing.T) {
	r := execxtest.New()
	r.Set("smartctl --scan --json", `{"devices":[{"name":"/dev/nvme0","type":"nvme"}]}`, 0)
	r.Set("smartctl -i --json /dev/nvme0", fixture(t, "smart-denied-i.json"), 2)
	r.Set("smartctl -i --json /dev/nvme0n1", fixture(t, "smart-nvme.json"), 0)
	c := newTestSmart(r, testClock())
	c.devGlob = fakeDevGlob("/sys/class/nvme/nvme0/nvme0n1", "/dev/nvme0", "/dev/nvme0n1")
	if u := c.Unsupported(); len(u) != 0 {
		t.Fatalf("Unsupported = %v, want none: the namespace device is readable", u)
	}
	if n := r.Count("smartctl -i --json /dev/nvme0n1"); n != 1 {
		t.Fatalf("probe opened the namespace %d times, want 1", n)
	}
}

func smartFake(t *testing.T) *execxtest.Fake {
	r := execxtest.New()
	r.Set("smartctl --scan --json", fixture(t, "smart-scan.json"), 0)
	r.Set("smartctl -a --json /dev/sda", fixture(t, "smart-sata.json"), 0)
	r.Set("smartctl -a --json /dev/sdc", fixture(t, "smart-unsupported.json"), 1)
	r.Set("smartctl -a --json /dev/nvme0", fixture(t, "smart-nvme.json"), 4)
	return r
}

func TestSmartCollector(t *testing.T) {
	r, clk := smartFake(t), testClock()
	c := newTestSmart(r, clk)
	if u := c.Unsupported(); len(u) != 0 {
		t.Fatalf("Unsupported = %v", u)
	}
	if !c.SnapshotSupported() || c.SnapshotKind() != "smart" {
		t.Fatal("snapshot must be supported with kind smart")
	}
	out, err := c.Collect(context.Background(), 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(out) != 10 {
		t.Fatalf("samples = %d, want 10 (5 SATA + 5 NVMe): %v", len(out), out)
	}
	if got := sampleValue(t, out, metrics.SmartReallocated, "sda"); got != 8 {
		t.Errorf("reallocated = %v", got)
	}

	snap := c.Snapshot()
	var v smartSnapshot
	if err := json.Unmarshal(snap, &v); err != nil {
		t.Fatal(err)
	}
	names := []string{}
	for _, d := range v.Disks {
		names = append(names, d.Name)
	}
	if !reflect.DeepEqual(names, []string{"nvme0", "sda", "sdc"}) {
		t.Fatalf("disks = %v, want sorted by name", names)
	}
	for _, secret := range []string{"WD-WCC7K0AB1234", "S4EWNX0M123456A", "serial", "wwn"} {
		if strings.Contains(string(snap), secret) {
			t.Errorf("snapshot leaks %q", secret)
		}
	}

	// Within 30 minutes Collect replays the cache without running smartctl.
	clk.Advance(29 * time.Minute)
	out, _ = c.Collect(context.Background(), time.Second, nil)
	if len(out) != 10 || r.Count("smartctl -a") != 3 {
		t.Fatalf("cache not replayed: samples=%d smartctl runs=%d", len(out), r.Count("smartctl -a"))
	}
	clk.Advance(time.Minute)
	c.Collect(context.Background(), time.Second, nil)
	if r.Count("smartctl -a") != 6 {
		t.Fatalf("no refresh after 30 minutes: smartctl runs=%d", r.Count("smartctl -a"))
	}
}

func TestSmartCollectorMissingCommand(t *testing.T) {
	c := newTestSmart(execxtest.New(), testClock())
	if u := c.Unsupported(); !reflect.DeepEqual(u, smartMetrics) {
		t.Fatalf("Unsupported = %v, want all", u)
	}
	if c.SnapshotSupported() {
		t.Fatal("snapshot must be unsupported without smartctl")
	}
	out, err := c.Collect(context.Background(), 0, nil)
	if err != nil || len(out) != 0 || c.Snapshot() != nil {
		t.Fatalf("Collect = %v, %v", out, err)
	}
}

func TestSmartCollectorCommandDisappears(t *testing.T) {
	r, clk := smartFake(t), testClock()
	c := newTestSmart(r, clk)
	c.Collect(context.Background(), 0, nil)
	r.SetMissing("smartctl")
	clk.Advance(30 * time.Minute)
	out, _ := c.Collect(context.Background(), 0, nil)
	if len(out) != 0 || c.Snapshot() != nil {
		t.Fatalf("data survived the command disappearing: %v", out)
	}
	if u := c.Unsupported(); !reflect.DeepEqual(u, smartMetrics) {
		t.Fatalf("Unsupported = %v, want all", u)
	}
}

func TestSmartCollectorPermissionDenied(t *testing.T) {
	r, clk := execxtest.New(), testClock()
	r.Set("smartctl --scan --json", fixture(t, "smart-scan.json"), 0)
	for _, d := range []string{"/dev/sda", "/dev/sdc", "/dev/nvme0"} {
		r.Set("smartctl -a --json "+d, fixture(t, "smart-denied.json"), 2)
	}
	c := newTestSmart(r, clk)
	if out, err := c.Collect(context.Background(), 0, nil); err != nil || len(out) != 0 {
		t.Fatalf("Collect = %v, %v", out, err)
	}
	if u := c.Unsupported(); !reflect.DeepEqual(u, smartMetrics) {
		t.Fatalf("Unsupported = %v, want all once every disk was denied", u)
	}
	if c.SnapshotSupported() || c.Snapshot() != nil {
		t.Fatal("snapshot must be unsupported after permission denial")
	}
	runs := r.Count("smartctl")
	clk.Advance(2 * time.Hour)
	c.Collect(context.Background(), 0, nil)
	if r.Count("smartctl") != runs {
		t.Fatal("smartctl was retried after permission was denied")
	}
}

func TestSmartProbeDeniedBeforeHello(t *testing.T) {
	r := execxtest.New()
	r.Set("smartctl --scan --json", fixture(t, "smart-scan.json"), 0)
	for _, d := range []string{"/dev/sda", "/dev/sdc", "/dev/nvme0"} {
		r.Set("smartctl -i --json "+d, fixture(t, "smart-denied-i.json"), 2)
	}
	c := newTestSmart(r, testClock())
	// No Collect has run yet: the very first Unsupported call must already know.
	if u := c.Unsupported(); !reflect.DeepEqual(u, smartMetrics) {
		t.Fatalf("Unsupported = %v, want all", u)
	}
	c.Collect(context.Background(), 0, nil)
	if n := r.Count("smartctl -a"); n != 0 {
		t.Fatalf("smartctl -a ran %d times after a denied probe", n)
	}
}

func TestSmartProbeAllowedDoesNotRepeat(t *testing.T) {
	r := smartFake(t)
	r.Set("smartctl -i --json /dev/sda", fixture(t, "smart-sata.json"), 0)
	c := newTestSmart(r, testClock())
	if u := c.Unsupported(); len(u) != 0 {
		t.Fatalf("Unsupported = %v", u)
	}
	c.Collect(context.Background(), 0, nil)
	if n := r.Count("smartctl -i"); n != 1 {
		t.Fatalf("probe ran %d times, want 1", n)
	}
}

func TestSmartProbeMissingScanIsInconclusive(t *testing.T) {
	r := execxtest.New()
	r.Set("smartctl --version", "", 0) // smartctl exists, but the scan command is unknown to the fake
	c := newTestSmart(r, testClock())
	if u := c.Unsupported(); len(u) != 0 {
		t.Fatalf("Unsupported = %v; an inconclusive probe must not disable the collector", u)
	}
}

func TestSmartSnapshotCapAndTempRange(t *testing.T) {
	disks := make([]smartDisk, 64)
	for i := range disks {
		attrs := make([]smartAttr, 300)
		for j := range attrs {
			attrs[j] = smartAttr{ID: j, Name: strings.Repeat("A", 40), Raw: strings.Repeat("9", 40)}
		}
		disks[i] = smartDisk{Name: "sd" + strings.Repeat("x", 3), Model: "m", Attributes: attrs}
	}
	b, err := marshalSmartSnapshot(disks)
	if err != nil || len(b) > smartMaxSnapshot {
		t.Fatalf("len = %d, err = %v", len(b), err)
	}
	var v smartSnapshot
	if err := json.Unmarshal(b, &v); err != nil || !v.Truncated || len(v.Disks) != 64 {
		t.Fatalf("truncated = %v, disks = %d, err = %v", v.Truncated, len(v.Disks), err)
	}
	_, ss, _ := parseSmart("/dev/sdb", []byte(`{"smart_status":{"passed":true},"temperature":{"current":900}}`))
	if hasSample(ss, metrics.SmartTemp, "sdb") {
		t.Error("absurd temperature must be dropped")
	}
}

func TestSmartProbeOneDeniedOneReadableStaysSupported(t *testing.T) {
	r := smartFake(t)
	r.Set("smartctl -i --json /dev/sda", fixture(t, "smart-denied-i.json"), 2)
	r.Set("smartctl -i --json /dev/sdc", fixture(t, "smart-sata.json"), 0)
	c := newTestSmart(r, testClock())
	if u := c.Unsupported(); len(u) != 0 {
		t.Fatalf("Unsupported = %v; one denied device must not disable SMART", u)
	}
	if out, _ := c.Collect(context.Background(), 0, nil); len(out) == 0 {
		t.Fatal("collector produced nothing")
	}
}

func TestSmartDeniedOnlyCountsErrorOpenFailures(t *testing.T) {
	warn := `{"smartctl":{"messages":[{"string":"Smartctl open device: /dev/sda failed: Permission denied","severity":"warning"}]}}`
	other := `{"smartctl":{"messages":[{"string":"Permission denied reading log","severity":"error"}]}}`
	if smartDenied([]byte(warn)) || smartDenied([]byte(other)) {
		t.Error("only error-severity open-device failures may count as denied")
	}
	if !smartDenied([]byte(fixture(t, "smart-denied-i.json"))) {
		t.Error("real denial not recognised")
	}
}
