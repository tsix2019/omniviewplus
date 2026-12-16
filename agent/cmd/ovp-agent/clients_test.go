package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/agent/collector"
	"github.com/tsix2019/omniviewplus/agent/config"
	"github.com/tsix2019/omniviewplus/agent/execx/execxtest"
	"github.com/tsix2019/omniviewplus/internal/clock"
	"github.com/tsix2019/omniviewplus/proto/capability"
	"github.com/tsix2019/omniviewplus/proto/metrics"
)

func TestSetupClientsPassesTheConfiguration(t *testing.T) {
	t.Cleanup(func() { collector.SetClientsOptions(collector.ClientsOptions{}) })

	setupClients(&config.Config{Clients: true, ClientsLeases: "/var/run/x.leases"})
	if got := collector.CurrentClientsOptions(); !got.Enabled || got.LeasesFile != "/var/run/x.leases" {
		t.Errorf("options = %+v", got)
	}
	setupClients(&config.Config{})
	if got := collector.CurrentClientsOptions(); got.Enabled || got.LeasesFile != collector.DefaultLeasesFile {
		t.Errorf("default options = %+v", got)
	}
}

// LAN identifiers of the fake router below. None of them may ever reach the
// diagnose output, which users paste into public bug reports. The addresses
// are from TEST-NET-2 (RFC 5737), so the host's own addresses, printed under
// "network addresses", cannot collide with them.
var fakeClientIdentifiers = []string{
	"a4:83:e7:12:34:56", "3c:22:fb:aa:bb:01", "b8:27:eb:01:02:03",
	"a4:83:e7", "3c:22:fb", "b8:27:eb",
	"198.51.100.23", "198.51.100.40", "198.51.100.50",
	"Alice-iPhone", "kitchen-tablet-7f3a",
}

const (
	fakeNlbw = `{"columns":["mac","conns","rx_bytes","rx_pkts","tx_bytes","tx_pkts"],"data":[` +
		`["a4:83:e7:12:34:56",152,734003200,512345,52428800,210000],` +
		`["3c:22:fb:aa:bb:01",37,125829120,98000,10485760,41000],` +
		`["b8:27:eb:01:02:03",12,1048576,900,524288,700]]}`
	fakeLeases = "1767225600 a4:83:e7:12:34:56 198.51.100.23 Alice-iPhone 01:a4:83:e7:12:34:56\n" +
		"1767225600 3c:22:fb:aa:bb:01 198.51.100.40 kitchen-tablet-7f3a *\n" +
		"1767229200 b8:27:eb:01:02:03 198.51.100.50 * *\n"
)

// fakeRouter makes every collector run its commands on a fake runner on
// which nlbw exists, and returns a configuration with the clients collector
// on. Only for a child process: the registered collector reads its options
// once, at its first use.
func fakeRouter(t *testing.T) *config.Config {
	r := execxtest.New()
	r.Set("nlbw -c json -g mac", fakeNlbw, 0)
	setDeepOptions = func(o collector.DeepOptions) {
		o.Runner = r
		collector.SetDeepOptions(o)
	}
	leases := filepath.Join(t.TempDir(), "dhcp.leases")
	if err := os.WriteFile(leases, []byte(fakeLeases), 0o600); err != nil {
		t.Fatal(err)
	}
	return &config.Config{Collectors: "all", ProbeAllow: "local", LogLevel: "warn",
		Clients: true, ClientsLeases: leases}
}

// inChild runs the test named name in a new process with OVP_TEST_CHILD set
// and returns its output. The clients collector freezes its options at its
// first use, which other tests of this process may already have made.
// It reports false where the real collector is not built: outside Linux, and
// with -tags ovp_no_router.
func inChild(t *testing.T, name string) (string, bool) {
	t.Helper()
	if runtime.GOOS != "linux" || len(collector.Unknown("clients")) > 0 {
		return "", false
	}
	cmd := exec.Command(os.Args[0], "-test.run=^"+name+"$", "-test.count=1")
	cmd.Env = append(os.Environ(), "OVP_TEST_CHILD="+name)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("child %s: %v\n%s", name, err, out)
	}
	return string(out), true
}

// Task 3 review, gate a: with the collector on and nlbw answering, diagnose
// prints how many clients there are, never their MAC addresses, IP
// addresses or host names. Gate c: setupClients runs before diagnose first
// touches a collector, or the snapshot would be "not supported".
func TestDiagnoseNeverPrintsClientIdentifiers(t *testing.T) {
	if os.Getenv("OVP_TEST_CHILD") == t.Name() {
		cfg := fakeRouter(t)
		var out bytes.Buffer
		origErr := stderr
		stderr = &out
		defer func() { stderr = origErr }()
		clk := clock.NewFake(time.Unix(1_800_000_000, 0))
		done := make(chan int, 1)
		go func() { done <- diagnose(context.Background(), &out, cfg, clk) }()
		clk.BlockUntil(1)
		// Past the collector's 60-second interval: the second reading runs
		// nlbw again, so client samples reach the sample list too.
		clk.Advance(61 * time.Second)
		select {
		case code := <-done:
			if code != 0 {
				t.Errorf("exit code %d", code)
			}
		case <-time.After(30 * time.Second):
			t.Fatal("diagnose did not finish")
		}
		fmt.Print(out.String())
		return
	}
	out, ok := inChild(t, t.Name())
	if !ok {
		t.Skip("the clients collector is built on Linux only, without ovp_no_router")
	}
	for _, want := range []string{
		"\n  clients     ok\n",
		"\nsnapshot clients:\n  3 clients reported (total 3)",
		"client.*",
		capability.ForSnapshot(capability.KindClients),
	} {
		if !strings.Contains(out, want) {
			t.Errorf("diagnose output lacks %q:\n%s", want, out)
		}
	}
	for _, bad := range fakeClientIdentifiers {
		if strings.Contains(out, bad) {
			t.Errorf("diagnose output contains the client identifier %q:\n%s", bad, out)
		}
	}
	if strings.Contains(out, metrics.ClientRxBPS+"{") {
		t.Errorf("diagnose lists client samples:\n%s", out)
	}
}

// Task 3 review, gate c: serve configures the clients collector before the
// first Hello is computed, so the Hello offers the clients snapshot.
func TestServeOffersTheClientsSnapshot(t *testing.T) {
	if os.Getenv("OVP_TEST_CHILD") == t.Name() {
		cfg := fakeRouter(t)
		_, errOut := capture(t)
		hub := newMiniHub(t, "ovp_dev_issued")
		cfg.Hub, cfg.EnrollToken, cfg.StateDir = hub.srv.URL, "ovp_enr_test", t.TempDir()
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan int, 1)
		go func() { done <- serve(ctx, cfg, clock.Real(), func(int) {}) }()
		hello := wait(t, hub.hellos, "Hello")
		if !capability.Has(hello.GetCapabilities(), capability.ForSnapshot(capability.KindClients)) {
			t.Errorf("Hello.Capabilities = %v, want %s", hello.GetCapabilities(), capability.ForSnapshot(capability.KindClients))
		}
		for _, m := range hello.GetUnsupportedMetrics() {
			if metrics.IsClient(m) {
				t.Errorf("Hello.UnsupportedMetrics = %v", hello.GetUnsupportedMetrics())
			}
		}
		cancel()
		if code := wait(t, done, "serve to return"); code != 0 {
			t.Errorf("exit code %d, stderr:\n%s", code, errOut)
		}
		return
	}
	if _, ok := inChild(t, t.Name()); !ok {
		t.Skip("the clients collector is built on Linux only, without ovp_no_router")
	}
}

// Builds whose diagnose does not hide client samples (diagnose_clients_other.go)
// must not have a clients collector that can produce them: porting the
// collector to another platform has to move the redaction along with it.
func TestClientsRedactionFollowsTheCollector(t *testing.T) {
	if hiddenSample(metrics.ClientRxBPS) {
		return // diagnose_clients.go: diagnose hides them
	}
	if got := clientsSummary([]byte(`{"clients":[{"mac":"a4:83:e7:12:34:56"}],"total":1}`)); strings.Contains(got, "a4:83") {
		t.Errorf("clientsSummary = %q", got)
	}
	for _, c := range collector.Enabled("clients") {
		if _, ok := c.(collector.Snapshotter); ok {
			t.Errorf("collector %q offers a snapshot, but diagnose does not hide clients snapshots in this build", c.Name())
		}
		out, _ := c.Collect(context.Background(), time.Second, nil)
		for _, s := range out {
			if metrics.IsClient(s.Metric) {
				t.Errorf("collector %q produced %s, but diagnose does not hide client samples in this build", c.Name(), s.Metric)
			}
		}
		if got := strings.Join(c.Unsupported(), ","); got != strings.Join(metrics.ClientNames(), ",") {
			t.Errorf("collector %q: Unsupported() = %q, want every client metric", c.Name(), got)
		}
	}
}
