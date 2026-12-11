package prober

import (
	"context"
	"database/sql"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/clock"
	"github.com/tsix2019/omniviewplus/internal/probe"
)

// guard bounds every wait of these tests on real goroutines; it is a
// deadline for a failure, not a sleep.
const guard = 20 * time.Second

type env struct {
	t   *testing.T
	st  *store.Store
	clk *clock.Fake
	p   *Prober
}

// newEnv opens a store on a temp directory and a Prober whose runner uses the
// given allowlist spec, with probe_write off.
func newEnv(t *testing.T, allow string) *env {
	t.Helper()
	return newEnvWrite(t, allow, false)
}

func newEnvWrite(t *testing.T, allow string, write bool) *env {
	t.Helper()
	clk := clock.NewFake(time.Date(2027, 3, 1, 0, 0, 0, 0, time.UTC))
	st, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "ovp.db"), clk)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	runner, err := NewRunner(allow, write, clk, nil)
	if err != nil {
		t.Fatal(err)
	}
	return &env{t: t, st: st, clk: clk, p: New(Options{Store: st, Clock: clk, Runner: runner})}
}

func (e *env) add(p store.Probe) int64 {
	e.t.Helper()
	if p.IntervalSec == 0 {
		p.IntervalSec = 60
	}
	if p.TimeoutSec == 0 {
		p.TimeoutSec = 5
	}
	if p.Severity == "" {
		p.Severity = "warning"
	}
	id, err := e.st.AddProbe(context.Background(), &p, "")
	if err != nil {
		e.t.Fatal(err)
	}
	return id
}

func (e *env) results(id int64) int {
	e.t.Helper()
	var n int
	if err := e.st.Reader().QueryRow(`SELECT COUNT(*) FROM probe_results_raw WHERE probe_id = ?`, id).Scan(&n); err != nil {
		e.t.Fatal(err)
	}
	return n
}

func (e *env) probe(id int64) *store.Probe {
	e.t.Helper()
	p, err := e.st.ProbeByID(context.Background(), id)
	if err != nil {
		e.t.Fatal(err)
	}
	return p
}

func (e *env) lastDetail(id int64) string {
	e.t.Helper()
	var d string
	if err := e.st.Reader().QueryRow(`SELECT detail FROM probe_results_raw WHERE probe_id = ? ORDER BY ts DESC LIMIT 1`, id).Scan(&d); err != nil {
		e.t.Fatal(err)
	}
	return d
}

func (e *env) exec(q string, args ...any) {
	e.t.Helper()
	if err := e.st.Write(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec(q, args...)
		return err
	}); err != nil {
		e.t.Fatal(err)
	}
}

// listen returns the address of a TCP listener that accepts and closes.
func listen(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			c.Close()
		}
	}()
	return ln.Addr().String()
}

func wait(t *testing.T, what string, c <-chan struct{}) {
	t.Helper()
	select {
	case <-c:
	case <-time.After(guard):
		t.Fatalf("timed out waiting for %s", what)
	}
}

func TestTickRunsDueProbes(t *testing.T) {
	e := newEnv(t, "local")
	ctx := context.Background()
	id := e.add(store.Probe{Name: "ssh", Kind: "tcp", Target: listen(t), IntervalSec: 60, Enabled: true})

	e.p.Tick(ctx)
	got := e.probe(id)
	if e.results(id) != 1 || got.LastOK == nil || !*got.LastOK || got.LastCheckedAt != e.clk.Now().UnixMilli() {
		t.Fatalf("after the first tick: %d results, probe %+v", e.results(id), *got)
	}

	e.clk.Advance(30 * time.Second)
	e.p.Tick(ctx)
	if n := e.results(id); n != 1 {
		t.Fatalf("results after 30 s = %d, want still 1 (interval is 60 s)", n)
	}

	e.clk.Advance(30 * time.Second)
	e.p.Tick(ctx)
	if n := e.results(id); n != 2 {
		t.Fatalf("results after 60 s = %d, want 2", n)
	}
}

func TestTickIgnoresDisabledAndAgentProbes(t *testing.T) {
	e := newEnv(t, "local")
	ctx := context.Background()
	addr := listen(t)
	dev, err := e.st.CreateDevice(ctx, "web-1", "", "hash-web-1", "")
	if err != nil {
		t.Fatal(err)
	}
	disabled := e.add(store.Probe{Name: "off", Kind: "tcp", Target: addr, Enabled: false})
	agent := e.add(store.Probe{DeviceID: dev, Name: "agent", Kind: "tcp", Target: addr, Enabled: true})

	e.p.Tick(ctx)
	if e.results(disabled) != 0 || e.results(agent) != 0 {
		t.Fatalf("disabled=%d agent=%d results, want 0 and 0", e.results(disabled), e.results(agent))
	}

	// Enabling the probe makes it due at once.
	p := e.probe(disabled)
	p.Enabled = true
	if err := e.st.ReplaceProbe(ctx, p); err != nil {
		t.Fatal(err)
	}
	e.p.Tick(ctx)
	if n := e.results(disabled); n != 1 {
		t.Fatalf("results after enabling = %d, want 1", n)
	}
}

func TestHubAllowlist(t *testing.T) {
	e := newEnv(t, "none")
	id := e.add(store.Probe{Name: "ssh", Kind: "tcp", Target: listen(t), Enabled: true})
	e.p.Tick(context.Background())
	got := e.probe(id)
	if got.LastOK == nil || *got.LastOK || e.lastDetail(id) != "blocked by hub allowlist" {
		t.Fatalf("probe = %+v, detail %q; want a failure blocked by the hub allowlist", *got, e.lastDetail(id))
	}

	if _, err := NewRunner("10.0.0.0/99", false, e.clk, nil); err == nil {
		t.Error("NewRunner must reject an invalid allowlist")
	}
}

// Decision D8: on the hub "any" never matches the cloud-metadata ranges;
// an explicit entry opens them.
func TestHubAllowAnyLeavesOutCloudMetadata(t *testing.T) {
	tests := []struct {
		spec, target string
		want         bool
	}{
		{"any", "169.254.169.254", false},
		{"any", "169.254.170.2", false},
		{"any", "::ffff:169.254.169.254", false},
		{"any", "fd00:ec2::254", false},
		{"any", "fd00:ec2::23", false},
		{"any", "8.8.8.8", true},
		{"any", "10.1.2.3", true},
		{"any", "127.0.0.1", true},
		{"any", "fe80::1", true},
		{"any", "fd00:ec3::1", true},
		{"any", "metadata.google.internal", false}, // names are checked by address
		{"any,169.254.169.254", "169.254.169.254", true},
		{"any,169.254.169.254", "169.254.170.2", false},
		{"any,169.254.0.0/16", "169.254.170.2", true},
		{"any,fd00:ec2::/64", "fd00:ec2::254", true},
		{"any,fd00:ec2::/64", "169.254.169.254", false},
		{"any,local", "169.254.169.254", false},
		{"any,metadata.google.internal", "metadata.google.internal", false}, // D15: by address only
		{"any,metadata.google.internal", "169.254.169.254", false},
		{"local", "169.254.169.254", false},
		{"local", "8.8.8.8", false},
		{"169.254.169.254", "169.254.169.254", true},
		{"none", "8.8.8.8", false},
	}
	for _, tt := range tests {
		allow, err := parseHubAllowlist(tt.spec)
		if err != nil {
			t.Fatalf("%q: %v", tt.spec, err)
		}
		if got := allow.Allowed("tcp", tt.target); got != tt.want {
			t.Errorf("%q allows %s = %v, want %v", tt.spec, tt.target, got, tt.want)
		}
	}
	allow, _ := parseHubAllowlist("any")
	if !allow.Allowed("process", "nginx") {
		t.Error("process probes are not network targets and stay allowed")
	}
}

type fakeResolver map[string][]string

func (f fakeResolver) LookupNetIP(_ context.Context, _, host string) ([]netip.Addr, error) {
	var out []netip.Addr
	for _, s := range f[host] {
		out = append(out, netip.MustParseAddr(s))
	}
	return out, nil
}

func TestHubAnyBlocksCloudMetadataTargets(t *testing.T) {
	e := newEnv(t, "any")
	e.p.o.Runner.Resolver = fakeResolver{"metadata.test": {"169.254.169.254"}}
	direct := e.add(store.Probe{Name: "imds", Kind: "tcp", Target: "169.254.169.254:80", TimeoutSec: 1, Enabled: true})
	v6 := e.add(store.Probe{Name: "imds6", Kind: "tcp", Target: "[fd00:ec2::254]:80", TimeoutSec: 1, Enabled: true})
	byName := e.add(store.Probe{Name: "imds-name", Kind: "tls", Target: "metadata.test:443", TimeoutSec: 1, Enabled: true})
	e.p.Tick(context.Background())
	for _, id := range []int64{direct, v6, byName} {
		if d := e.lastDetail(id); d != "blocked by hub allowlist" {
			t.Errorf("probe %d: detail %q, want blocked by hub allowlist", id, d)
		}
	}

	// D15: a listed name that resolves into a metadata range is refused as
	// well; only an IP or CIDR entry opens the range.
	e = newEnv(t, "any,metadata.test")
	e.p.o.Runner.Resolver = fakeResolver{"metadata.test": {"169.254.169.254"}}
	listedName := e.add(store.Probe{Name: "imds-name", Kind: "tls", Target: "metadata.test:443", TimeoutSec: 1, Enabled: true})
	e.p.Tick(context.Background())
	if d := e.lastDetail(listedName); d != "blocked by hub allowlist" {
		t.Errorf("listed name resolving to 169.254.169.254: detail %q, want blocked by hub allowlist", d)
	}

	// Listed explicitly, the address is tried (whatever the network says).
	e = newEnv(t, "any,fd00:ec2::/64")
	listed := e.add(store.Probe{Name: "imds6", Kind: "tcp", Target: "[fd00:ec2::254]:80", TimeoutSec: 1, Enabled: true})
	e.p.Tick(context.Background())
	if d := e.lastDetail(listed); d == "blocked by hub allowlist" {
		t.Errorf("explicitly listed range: detail %q, want a connection attempt", d)
	}
}

// Decision D12: hub-run multistep probes follow probe_write.
func TestHubProbeWrite(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
	}))
	defer srv.Close()
	steps := []store.ProbeStep{{Method: "POST", URL: srv.URL + "/login", Body: `{"u":"a"}`}}

	e := newEnv(t, "local")
	id := e.add(store.Probe{Name: "login", Kind: "multistep", Enabled: true, Params: store.ProbeParams{Steps: steps}})
	e.p.Tick(context.Background())
	if d := e.lastDetail(id); !strings.Contains(d, "blocked by hub:") || !strings.Contains(d, "probe_write is off") {
		t.Fatalf("detail = %q, want a refusal by the hub", d)
	}
	if n := hits.Load(); n != 0 {
		t.Fatalf("server saw %d requests with probe_write off, want 0", n)
	}

	e = newEnvWrite(t, "local", true)
	id = e.add(store.Probe{Name: "login", Kind: "multistep", Enabled: true, Params: store.ProbeParams{Steps: steps}})
	e.p.Tick(context.Background())
	if got := e.probe(id); got.LastOK == nil || !*got.LastOK || hits.Load() != 1 {
		t.Fatalf("with probe_write: probe %+v, detail %q, %d requests", *got, e.lastDetail(id), hits.Load())
	}
}

func TestNewRunnerSettings(t *testing.T) {
	clk := clock.NewFake(time.Unix(0, 0))
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	r, err := NewRunner("any", true, clk, log)
	if err != nil {
		t.Fatal(err)
	}
	if r.BlockedBy != "hub" || r.BlockedDetail != "blocked by hub allowlist" || !r.AllowWrite || r.Log != log || r.Clock != clk {
		t.Fatalf("runner = %+v", r)
	}
	if r.Containers != nil {
		t.Error("the hub has no container runtime to inspect")
	}
}

// ICMP from the hub uses an unprivileged socket (decision D9). Where the
// host does not permit one, NewRunner leaves the Pinger out and the probe
// fails with a reason; this test then only checks that.
func TestHubPing(t *testing.T) {
	e := newEnv(t, "local")
	id := e.add(store.Probe{Name: "lo", Kind: "icmp", Target: "127.0.0.1", Enabled: true, Params: store.ProbeParams{Count: 1}})
	e.p.Tick(context.Background())
	got := e.probe(id)
	if e.p.o.Runner.Pinger == nil {
		if got.LastOK == nil || *got.LastOK || e.lastDetail(id) != "icmp: not available on this host" {
			t.Fatalf("without a pinger: probe %+v, detail %q", *got, e.lastDetail(id))
		}
		t.Skip("unprivileged ICMP is not permitted on this host")
	}
	if got.LastOK == nil || !*got.LastOK || got.LastValue == nil || *got.LastValue != 0 {
		t.Fatalf("ping 127.0.0.1: probe %+v, detail %q", *got, e.lastDetail(id))
	}
}

func TestEditedProbeRunsAtOnce(t *testing.T) {
	e := newEnv(t, "local")
	ctx := context.Background()
	id := e.add(store.Probe{Name: "ssh", Kind: "tcp", Target: listen(t), IntervalSec: 3600, Enabled: true})
	e.p.Tick(ctx)

	e.clk.Advance(10 * time.Second)
	p := e.probe(id)
	p.Target = "127.0.0.1:1" // nothing listens there
	if err := e.st.ReplaceProbe(ctx, p); err != nil {
		t.Fatal(err)
	}
	e.p.Tick(ctx)
	got := e.probe(id)
	if e.results(id) != 2 || got.LastOK == nil || *got.LastOK {
		t.Fatalf("after editing the target: %d results, probe %+v", e.results(id), *got)
	}
}

// Editing only interval_sec runs the probe at once and then on the new
// cadence.
func TestEditedIntervalChangesCadence(t *testing.T) {
	e := newEnv(t, "local")
	ctx := context.Background()
	id := e.add(store.Probe{Name: "ssh", Kind: "tcp", Target: listen(t), IntervalSec: 60, Enabled: true})
	e.p.Tick(ctx)

	e.clk.Advance(30 * time.Second)
	p := e.probe(id)
	p.IntervalSec = 20
	if err := e.st.ReplaceProbe(ctx, p); err != nil {
		t.Fatal(err)
	}
	e.p.Tick(ctx)
	if n := e.results(id); n != 2 {
		t.Fatalf("results right after the edit = %d, want 2 (an edit makes the probe due)", n)
	}
	e.clk.Advance(10 * time.Second)
	e.p.Tick(ctx)
	if n := e.results(id); n != 2 {
		t.Fatalf("results 10 s after the edit = %d, want 2", n)
	}
	e.clk.Advance(10 * time.Second)
	e.p.Tick(ctx)
	if n := e.results(id); n != 3 {
		t.Fatalf("results 20 s after the edit = %d, want 3 (new interval 20 s)", n)
	}
	e.clk.Advance(20 * time.Second) // 80 s after the first run: the old cadence would run at 90 s
	e.p.Tick(ctx)
	if n := e.results(id); n != 4 {
		t.Fatalf("results 40 s after the edit = %d, want 4", n)
	}
}

func TestRestartKeepsCadence(t *testing.T) {
	e := newEnv(t, "local")
	ctx := context.Background()
	id := e.add(store.Probe{Name: "ssh", Kind: "tcp", Target: listen(t), IntervalSec: 60, Enabled: true})
	e.p.Tick(ctx)

	e.clk.Advance(20 * time.Second)
	restarted := New(e.p.o) // a new hub process over the same database
	restarted.Tick(ctx)
	if n := e.results(id); n != 1 {
		t.Fatalf("results right after a restart = %d, want 1 (next run is due 60 s after the last one)", n)
	}
	e.clk.Advance(40 * time.Second)
	restarted.Tick(ctx)
	if n := e.results(id); n != 2 {
		t.Fatalf("results 60 s after the last run = %d, want 2", n)
	}
}

func TestDeletedProbeIsForgotten(t *testing.T) {
	e := newEnv(t, "local")
	ctx := context.Background()
	id := e.add(store.Probe{Name: "ssh", Kind: "tcp", Target: listen(t), Enabled: true})
	e.p.Tick(ctx)
	e.exec(`DELETE FROM probes WHERE id = ?`, id)
	e.p.Tick(ctx)
	e.p.mu.Lock()
	n := len(e.p.entries)
	e.p.mu.Unlock()
	if n != 0 {
		t.Fatalf("scheduler still tracks %d probes after the delete", n)
	}
}

func TestHubCannotRunProcessOrContainer(t *testing.T) {
	e := newEnv(t, "any")
	proc := e.add(store.Probe{Name: "nginx", Kind: "process", Target: "nginx", Enabled: true})
	cont := e.add(store.Probe{Name: "db", Kind: "container", Target: "db", Enabled: true})
	e.p.Tick(context.Background())
	for _, id := range []int64{proc, cont} {
		got := e.probe(id)
		if got.LastOK == nil || *got.LastOK {
			t.Errorf("probe %d = %+v, want a failure", id, *got)
		}
	}
	if d := e.lastDetail(proc); d != "process probes cannot run on the hub" {
		t.Errorf("detail = %q", d)
	}
}

// Kinds registered in kinds decide themselves; at most one domain probe
// starts per round (RDAP rate limit).
func TestKindsAndOneDomainPerRound(t *testing.T) {
	e := newEnv(t, "local")
	ctx := context.Background()
	var calls atomic.Int32
	saved, had := kinds["domain"]
	kinds["domain"] = func(p *Prober, ctx context.Context, pr *store.Probe, now time.Time) outcome {
		calls.Add(1)
		return outcome{res: probe.Result{OK: true, Detail: "\u202eexpires in 90 days", Value: 90, HasValue: true}, record: true, next: time.Hour}
	}
	t.Cleanup(func() {
		if had {
			kinds["domain"] = saved
		} else {
			delete(kinds, "domain")
		}
	})
	a := e.add(store.Probe{Name: "a", Kind: "domain", Target: "example.com", IntervalSec: 86400, Enabled: true})
	b := e.add(store.Probe{Name: "b", Kind: "domain", Target: "example.org", IntervalSec: 86400, Enabled: true})

	e.p.Tick(ctx)
	if calls.Load() != 1 || e.results(a)+e.results(b) != 1 {
		t.Fatalf("first round: %d calls, %d+%d results; want one domain probe", calls.Load(), e.results(a), e.results(b))
	}
	if d := e.lastDetail(a); d != "expires in 90 days" {
		t.Errorf("detail = %q, want it cleaned of bidi controls", d)
	}
	e.p.Tick(ctx)
	if calls.Load() != 2 || e.results(b) != 1 {
		t.Fatalf("second round: %d calls, %d results for b", calls.Load(), e.results(b))
	}
	// The kind chose the next run: one hour, not the 86400 s interval.
	e.clk.Advance(time.Hour)
	e.p.Tick(ctx)
	if calls.Load() != 3 {
		t.Fatalf("after an hour: %d calls, want 3", calls.Load())
	}
}

func TestRunTicksEveryFiveSeconds(t *testing.T) {
	e := newEnv(t, "local")
	id := e.add(store.Probe{Name: "ssh", Kind: "tcp", Target: listen(t), IntervalSec: 10, Enabled: true})

	launched := make(chan struct{}, 16)
	e.p.afterLaunch = func() {
		e.p.wg.Wait() // the probes of this round are done
		launched <- struct{}{}
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		e.p.Run(ctx)
		close(done)
	}()

	wait(t, "the first round", launched) // Run evaluates once right away
	if n := e.results(id); n != 1 {
		t.Fatalf("results after start = %d, want 1", n)
	}
	e.clk.BlockUntil(2) // the store's flush ticker and the 5 s ticker
	e.clk.Advance(5 * time.Second)
	wait(t, "the round after 5 s", launched)
	if n := e.results(id); n != 1 {
		t.Fatalf("results after 5 s = %d, want 1", n)
	}
	e.clk.Advance(5 * time.Second)
	wait(t, "the round after 10 s", launched)
	if n := e.results(id); n != 2 {
		t.Fatalf("results after 10 s = %d, want 2", n)
	}
	cancel()
	wait(t, "Run to return", done)
}

// hangingServer accepts HTTP requests and answers none until the test ends.
func hangingServer(t *testing.T) (url string, arrived <-chan struct{}) {
	t.Helper()
	release := make(chan struct{})
	in := make(chan struct{}, 64)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		in <- struct{}{}
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	t.Cleanup(func() {
		close(release)
		srv.Close()
	})
	return srv.URL, in
}

// Shutdown stops every run: Run returns once its context is cancelled, even
// with a probe stuck on its target, and the cut-short run records nothing.
func TestRunStopsProbesOnShutdown(t *testing.T) {
	e := newEnv(t, "local")
	url, arrived := hangingServer(t)
	id := e.add(store.Probe{Name: "slow", Kind: "http", Target: url + "/", TimeoutSec: 30, Enabled: true})

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		e.p.Run(ctx)
		close(done)
	}()
	wait(t, "the probe request", arrived)
	cancel()
	wait(t, "Run to return", done)
	if n := e.results(id); n != 0 {
		t.Fatalf("results = %d, want 0 for a run cut short by shutdown", n)
	}
}

// A stuck probe does not hold up the others, and is not started again
// while its run is going on.
func TestStuckProbeDoesNotBlockOthers(t *testing.T) {
	e := newEnv(t, "local")
	url, arrived := hangingServer(t)
	slow := e.add(store.Probe{Name: "slow", Kind: "http", Target: url + "/", IntervalSec: 10, TimeoutSec: 30, Enabled: true})
	fast := e.add(store.Probe{Name: "ssh", Kind: "tcp", Target: listen(t), IntervalSec: 10, Enabled: true})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ran := make(chan int64, 16)
	e.p.afterRun = func(id int64) { ran <- id }
	// waitFast waits for the next run of the fast probe; the slow one is
	// still hanging meanwhile.
	waitFast := func() {
		t.Helper()
		select {
		case id := <-ran:
			if id != fast {
				t.Fatalf("probe %d ended, want only the fast one", id)
			}
		case <-time.After(guard):
			t.Fatalf("fast probe has %d results, want another one", e.results(fast))
		}
	}
	e.p.launch(ctx)
	wait(t, "the slow request", arrived)
	for range 3 {
		waitFast()
		e.clk.Advance(10 * time.Second)
		e.p.launch(ctx)
	}
	waitFast()
	if n := e.results(fast); n != 4 {
		t.Fatalf("fast probe has %d results, want 4", n)
	}
	if len(arrived) != 0 || e.results(slow) != 0 {
		t.Fatalf("slow probe started again (%d more requests) or finished (%d results)", len(arrived), e.results(slow))
	}
	cancel()
	e.p.wg.Wait()
}

// At most maxConcurrent probes run at the same time.
func TestConcurrencyIsBounded(t *testing.T) {
	e := newEnv(t, "local")
	var inflight, peak atomic.Int32
	release := make(chan struct{})
	arrived := make(chan struct{}, 64)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := inflight.Add(1)
		for {
			m := peak.Load()
			if n <= m || peak.CompareAndSwap(m, n) {
				break
			}
		}
		arrived <- struct{}{}
		<-release
		inflight.Add(-1)
	}))
	defer srv.Close()
	const total = maxConcurrent + 4
	for i := range total {
		e.add(store.Probe{Name: "p" + string(rune('a'+i)), Kind: "http", Target: srv.URL + "/", TimeoutSec: 30, Enabled: true})
	}

	done := make(chan struct{})
	go func() {
		e.p.Tick(context.Background())
		close(done)
	}()
	for range maxConcurrent {
		wait(t, "a probe request", arrived)
	}
	if n := inflight.Load(); n != maxConcurrent {
		t.Fatalf("%d requests in flight, want %d", n, maxConcurrent)
	}
	close(release)
	wait(t, "Tick to return", done)
	if p := peak.Load(); p > maxConcurrent {
		t.Fatalf("peak concurrency %d, want at most %d", p, maxConcurrent)
	}
	var n int
	if err := e.st.Reader().QueryRow(`SELECT COUNT(*) FROM probe_results_raw`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != total {
		t.Fatalf("results = %d, want %d", n, total)
	}
}

// A database writer that is stuck (VACUUM INTO) does not hold the probe
// runs: the result is dropped after writeTimeout and the probe is free to
// run again.
func TestStuckStoreDropsResult(t *testing.T) {
	old := writeTimeout
	writeTimeout = 50 * time.Millisecond
	t.Cleanup(func() { writeTimeout = old })

	e := newEnv(t, "local")
	id := e.add(store.Probe{Name: "ssh", Kind: "tcp", Target: listen(t), IntervalSec: 10, Enabled: true})

	started, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	blocked := make(chan error, 1)
	go func() {
		blocked <- e.st.Write(context.Background(), func(*sql.Tx) error {
			once.Do(func() { close(started) })
			<-release
			return nil
		})
	}()
	wait(t, "the writer to block", started)

	done := make(chan struct{})
	go func() {
		e.p.Tick(context.Background())
		close(done)
	}()
	wait(t, "Tick to give up on the write", done)
	e.p.mu.Lock()
	running := e.p.entries[id].running
	e.p.mu.Unlock()
	if running {
		t.Fatal("the probe is still marked running")
	}
	close(release)
	if err := <-blocked; err != nil {
		t.Fatal(err)
	}

	e.clk.Advance(10 * time.Second)
	e.p.Tick(context.Background())
	if n := e.results(id); n != 1 {
		t.Fatalf("results = %d, want 1 (the dropped one is not written later)", n)
	}
}
