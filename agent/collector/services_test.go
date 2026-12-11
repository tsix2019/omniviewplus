package collector

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/agent/execx"
	"github.com/tsix2019/omniviewplus/agent/execx/execxtest"
	"github.com/tsix2019/omniviewplus/internal/clock"
	"github.com/tsix2019/omniviewplus/proto/metrics"
)

const systemctlCmd = "systemctl list-units --state=failed --output=json --no-pager --no-legend --plain"

func TestParseFailedUnits(t *testing.T) {
	want := []failedUnit{
		{Unit: "nginx.service", Description: "A high performance web server and a reverse proxy server"},
		{Unit: "backup.service", Description: "Nightly backup"},
	}
	if got := parseFailedUnits([]byte(fixture(t, "systemctl-failed.json"))); !reflect.DeepEqual(got, want) {
		t.Errorf("json: %+v", got)
	}
	if got := parseFailedUnits([]byte(fixture(t, "systemctl-failed-plain.txt"))); !reflect.DeepEqual(got, want) {
		t.Errorf("plain: %+v", got)
	}
	bullet := "● nginx.service loaded failed failed A high performance web server and a reverse proxy server\n"
	if got := parseFailedUnits([]byte(bullet)); len(got) != 1 || got[0].Unit != "nginx.service" {
		t.Errorf("bullet: %+v", got)
	}
	for _, empty := range []string{"[]", "", "\n", "0 loaded units listed.\n"} {
		if got := parseFailedUnits([]byte(empty)); got == nil || len(got) != 0 {
			t.Errorf("%q: got %#v, want empty non-nil slice", empty, got)
		}
	}
}

func TestCountPackages(t *testing.T) {
	cases := []struct {
		name    string
		count   func(execx.Result) int
		fixture string
		exit    int
		want    int
	}{
		{"apt", countApt, "apt-upgradable.txt", 0, 3},
		{"dnf updates", countDnf, "dnf-check-update.txt", 100, 2},
		{"dnf none", countDnf, "", 0, 0},
		{"dnf error", countDnf, "", 1, -1},
		{"apk", countApk, "apk-version.txt", 0, 2},
		{"opkg", countOpkg, "opkg-upgradable.txt", 0, 2},
	}
	for _, tc := range cases {
		out := ""
		if tc.fixture != "" {
			out = fixture(t, tc.fixture)
		}
		if got := tc.count(execx.Result{Stdout: []byte(out), ExitCode: tc.exit}); got != tc.want {
			t.Errorf("%s: got %d, want %d", tc.name, got, tc.want)
		}
	}
}

func newTestServices(r *execxtest.Fake, clk clock.Clock, booted bool) *servicesCollector {
	c := newServices()
	c.preset = &DeepOptions{Runner: r, Clock: clk, Inline: true}
	c.booted = func() bool { return booted }
	c.containerized = func() bool { return false }
	return c
}

func TestServicesCollector(t *testing.T) {
	r, clk := execxtest.New(), testClock()
	r.Set(systemctlCmd, fixture(t, "systemctl-failed.json"), 0)
	r.Set("apt list --upgradable", fixture(t, "apt-upgradable.txt"), 0)
	r.Set("opkg list-upgradable", fixture(t, "opkg-upgradable.txt"), 0) // apt comes first and wins
	c := newTestServices(r, clk, true)
	ctx := context.Background()

	if u := c.Unsupported(); len(u) != 0 {
		t.Fatalf("Unsupported = %v", u)
	}
	out, err := c.Collect(ctx, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := sampleValue(t, out, metrics.SvcFailed, ""); got != 2 {
		t.Errorf("svc.failed = %v", got)
	}
	if got := sampleValue(t, out, metrics.PkgUpdates, ""); got != 3 {
		t.Errorf("pkg.updates = %v", got)
	}
	var snap servicesSnapshot
	if err := json.Unmarshal(c.Snapshot(), &snap); err != nil {
		t.Fatal(err)
	}
	if len(snap.FailedUnits) != 2 || snap.FailedUnits[0].Unit != "nginx.service" || snap.PkgManager != "apt" || snap.PkgUpdates != 3 {
		t.Fatalf("snapshot = %+v", snap)
	}
	if r.Count("opkg") != 0 {
		t.Error("only the first available package manager may be used")
	}

	clk.Advance(5 * time.Minute)
	c.Collect(ctx, 0, nil)
	if r.Count("systemctl") != 2 || r.Count("apt") != 1 {
		t.Fatalf("after 5m: systemctl=%d apt=%d, want 2 and 1", r.Count("systemctl"), r.Count("apt"))
	}
	clk.Advance(6 * time.Hour)
	c.Collect(ctx, 0, nil)
	if r.Count("apt") != 2 {
		t.Fatalf("after 6h: apt=%d, want 2", r.Count("apt"))
	}
}

func TestServicesWithoutSystemd(t *testing.T) {
	r := execxtest.New()
	r.Set(systemctlCmd, "", 1) // binary exists but the machine was not booted with systemd
	r.Set("apk version -l <", fixture(t, "apk-version.txt"), 0)
	c := newTestServices(r, testClock(), false)
	if u := c.Unsupported(); !reflect.DeepEqual(u, []string{metrics.SvcFailed}) {
		t.Fatalf("Unsupported = %v, want [svc.failed]", u)
	}
	out, _ := c.Collect(context.Background(), 0, nil)
	if hasSample(out, metrics.SvcFailed, "") {
		t.Error("svc.failed reported without systemd")
	}
	if got := sampleValue(t, out, metrics.PkgUpdates, ""); got != 2 {
		t.Errorf("pkg.updates = %v", got)
	}
	var snap servicesSnapshot
	json.Unmarshal(c.Snapshot(), &snap)
	if snap.FailedUnits == nil || len(snap.FailedUnits) != 0 || snap.PkgManager != "apk" {
		t.Fatalf("snapshot = %+v", snap)
	}
}

func TestServicesNoPackageManager(t *testing.T) {
	r := execxtest.New()
	r.Set(systemctlCmd, "[]", 0)
	c := newTestServices(r, testClock(), true)
	if u := c.Unsupported(); !reflect.DeepEqual(u, []string{metrics.PkgUpdates}) {
		t.Fatalf("Unsupported = %v, want [pkg.updates]", u)
	}
	out, _ := c.Collect(context.Background(), 0, nil)
	if got := sampleValue(t, out, metrics.SvcFailed, ""); got != 0 {
		t.Errorf("svc.failed = %v, want 0", got)
	}
	var snap servicesSnapshot
	json.Unmarshal(c.Snapshot(), &snap)
	if snap.PkgManager != "" || snap.PkgUpdates != -1 {
		t.Fatalf("snapshot = %+v, want pkg_manager \"\" and pkg_updates -1", snap)
	}
}

func TestServicesNothing(t *testing.T) {
	c := newTestServices(execxtest.New(), testClock(), true)
	if u := c.Unsupported(); !reflect.DeepEqual(u, servicesMetrics) {
		t.Fatalf("Unsupported = %v, want all", u)
	}
	out, _ := c.Collect(context.Background(), 0, nil)
	if len(out) != 0 || c.Snapshot() != nil || c.SnapshotSupported() {
		t.Fatalf("unexpected data: %v", out)
	}
}

func TestServicesUnsupportedInContainer(t *testing.T) {
	r := execxtest.New()
	r.Set(systemctlCmd, "[]", 0)
	r.Set("apk version -l <", fixture(t, "apk-version.txt"), 0) // the container's own packages
	c := newTestServices(r, testClock(), true)
	c.containerized = func() bool { return true }
	if u := c.Unsupported(); !reflect.DeepEqual(u, servicesMetrics) {
		t.Fatalf("Unsupported = %v, want all", u)
	}
	out, _ := c.Collect(context.Background(), 0, nil)
	if len(out) != 0 || c.Snapshot() != nil || c.SnapshotSupported() || r.Count("apk") != 0 || r.Count("systemctl") != 0 {
		t.Fatalf("a containerized agent must not run host tools: %v", out)
	}
}

func TestServicesPermissionProblemsStayQuiet(t *testing.T) {
	r, clk := execxtest.New(), testClock()
	r.Set(systemctlCmd, "Failed to connect to bus: Permission denied\n", 1)
	r.Set("dnf -q check-update", "Error: This command has to be run with superuser privileges\n", 1)
	c := newTestServices(r, clk, true)
	out, err := c.Collect(context.Background(), 0, nil)
	if err != nil || len(out) != 0 || c.Snapshot() != nil {
		t.Fatalf("unreadable sources must yield no data: %v %v", out, err)
	}
	for i := 0; i < 3; i++ { // no retry storm: the refresher keeps its interval
		clk.Advance(time.Minute)
		c.Collect(context.Background(), 0, nil)
	}
	if r.Count("systemctl") != 1 || r.Count("dnf") != 1 {
		t.Fatalf("systemctl=%d dnf=%d, want 1 each", r.Count("systemctl"), r.Count("dnf"))
	}
}
