package collector

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/agent/execx"
	"github.com/tsix2019/omniviewplus/agent/execx/execxtest"
	"github.com/tsix2019/omniviewplus/internal/clock"
	"github.com/tsix2019/omniviewplus/proto/capability"
	"github.com/tsix2019/omniviewplus/proto/metrics"
)

const nlbwCmd = "nlbw -c json -g mac"

func newTestClients(r *execxtest.Fake, clk clock.Clock, enabled bool) *clientsCollector {
	c := newClients()
	c.preset = &DeepOptions{Runner: r, Clock: clk, Inline: true}
	c.copts = &ClientsOptions{Enabled: enabled, LeasesFile: filepath.Join("testdata", "dhcp.leases")}
	return c
}

// clientValue finds one sample; ok is false when it is absent.
func clientValue(out []Sample, metric, label string) (float64, bool) {
	for _, s := range out {
		if s.Metric == metric && s.Label == label {
			return s.Value, true
		}
	}
	return 0, false
}

type testClientsSnap struct {
	Clients []struct {
		MAC      string `json:"mac"`
		IP       string `json:"ip"`
		Hostname string `json:"hostname"`
	} `json:"clients"`
	Total int `json:"total"`
}

func decodeClientsSnap(t *testing.T, b []byte) testClientsSnap {
	t.Helper()
	var s testClientsSnap
	if err := json.Unmarshal(b, &s); err != nil {
		t.Fatalf("snapshot %q: %v", b, err)
	}
	return s
}

func TestClientsOffByDefault(t *testing.T) {
	r, clk := execxtest.New(), testClock()
	r.Set(nlbwCmd, fixture(t, "nlbw/t0.json"), 0)
	c := newTestClients(r, clk, false)
	if u := c.Unsupported(); len(u) != 0 {
		t.Errorf("Unsupported() = %v; nlbw is present", u)
	}
	out, err := c.Collect(context.Background(), 0, nil)
	if err != nil || len(out) != 0 {
		t.Fatalf("Collect() = %v, %v; want nothing while disabled", out, err)
	}
	if c.SnapshotSupported() || c.SnapshotKind() != capability.KindClients {
		t.Errorf("SnapshotSupported() = %v, kind %q", c.SnapshotSupported(), c.SnapshotKind())
	}
	if n := r.Count("nlbw"); n != 0 {
		t.Errorf("nlbw ran %d times while disabled", n)
	}
}

func TestClientsUnsupportedWithoutNlbw(t *testing.T) {
	r, clk := execxtest.New(), testClock() // every command is missing
	c := newTestClients(r, clk, true)
	if got := strings.Join(c.Unsupported(), ","); got != strings.Join(metrics.ClientNames(), ",") {
		t.Errorf("Unsupported() = %q", got)
	}
	if out, _ := c.Collect(context.Background(), 0, nil); len(out) != 0 || c.SnapshotSupported() {
		t.Errorf("Collect() = %v, snapshot %v", out, c.SnapshotSupported())
	}
}

func TestClientsTotalsThenRates(t *testing.T) {
	ctx := context.Background()
	r, clk := execxtest.New(), testClock()
	r.Set(nlbwCmd, fixture(t, "nlbw/t0.json"), 0)
	c := newTestClients(r, clk, true)
	if !c.SnapshotSupported() {
		t.Fatal("SnapshotSupported() = false while enabled with nlbw present")
	}

	out, _ := c.Collect(ctx, 0, nil)
	if v, ok := clientValue(out, metrics.ClientRxTotal, "a4:83:e7:12:34:56"); !ok || v != 734003200 {
		t.Errorf("rx_total = %v, %v", v, ok)
	}
	if v, ok := clientValue(out, metrics.ClientTxTotal, "b8:27:eb:01:02:03"); !ok || v != 524288 {
		t.Errorf("tx_total = %v, %v", v, ok)
	}
	if _, ok := clientValue(out, metrics.ClientRxBPS, "a4:83:e7:12:34:56"); ok {
		t.Error("a rate was reported on the first reading")
	}
	if len(out) != 6 {
		t.Errorf("first round: %d samples, want 6 (3 clients x 2 totals)", len(out))
	}
	snap := decodeClientsSnap(t, c.Snapshot())
	if snap.Total != 3 || len(snap.Clients) != 3 {
		t.Fatalf("snapshot = %+v", snap)
	}
	if snap.Clients[0].MAC != "a4:83:e7:12:34:56" || snap.Clients[0].Hostname != "Alice-iPhone" || snap.Clients[0].IP != "192.168.1.23" {
		t.Errorf("first client = %+v", snap.Clients[0])
	}

	// The same reading is reported once only; nlbw is not run again before 60 s.
	if again, _ := c.Collect(ctx, 0, nil); len(again) != 0 {
		t.Errorf("second Collect within the interval returned %d samples", len(again))
	}
	if n := r.Count("nlbw"); n != 1 {
		t.Errorf("nlbw ran %d times, want 1", n)
	}

	clk.Advance(60 * time.Second)
	r.Set(nlbwCmd, fixture(t, "nlbw/t1.json"), 0)
	out, _ = c.Collect(ctx, 0, nil)
	for _, w := range []struct {
		metric, mac string
		want        float64
	}{
		{metrics.ClientRxBPS, "a4:83:e7:12:34:56", 1_000_000},
		{metrics.ClientTxBPS, "a4:83:e7:12:34:56", 100_000},
		{metrics.ClientRxBPS, "3c:22:fb:aa:bb:01", 100_000},
		{metrics.ClientTxBPS, "3c:22:fb:aa:bb:01", 10_000},
		{metrics.ClientRxBPS, "b8:27:eb:01:02:03", 0},
		{metrics.ClientRxTotal, "f0:18:98:44:55:66", 2_000_000},
	} {
		if v, ok := clientValue(out, w.metric, w.mac); !ok || v != w.want {
			t.Errorf("%s{%s} = %v, %v; want %v", w.metric, w.mac, v, ok, w.want)
		}
	}
	if _, ok := clientValue(out, metrics.ClientRxBPS, "f0:18:98:44:55:66"); ok {
		t.Error("a client seen for the first time got a rate")
	}
	order := decodeClientsSnap(t, c.Snapshot()).Clients
	if order[0].MAC != "a4:83:e7:12:34:56" || order[1].MAC != "3c:22:fb:aa:bb:01" {
		t.Errorf("snapshot order = %+v; want the busiest client first", order)
	}
}

func TestClientsCounterReset(t *testing.T) {
	ctx := context.Background()
	r, clk := execxtest.New(), testClock()
	c := newTestClients(r, clk, true)
	r.Set(nlbwCmd, fixture(t, "nlbw/t1.json"), 0)
	c.Collect(ctx, 0, nil)

	clk.Advance(60 * time.Second)
	r.Set(nlbwCmd, fixture(t, "nlbw/reset.json"), 0)
	out, _ := c.Collect(ctx, 0, nil)
	if _, ok := clientValue(out, metrics.ClientRxBPS, "a4:83:e7:12:34:56"); ok {
		t.Error("a rate was reported across a counter reset")
	}
	if v, _ := clientValue(out, metrics.ClientRxTotal, "a4:83:e7:12:34:56"); v != 1000 {
		t.Errorf("rx_total after reset = %v, want 1000", v)
	}
	if v, _ := clientValue(out, metrics.ClientRxBPS, "3c:22:fb:aa:bb:01"); v != 100_000 {
		t.Errorf("unaffected client rx_bps = %v, want 100000", v)
	}

	// The reset value is the new baseline.
	clk.Advance(60 * time.Second)
	r.Set(nlbwCmd, `{"columns":["mac","rx_bytes","tx_bytes"],"data":[["a4:83:e7:12:34:56",61000,6500]]}`, 0)
	out, _ = c.Collect(ctx, 0, nil)
	if v, _ := clientValue(out, metrics.ClientRxBPS, "a4:83:e7:12:34:56"); v != 1000 {
		t.Errorf("rx_bps after the reset = %v, want 1000", v)
	}
}

// nlbwRows builds nlbw JSON for n clients; client i has counters i*step.
func nlbwRows(n int, step uint64) string {
	var b strings.Builder
	b.WriteString(`{"columns":["mac","conns","rx_bytes","rx_pkts","tx_bytes","tx_pkts"],"data":[`)
	for i := 0; i < n; i++ {
		if i > 0 {
			b.WriteByte(',')
		}
		fmt.Fprintf(&b, `["02:00:00:00:%02x:%02x",1,%d,1,%d,1]`, i/256, i%256, uint64(i)*step, uint64(i)*step/10)
	}
	b.WriteString("]}")
	return b.String()
}

func TestClientsTop64(t *testing.T) {
	ctx := context.Background()
	r, clk := execxtest.New(), testClock()
	c := newTestClients(r, clk, true)
	r.Set(nlbwCmd, nlbwRows(100, 1000), 0)
	c.Collect(ctx, 0, nil)
	clk.Advance(60 * time.Second)
	r.Set(nlbwCmd, nlbwRows(100, 7000), 0) // client i moved i*6000 bytes in, i*600 out
	out, _ := c.Collect(ctx, 0, nil)
	if len(out) != 64*4 {
		t.Fatalf("%d samples, want %d (64 clients x 4 metrics)", len(out), 64*4)
	}
	if _, ok := clientValue(out, metrics.ClientRxBPS, "02:00:00:00:00:24"); !ok { // client 36, the 64th busiest
		t.Error("client 36 is missing")
	}
	if _, ok := clientValue(out, metrics.ClientRxTotal, "02:00:00:00:00:23"); ok { // client 35
		t.Error("client 35 is reported although 64 clients are busier")
	}
	snap := decodeClientsSnap(t, c.Snapshot())
	if snap.Total != 100 || len(snap.Clients) != 64 || snap.Clients[0].MAC != "02:00:00:00:00:63" {
		t.Errorf("snapshot total %d, %d clients, first %+v", snap.Total, len(snap.Clients), snap.Clients[0])
	}
}

func TestClientsNlbwFailureReportsNothing(t *testing.T) {
	r, clk := execxtest.New(), testClock()
	r.Set(nlbwCmd, "", 1) // nlbwmon is not running: nlbw cannot reach its socket
	c := newTestClients(r, clk, true)
	if out, _ := c.Collect(context.Background(), 0, nil); len(out) != 0 {
		t.Errorf("Collect() = %v", out)
	}
	if len(c.Unsupported()) != 0 || !c.SnapshotSupported() {
		t.Error("a failing nlbwmon must not turn the collector into 'unsupported'")
	}
}

// TestClientsMemoryBudget bounds what the collector keeps between rounds.
// Acceptance criterion 5 allows about 3 MB more resident memory on the
// router; the collector's own retained state must stay far below that even
// with 2000 clients (the rest is checked on a real router, Task 12).
func TestClientsMemoryBudget(t *testing.T) {
	ctx := context.Background()
	r, clk := execxtest.New(), testClock()
	c := newTestClients(r, clk, true)
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	for i := 1; i <= 20; i++ {
		r.Set(nlbwCmd, nlbwRows(2000, uint64(i)*1000), 0)
		c.Collect(ctx, 0, nil)
		clk.Advance(60 * time.Second)
	}
	r.Set(nlbwCmd, "", 1) // drop the last fake output so only the collector's state remains
	runtime.GC()
	runtime.ReadMemStats(&after)
	runtime.KeepAlive(c)
	retained := int64(after.HeapAlloc) - int64(before.HeapAlloc)
	t.Logf("retained %d bytes with 2000 clients", retained)
	if retained > 1<<20 {
		t.Errorf("collector retains %d bytes with 2000 clients, want at most 1 MiB", retained)
	}
	if len(c.prev) != 2000 {
		t.Errorf("tracking %d clients, want 2000", len(c.prev))
	}
}

// nlbwOne is nlbw JSON with one row per MAC, given as mac, rx, tx triples.
func nlbwOne(rows ...any) string {
	var b strings.Builder
	b.WriteString(`{"columns":["mac","conns","rx_bytes","rx_pkts","tx_bytes","tx_pkts"],"data":[`)
	for i := 0; i+2 < len(rows); i += 3 {
		if i > 0 {
			b.WriteByte(',')
		}
		fmt.Fprintf(&b, `[%q,1,%d,1,%d,1]`, rows[i], rows[i+1], rows[i+2])
	}
	b.WriteString("]}")
	return b.String()
}

// collectAt sets the nlbw output, collects and moves the clock on by 60 s.
func collectAt(t *testing.T, c *clientsCollector, r *execxtest.Fake, clk *clock.Fake, out string) []Sample {
	t.Helper()
	r.Set(nlbwCmd, out, 0)
	s, err := c.Collect(context.Background(), 0, nil)
	if err != nil {
		t.Fatalf("Collect: %v", err)
	}
	clk.Advance(60 * time.Second)
	return s
}

const (
	macA = "a4:83:e7:12:34:56"
	macB = "3c:22:fb:aa:bb:01"
)

// A counter that wraps (or saturates at the uint64 maximum and then starts
// over) only ever looks like a decrease: no rate, the new value is the base.
func TestClientsCounterWrap(t *testing.T) {
	r, clk := execxtest.New(), testClock()
	c := newTestClients(r, clk, true)
	collectAt(t, c, r, clk, nlbwOne(macA, uint64(math.MaxUint64-100), 5000))
	out := collectAt(t, c, r, clk, nlbwOne(macA, 400, 5600))
	if _, ok := clientValue(out, metrics.ClientRxBPS, macA); ok {
		t.Error("a rate was reported across a wrapped counter")
	}
	if _, ok := clientValue(out, metrics.ClientTxBPS, macA); ok {
		t.Error("tx_bps was reported although rx went backwards")
	}
	if v, _ := clientValue(out, metrics.ClientRxTotal, macA); v != 400 {
		t.Errorf("rx_total = %v, want 400", v)
	}
	out = collectAt(t, c, r, clk, nlbwOne(macA, 6400, 5600))
	if v, _ := clientValue(out, metrics.ClientRxBPS, macA); v != 100 {
		t.Errorf("rx_bps after the wrap = %v, want 100", v)
	}
}

// nlbwmon restarted after a crash restores its last commit (commit_interval,
// 24 h by default): every counter goes back at once. No rate that round,
// then rates again from the restored values.
func TestClientsRestoreAfterNlbwmonRestart(t *testing.T) {
	r, clk := execxtest.New(), testClock()
	c := newTestClients(r, clk, true)
	collectAt(t, c, r, clk, nlbwOne(macA, 9_000_000, 900_000, macB, 5_000_000, 500_000))
	// nlbwmon is restarting: its socket is gone for one round.
	r.Set(nlbwCmd, "", 1)
	c.Collect(context.Background(), 0, nil)
	clk.Advance(60 * time.Second)
	out := collectAt(t, c, r, clk, nlbwOne(macA, 7_000_000, 700_000, macB, 4_000_000, 500_000))
	for _, m := range []string{metrics.ClientRxBPS, metrics.ClientTxBPS} {
		for _, mac := range []string{macA, macB} {
			if _, ok := clientValue(out, m, mac); ok {
				t.Errorf("%s{%s} reported across the restore", m, mac)
			}
		}
	}
	if len(out) != 4 {
		t.Errorf("%d samples, want the 4 totals", len(out))
	}
	out = collectAt(t, c, r, clk, nlbwOne(macA, 7_060_000, 706_000, macB, 4_000_000, 500_000))
	if v, _ := clientValue(out, metrics.ClientRxBPS, macA); v != 1000 {
		t.Errorf("rx_bps = %v, want 1000", v)
	}
	if v, ok := clientValue(out, metrics.ClientTxBPS, macB); !ok || v != 0 {
		t.Errorf("idle client tx_bps = %v, %v; want 0", v, ok)
	}
}

// A failed round keeps the baseline: the next reading's rate covers both
// intervals.
func TestClientsRateSpansAFailedRound(t *testing.T) {
	r, clk := execxtest.New(), testClock()
	c := newTestClients(r, clk, true)
	collectAt(t, c, r, clk, nlbwOne(macA, 1000, 100))
	for _, bad := range []string{`{"columns":["mac"],"data":[]}`, "not json"} {
		r.Set(nlbwCmd, bad, 0)
		if out, _ := c.Collect(context.Background(), 0, nil); len(out) != 0 {
			t.Errorf("unreadable output %q gave %v", bad, out)
		}
		clk.Advance(60 * time.Second)
	}
	out := collectAt(t, c, r, clk, nlbwOne(macA, 19000, 1900))
	if v, _ := clientValue(out, metrics.ClientRxBPS, macA); v != 100 {
		t.Errorf("rx_bps = %v, want 100 (18000 bytes over 180 s)", v)
	}
}

// A client that leaves the nlbw output (a new accounting period starts
// empty) is forgotten; when it comes back it is new again: totals only.
func TestClientsRemovedAndReturningClients(t *testing.T) {
	r, clk := execxtest.New(), testClock()
	c := newTestClients(r, clk, true)
	collectAt(t, c, r, clk, nlbwOne(macA, 1000, 100, macB, 2000, 200))
	out := collectAt(t, c, r, clk, nlbwOne(macA, 7000, 700))
	if _, ok := clientValue(out, metrics.ClientRxTotal, macB); ok {
		t.Error("a client that left the output is still reported")
	}
	if _, tracked := c.prev[macB]; tracked || len(c.prev) != 1 {
		t.Errorf("tracking %v; the absent client must be forgotten", c.prev)
	}
	if s := decodeClientsSnap(t, c.Snapshot()); s.Total != 1 || len(s.Clients) != 1 {
		t.Errorf("snapshot = %+v", s)
	}
	out = collectAt(t, c, r, clk, nlbwOne(macA, 13000, 1300, macB, 2600, 260))
	if _, ok := clientValue(out, metrics.ClientRxBPS, macB); ok {
		t.Error("a returning client got a rate from its old baseline")
	}
	if v, _ := clientValue(out, metrics.ClientRxTotal, macB); v != 2600 {
		t.Errorf("rx_total = %v, want 2600", v)
	}
	if v, _ := clientValue(out, metrics.ClientRxBPS, macA); v != 100 {
		t.Errorf("rx_bps = %v, want 100", v)
	}
}

// An empty table (a new period before any traffic) is a valid reading.
func TestClientsNoClients(t *testing.T) {
	r, clk := execxtest.New(), testClock()
	c := newTestClients(r, clk, true)
	collectAt(t, c, r, clk, nlbwOne(macA, 1000, 100))
	out := collectAt(t, c, r, clk, `{"columns":["mac","conns","rx_bytes","rx_pkts","tx_bytes","tx_pkts"],"data":[]}`)
	if len(out) != 0 || len(c.prev) != 0 {
		t.Errorf("samples %v, tracking %d", out, len(c.prev))
	}
	if s := decodeClientsSnap(t, c.Snapshot()); s.Total != 0 || s.Clients == nil || len(s.Clients) != 0 {
		t.Errorf("snapshot = %s", c.Snapshot())
	}
}

// Output cut short by the execx cap is not used: the last rows would be
// missing and the remaining clients could look like they left.
func TestClientsTruncatedOutputIgnored(t *testing.T) {
	r, clk := execxtest.New(), testClock()
	c := newTestClients(r, clk, true)
	collectAt(t, c, r, clk, nlbwOne(macA, 1000, 100))
	c.refreshResult(execx.Result{Stdout: []byte(nlbwOne(macA, 7000, 700)), Truncated: true}, nil)
	if c.fresh {
		t.Error("truncated output produced samples")
	}
	if p := c.prev[macA]; p.rx != 1000 {
		t.Errorf("baseline moved to %d", p.rx)
	}
}

// nlbw removed while the agent runs (the package was uninstalled): the
// collector stops for good, like the other command-based collectors.
func TestClientsNlbwDisappears(t *testing.T) {
	r, clk := execxtest.New(), testClock()
	c := newTestClients(r, clk, true)
	collectAt(t, c, r, clk, nlbwOne(macA, 1000, 100))
	r.SetMissing("nlbw")
	if out, _ := c.Collect(context.Background(), 0, nil); len(out) != 0 {
		t.Errorf("Collect() = %v", out)
	}
	if c.SnapshotSupported() || c.Snapshot() != nil {
		t.Error("snapshot still offered after nlbw went away")
	}
	if got := strings.Join(c.Unsupported(), ","); got != strings.Join(metrics.ClientNames(), ",") {
		t.Errorf("Unsupported() = %q", got)
	}
	if c.prev != nil {
		t.Errorf("still tracking %d clients", len(c.prev))
	}
}

func TestClientsUnsupportedReason(t *testing.T) {
	r, clk := execxtest.New(), testClock()
	if why := newTestClients(r, clk, true).UnsupportedReason(); !strings.Contains(why, "nlbwmon") {
		t.Errorf("UnsupportedReason() = %q", why)
	}
	r.Set(nlbwCmd, "", 1)
	if why := newTestClients(r, clk, false).UnsupportedReason(); why != "" {
		t.Errorf("UnsupportedReason() = %q with nlbw present", why)
	}
}

// The command is fixed: no argument comes from configuration or the hub.
func TestClientsRunsOnlyTheFixedCommand(t *testing.T) {
	r, clk := execxtest.New(), testClock()
	c := newTestClients(r, clk, true)
	collectAt(t, c, r, clk, nlbwOne(macA, 1, 1))
	if n, all := r.Count(nlbwCmd), r.Count(""); n != 1 || all != 1 {
		t.Errorf("ran %d commands, %d of them %q", all, n, nlbwCmd)
	}
}

func TestClientsOptions(t *testing.T) {
	t.Cleanup(func() { SetClientsOptions(ClientsOptions{}) })
	if o := CurrentClientsOptions(); o.Enabled || o.LeasesFile != DefaultLeasesFile {
		t.Errorf("defaults = %+v", o)
	}
	SetClientsOptions(ClientsOptions{Enabled: true, LeasesFile: "/var/dhcp.leases"})
	if o := CurrentClientsOptions(); !o.Enabled || o.LeasesFile != "/var/dhcp.leases" {
		t.Errorf("options = %+v", o)
	}
	// A collector without test options reads them at its first use.
	r, clk := execxtest.New(), testClock()
	c := newClients()
	c.preset = &DeepOptions{Runner: r, Clock: clk, Inline: true}
	r.Set(nlbwCmd, nlbwOne(macA, 1, 1), 0)
	if out, _ := c.Collect(context.Background(), 0, nil); len(out) != 2 || c.leases != "/var/dhcp.leases" {
		t.Errorf("Collect() = %v, leases %q", out, c.leases)
	}
}

// Past maxParsedClients MACs per reading the state stays bounded: at most
// 4096 baselines, 64 reported clients, and well under a megabyte retained.
func TestClientsMemoryAtTheCap(t *testing.T) {
	ctx := context.Background()
	r, clk := execxtest.New(), testClock()
	c := newTestClients(r, clk, true)
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	for i := 1; i <= 3; i++ {
		r.Set(nlbwCmd, nlbwRows(6000, uint64(i)*1000), 0)
		c.Collect(ctx, 0, nil)
		clk.Advance(60 * time.Second)
	}
	r.Set(nlbwCmd, "", 1)
	runtime.GC()
	runtime.ReadMemStats(&after)
	runtime.KeepAlive(c)
	retained := int64(after.HeapAlloc) - int64(before.HeapAlloc)
	t.Logf("retained %d bytes at the %d-client cap", retained, maxTrackedClients)
	if retained > 1<<20 {
		t.Errorf("collector retains %d bytes, want at most 1 MiB", retained)
	}
	if len(c.prev) != maxTrackedClients || len(c.samples) != 4*metrics.MaxClientsPerDevice {
		t.Errorf("tracking %d clients, %d samples", len(c.prev), len(c.samples))
	}
	if s := decodeClientsSnap(t, c.Snapshot()); s.Total != maxTrackedClients || len(s.Clients) != metrics.MaxClientsPerDevice {
		t.Errorf("snapshot total %d, %d clients", s.Total, len(s.Clients))
	}
}

// The collector's own bound holds even past the parser's cap (Task 3
// review): update keeps at most maxTrackedClients baselines, the busiest.
func TestClientsUpdateKeepsAtMostMaxTrackedClients(t *testing.T) {
	r, clk := execxtest.New(), testClock()
	c := newTestClients(r, clk, true)
	rows := make([]nlbwClient, maxTrackedClients+500)
	for i := range rows {
		rows[i] = nlbwClient{MAC: fmt.Sprintf("02:00:00:00:%02x:%02x", i/256, i%256), RxBytes: uint64(i), TxBytes: 1}
	}
	c.update(rows, nil, clk.Now())
	if len(c.prev) != maxTrackedClients {
		t.Fatalf("tracking %d clients, want %d", len(c.prev), maxTrackedClients)
	}
	if _, ok := c.prev[rows[len(rows)-1].MAC]; !ok {
		t.Error("the busiest client lost its baseline")
	}
	if _, ok := c.prev[rows[0].MAC]; ok {
		t.Error("the lightest client kept its baseline past the cap")
	}
}
