package probe

import (
	"context"
	"log/slog"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/internal/clock"
	iprobe "github.com/tsix2019/omniviewplus/internal/probe"
	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
)

var schedStart = time.Unix(1_800_000_000, 0)

type schedHarness struct {
	t       *testing.T
	s       *Scheduler
	clk     *clock.Fake
	results chan struct{}
}

// newSchedHarness starts a scheduler whose probes are executed by run.
func newSchedHarness(t *testing.T, run func(ctx context.Context, spec *ovpv1.ProbeSpec) iprobe.Result) *schedHarness {
	h := &schedHarness{t: t, clk: clock.NewFake(schedStart), results: make(chan struct{}, 1024)}
	h.s = NewScheduler(&iprobe.Runner{}, h.clk, slog.New(slog.DiscardHandler))
	h.s.run = run
	h.s.onResult = func() { h.results <- struct{}{} }
	ctx, cancel := context.WithCancel(context.Background())
	finished := make(chan struct{})
	go func() { h.s.Run(ctx); close(finished) }()
	t.Cleanup(func() { cancel(); <-finished })
	return h
}

// sync passes the scheduler's barrier and returns the number of probe runs
// launched so far.
func (h *schedHarness) sync() int {
	h.t.Helper()
	ack := make(chan int, 1)
	select {
	case h.s.syncC <- ack:
	case <-time.After(5 * time.Second):
		h.t.Fatal("scheduler did not reach its barrier")
	}
	return <-ack
}

func (h *schedHarness) advance(d time.Duration) int {
	h.clk.Advance(d)
	return h.sync()
}

func (h *schedHarness) waitResults(n int) {
	h.t.Helper()
	for i := 0; i < n; i++ {
		select {
		case <-h.results:
		case <-time.After(5 * time.Second):
			h.t.Fatalf("timed out waiting for probe result %d of %d", i+1, n)
		}
	}
}

func tcpSpec(id int64, intervalSec uint32) *ovpv1.ProbeSpec {
	return &ovpv1.ProbeSpec{Id: id, Kind: iprobe.KindTCP, Target: "127.0.0.1:80", IntervalSec: intervalSec, TimeoutSec: 5}
}

func okRun(context.Context, *ovpv1.ProbeSpec) iprobe.Result {
	return iprobe.Result{OK: true, LatencyMS: 7}
}

func TestSchedulerRunsImmediatelyThenEveryInterval(t *testing.T) {
	h := newSchedHarness(t, okRun)
	h.s.SetSpecs([]*ovpv1.ProbeSpec{tcpSpec(1, 10)})
	if n := h.sync(); n != 1 {
		t.Fatalf("launched %d runs after SetSpecs, want 1", n)
	}
	h.waitResults(1)
	got := h.s.Drain()
	if len(got) != 1 || got[0].ProbeId != 1 || !got[0].Ok || got[0].LatencyMs != 7 || got[0].CheckedAtMs != schedStart.UnixMilli() {
		t.Fatalf("results = %v", got)
	}
	if len(h.s.Drain()) != 0 {
		t.Error("Drain must empty the buffer")
	}

	if n := h.advance(9 * time.Second); n != 1 {
		t.Errorf("launched %d runs after 9s, want still 1", n)
	}
	if n := h.advance(time.Second); n != 2 {
		t.Errorf("launched %d runs after 10s, want 2", n)
	}
	h.waitResults(1)
}

func TestSchedulerSetSpecsKeepsCadenceOfExistingProbes(t *testing.T) {
	h := newSchedHarness(t, okRun)
	h.s.SetSpecs([]*ovpv1.ProbeSpec{tcpSpec(1, 10), tcpSpec(2, 10)})
	if n := h.sync(); n != 2 {
		t.Fatalf("launched %d, want 2", n)
	}
	h.waitResults(2)

	h.advance(4 * time.Second)
	h.s.SetSpecs([]*ovpv1.ProbeSpec{tcpSpec(2, 10), tcpSpec(3, 10)}) // 1 removed, 2 kept, 3 new
	if n := h.sync(); n != 3 {
		t.Fatalf("launched %d after replacement, want 3 (only the new probe runs now)", n)
	}
	h.waitResults(1)

	if n := h.advance(6 * time.Second); n != 4 { // t=10s: probe 2 is due, probe 3 is due at 14s, probe 1 is gone
		t.Errorf("launched %d at t=10s, want 4", n)
	}
	h.waitResults(1)
	ids := map[int64]int{}
	for _, r := range h.s.Drain() {
		ids[r.ProbeId]++
	}
	if ids[1] != 1 || ids[2] != 2 || ids[3] != 1 {
		t.Errorf("runs per probe = %v, want 1:1 2:2 3:1", ids)
	}
}

func TestSchedulerIgnoresUnsupportedKinds(t *testing.T) {
	h := newSchedHarness(t, okRun)
	h.s.SetSpecs([]*ovpv1.ProbeSpec{
		{Id: 9, Kind: "icmp", Target: "127.0.0.1", IntervalSec: 10, TimeoutSec: 5},
		tcpSpec(1, 10),
	})
	if n := h.sync(); n != 1 {
		t.Errorf("launched %d, want 1 (the icmp probe is ignored)", n)
	}
	h.waitResults(1)
}

func TestSchedulerClampsInterval(t *testing.T) {
	if interval(tcpSpec(1, 1)) != 10*time.Second || interval(tcpSpec(1, 99999)) != time.Hour || interval(tcpSpec(1, 60)) != time.Minute {
		t.Error("interval must be clamped to 10s..1h")
	}
}

func TestSchedulerSkipsRoundWhileProbeStillRunning(t *testing.T) {
	release := make(chan struct{})
	h := newSchedHarness(t, func(ctx context.Context, _ *ovpv1.ProbeSpec) iprobe.Result {
		select {
		case <-release:
		case <-ctx.Done():
		}
		return iprobe.Result{OK: true}
	})
	h.s.SetSpecs([]*ovpv1.ProbeSpec{tcpSpec(1, 10)})
	if n := h.sync(); n != 1 {
		t.Fatalf("launched %d, want 1", n)
	}
	if n := h.advance(10 * time.Second); n != 1 {
		t.Errorf("launched %d while the first run is still in flight, want 1", n)
	}
	close(release)
	h.waitResults(1)
	if n := h.advance(10 * time.Second); n != 2 {
		t.Errorf("launched %d after the first run finished, want 2", n)
	}
	h.waitResults(1)
}

func TestSchedulerLimitsConcurrency(t *testing.T) {
	release := make(chan struct{})
	started := make(chan struct{}, 64)
	var inFlight, peak atomic.Int32
	var mu sync.Mutex
	h := newSchedHarness(t, func(ctx context.Context, _ *ovpv1.ProbeSpec) iprobe.Result {
		n := inFlight.Add(1)
		mu.Lock()
		if n > peak.Load() {
			peak.Store(n)
		}
		mu.Unlock()
		started <- struct{}{}
		select {
		case <-release:
		case <-ctx.Done():
		}
		inFlight.Add(-1)
		return iprobe.Result{OK: true}
	})
	var specs []*ovpv1.ProbeSpec
	for id := int64(1); id <= 20; id++ {
		specs = append(specs, tcpSpec(id, 60))
	}
	h.s.SetSpecs(specs)
	if n := h.sync(); n != 20 {
		t.Fatalf("launched %d, want 20", n)
	}
	for i := 0; i < MaxConcurrent; i++ {
		select {
		case <-started:
		case <-time.After(5 * time.Second):
			t.Fatalf("only %d probes started", i)
		}
	}
	close(release)
	h.waitResults(20)
	if p := peak.Load(); p != MaxConcurrent {
		t.Errorf("peak concurrency = %d, want %d", p, MaxConcurrent)
	}
}

func TestSchedulerDropsResultsOfCancelledRuns(t *testing.T) {
	s := NewScheduler(&iprobe.Runner{}, clock.NewFake(schedStart), slog.New(slog.DiscardHandler))
	started := make(chan struct{})
	s.run = func(ctx context.Context, _ *ovpv1.ProbeSpec) iprobe.Result {
		close(started) // the fake clock never advances, so this probe runs once
		<-ctx.Done()
		return iprobe.Result{OK: false, Detail: "context canceled"}
	}
	ctx, cancel := context.WithCancel(context.Background())
	finished := make(chan struct{})
	go func() { s.Run(ctx); close(finished) }()

	s.SetSpecs([]*ovpv1.ProbeSpec{tcpSpec(1, 10)})
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("the probe did not start")
	}
	cancel()
	select {
	case <-finished: // Run waits for its workers
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not return after cancellation")
	}
	if got := s.Drain(); len(got) != 0 {
		t.Errorf("a run cut short by cancellation was recorded: %v", got)
	}
}

func TestSchedulerKeepsNewest500Results(t *testing.T) {
	s := NewScheduler(&iprobe.Runner{}, clock.NewFake(schedStart), slog.New(slog.DiscardHandler))
	for i := int64(0); i < 600; i++ {
		s.record(&ovpv1.ProbeResult{ProbeId: i})
	}
	got := s.Drain()
	if len(got) != 500 || got[0].ProbeId != 100 || got[499].ProbeId != 599 {
		t.Errorf("kept %d results, first id %d, last id %d; want 500, 100, 599", len(got), got[0].ProbeId, got[len(got)-1].ProbeId)
	}
}

func TestSchedulerCarriesProbeValue(t *testing.T) {
	h := newSchedHarness(t, func(context.Context, *ovpv1.ProbeSpec) iprobe.Result {
		return iprobe.Result{OK: true, LatencyMS: 3, Value: 12.5, HasValue: true}
	})
	h.s.SetSpecs([]*ovpv1.ProbeSpec{tcpSpec(1, 10)})
	h.sync()
	h.waitResults(1)
	got := h.s.Drain()
	if len(got) != 1 || !got[0].HasValue || got[0].Value != 12.5 {
		t.Fatalf("results = %v, want one result carrying value 12.5", got)
	}
}

func mustAllowlist(t *testing.T, spec string) iprobe.Allowlist {
	t.Helper()
	a, err := iprobe.ParseAllowlist(spec)
	if err != nil {
		t.Fatalf("ParseAllowlist(%q): %v", spec, err)
	}
	return a
}
