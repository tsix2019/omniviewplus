package collector

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/tsix2019/omniviewplus/agent/execx/execxtest"
)

// reasonOf returns the collector's explanation, failing when it has none.
func reasonOf(t *testing.T, c Collector) string {
	t.Helper()
	e, ok := c.(Explainer)
	if !ok {
		t.Fatalf("%T does not implement Explainer", c)
	}
	return e.UnsupportedReason()
}

func wantReason(t *testing.T, what string, c Collector, parts ...string) {
	t.Helper()
	got := reasonOf(t, c)
	if len(parts) == 0 {
		if got != "" {
			t.Errorf("%s: reason = %q, want none", what, got)
		}
		return
	}
	for _, p := range parts {
		if !strings.Contains(got, p) {
			t.Errorf("%s: reason = %q, want it to mention %q", what, got, p)
		}
	}
}

func TestUnsupportedReasons(t *testing.T) {
	// SMART: smartctl missing, then every disk denied, then readable.
	wantReason(t, "smart missing", newTestSmart(execxtest.New(), testClock()), "smartctl", "OVP_SMARTCTL")
	denied := execxtest.New()
	denied.Set("smartctl --scan --json", fixture(t, "smart-scan.json"), 0)
	for _, d := range []string{"/dev/sda", "/dev/sdc", "/dev/nvme0"} {
		denied.Set("smartctl -i --json "+d, fixture(t, "smart-denied-i.json"), 2)
	}
	sd := newTestSmart(denied, testClock())
	wantReason(t, "smart denied", sd, "permission denied")
	if !sd.AccessDenied() {
		t.Error("smart: AccessDenied = false for denied disks")
	}
	if m := newTestSmart(execxtest.New(), testClock()); m.AccessDenied() {
		t.Error("smart: a missing smartctl is not a permission problem")
	}
	ok := smartFake(t)
	ok.Set("smartctl -i --json /dev/sda", fixture(t, "smart-sata.json"), 0)
	wantReason(t, "smart readable", newTestSmart(ok, testClock()))

	// GPU: no vendor tool or card.
	g := newGPU()
	g.preset = &DeepOptions{Runner: execxtest.New(), Clock: testClock(), SysRoot: filepath.Join("testdata", "sysfs", "empty"), Inline: true}
	wantReason(t, "gpu none", g, "nvidia-smi")
	nv := execxtest.New()
	nv.Set("nvidia-smi x", "", 0)
	g = newGPU()
	g.preset = &DeepOptions{Runner: nv, Clock: testClock(), SysRoot: filepath.Join("testdata", "sysfs", "empty"), Inline: true}
	wantReason(t, "gpu nvidia", g)

	// Pools: nothing found.
	p := newPools()
	p.preset = &DeepOptions{Runner: execxtest.New(), Clock: testClock(), ProcRoot: t.TempDir(), Inline: true}
	wantReason(t, "pools none", p, "zpool", "btrfs", "mdstat")

	// Services: inside a container, then a host without systemd or package manager.
	s := newTestServices(execxtest.New(), testClock(), false)
	s.containerized = func() bool { return true }
	wantReason(t, "services contained", s, "container")
	wantReason(t, "services bare", newTestServices(execxtest.New(), testClock(), false), "systemd", "package manager")

	// Containers: no socket.
	cm := newTestContainers("unix:///nonexistent/ovp-test/docker.sock", testClock())
	wantReason(t, "containers missing", cm, "/nonexistent/ovp-test/docker.sock")
	if cm.AccessDenied() {
		t.Error("containers: a missing socket is not a permission problem")
	}
	wantReason(t, "containers bad host", newTestContainers("ftp://x", testClock()), "docker_host")

	// Sensors: an empty sysfs.
	sn := &sensorsCollector{}
	sn.preset = &DeepOptions{SysRoot: filepath.Join("testdata", "sysfs", "empty")}
	wantReason(t, "sensors none", sn, "hwmon")

	// Stubs.
	stub := "not available on "
	if liteBuild {
		stub = "ovp_lite"
	}
	wantReason(t, "stub", unsupportedOnly{name: "gpu", metrics: gpuMetrics}, stub)
}
