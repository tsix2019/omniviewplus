//go:build linux

package wanping

import (
	"context"
	"errors"
	"log/slog"
	"math"
	"net/netip"
	"sync"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/internal/clock"
)

var t0 = time.Unix(1_790_000_000, 0)

type call struct {
	device string
	ip     netip.Addr
	count  int
	per    time.Duration
}

type fakePinger struct {
	mu       sync.Mutex
	calls    chan call
	received int
	avg      time.Duration
	err      error
}

func (f *fakePinger) Ping(_ context.Context, device string, ip netip.Addr, count int, per time.Duration) (int, time.Duration, error) {
	f.calls <- call{device, ip, count, per}
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.received, f.avg, f.err
}

func jobs() []Job {
	return []Job{
		{Iface: "wan", Device: "eth1", Target: netip.MustParseAddr("192.0.2.1")},
		{Iface: "wan", Device: "eth1", Target: netip.MustParseAddr("198.51.100.1")},
	}
}

func recvCall(t *testing.T, ch <-chan call) call {
	t.Helper()
	select {
	case c := <-ch:
		return c
	case <-time.After(5 * time.Second): // only fails a stuck test
		t.Fatal("timed out waiting for a ping")
	}
	return call{}
}

// eventually polls cond for at most 5 seconds of real time.
func eventually(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("condition not met: %s", what)
		}
		time.Sleep(2 * time.Millisecond)
	}
}

func TestProberRunsWhenJobsArriveAndEveryInterval(t *testing.T) {
	clk := clock.NewFake(t0)
	fp := &fakePinger{calls: make(chan call, 16), received: 3, avg: 12 * time.Millisecond}
	pr := NewProber(fp, clk, slog.New(slog.DiscardHandler))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go pr.Run(ctx)
	clk.BlockUntil(1) // ticker armed

	pr.SetJobs(jobs())
	for i := 0; i < 2; i++ {
		c := recvCall(t, fp.calls)
		if c.device != "eth1" || c.count != Count || c.per != PerPacket {
			t.Fatalf("ping = %+v", c)
		}
	}
	eventually(t, "two fresh results", func() bool { return len(pr.Results(clk.Now())) == 2 })

	// The same job list again must not start an extra round.
	pr.SetJobs(jobs())
	clk.Advance(Interval)
	recvCall(t, fp.calls)
	recvCall(t, fp.calls)
	eventually(t, "results of the periodic round", func() bool {
		rs := pr.Results(clk.Now())
		return len(rs) == 2 && rs[0].At.Equal(t0.Add(Interval)) && rs[1].At.Equal(t0.Add(Interval))
	})
	select {
	case c := <-fp.calls:
		t.Fatalf("unexpected extra ping %+v", c)
	default:
	}
}

func TestProberResultsFollowJobsAndExpire(t *testing.T) {
	clk := clock.NewFake(t0)
	fp := &fakePinger{calls: make(chan call, 16), received: 2, avg: 30 * time.Millisecond}
	pr := NewProber(fp, clk, slog.New(slog.DiscardHandler))
	pr.SetJobs(jobs())
	pr.RoundNow(context.Background())

	rs := pr.Results(t0)
	if len(rs) != 2 || rs[0].Job != jobs()[0] || rs[1].Job != jobs()[1] {
		t.Fatalf("results = %+v", rs)
	}
	if rs[0].Sent != Count || rs[0].Received != 2 {
		t.Fatalf("result = %+v", rs[0])
	}
	pr.SetJobs(jobs()[:1])
	if rs := pr.Results(t0); len(rs) != 1 {
		t.Fatalf("results after dropping a job = %+v", rs)
	}
	if rs := pr.Results(t0.Add(MaxAge)); len(rs) != 1 {
		t.Fatal("a result exactly MaxAge old must still count")
	}
	if rs := pr.Results(t0.Add(MaxAge + time.Second)); len(rs) != 0 {
		t.Fatalf("stale results returned: %+v", rs)
	}
}

func TestProberDropsFailedPings(t *testing.T) {
	clk := clock.NewFake(t0)
	fp := &fakePinger{calls: make(chan call, 16), err: errors.New("bind: operation not permitted")}
	pr := NewProber(fp, clk, slog.New(slog.DiscardHandler))
	pr.SetJobs(jobs())
	pr.RoundNow(context.Background())
	if rs := pr.Results(t0); len(rs) != 0 {
		t.Fatalf("a socket error must not look like packet loss: %+v", rs)
	}
}

func TestResultMath(t *testing.T) {
	r := Result{Sent: 3, Received: 2, Avg: 1500 * time.Microsecond}
	if got := r.LossPct(); math.Abs(got-100.0/3) > 1e-9 {
		t.Errorf("LossPct = %v", got)
	}
	if ms, ok := r.LatencyMS(); !ok || ms != 1.5 {
		t.Errorf("LatencyMS = %v %v", ms, ok)
	}
	lost := Result{Sent: 3}
	if lost.LossPct() != 100 {
		t.Errorf("LossPct = %v, want 100", lost.LossPct())
	}
	if _, ok := lost.LatencyMS(); ok {
		t.Error("no latency without replies")
	}
	j := Job{Iface: "wan6", Device: "eth1", Target: netip.MustParseAddr("2001:db8::1")}
	if j.Label() != "wan6:2001:db8::1" {
		t.Errorf("Label = %q", j.Label())
	}
}

// cancelPinger ends the round's context while the echo runs and returns the
// replies so far, as probe.Echo does when its context ends.
type cancelPinger struct{ cancel context.CancelFunc }

func (p *cancelPinger) Ping(ctx context.Context, _ string, _ netip.Addr, _ int, _ time.Duration) (int, time.Duration, error) {
	p.cancel()
	<-ctx.Done()
	return 1, time.Millisecond, nil
}

func TestProberDropsCancelledRounds(t *testing.T) {
	clk := clock.NewFake(t0)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	pr := NewProber(&cancelPinger{cancel: cancel}, clk, slog.New(slog.DiscardHandler))
	pr.SetJobs(jobs())
	pr.RoundNow(ctx)
	if rs := pr.Results(t0); len(rs) != 0 {
		t.Fatalf("a round cut short by shutdown recorded loss: %+v", rs)
	}
}

// countHandler counts the records it receives.
type countHandler struct {
	mu sync.Mutex
	n  int
}

func (h *countHandler) Enabled(context.Context, slog.Level) bool { return true }
func (h *countHandler) Handle(context.Context, slog.Record) error {
	h.mu.Lock()
	h.n++
	h.mu.Unlock()
	return nil
}
func (h *countHandler) WithAttrs([]slog.Attr) slog.Handler { return h }
func (h *countHandler) WithGroup(string) slog.Handler      { return h }

func (h *countHandler) count() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.n
}

func TestProberLogsAFailureAgainAfterARecovery(t *testing.T) {
	clk := clock.NewFake(t0)
	fp := &fakePinger{calls: make(chan call, 16), err: errors.New("bind: no such device")}
	h := &countHandler{}
	pr := NewProber(fp, clk, slog.New(h))
	pr.SetJobs(jobs()[:1])
	round := func(err error) {
		fp.mu.Lock()
		fp.err, fp.received = err, 3
		fp.mu.Unlock()
		pr.RoundNow(context.Background())
		<-fp.calls
		clk.Advance(Interval)
	}
	round(errors.New("bind: no such device"))
	round(errors.New("bind: no such device"))
	if n := h.count(); n != 1 {
		t.Fatalf("%d warnings for a repeated failure within %v, want 1", n, errorLogEvery)
	}
	round(nil)
	round(errors.New("bind: no such device"))
	if n := h.count(); n != 2 {
		t.Fatalf("%d warnings, want 2: a failure after a recovery is logged at once", n)
	}
}
