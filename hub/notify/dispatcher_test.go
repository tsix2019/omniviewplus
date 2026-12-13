package notify

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/secret"
	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/clock"
)

type fakeCall struct {
	Name string
	Msg  Message
}

// fakeConfig is the "fake" channel's config: {"name":"x"}.
type fakeConfig struct {
	Name string `json:"name"`
}

// fakeChannel is the "fake" channel type. Its config is {"name":"x"}; behaviour is scripted per name.
type fakeChannel struct {
	mu    sync.Mutex
	fail  map[string]int  // failures left for a name; negative = always fail
	block map[string]bool // block until the context ends
	calls chan fakeCall
}

func (f *fakeChannel) Type() string { return "fake" }

func (f *fakeChannel) Validate(cfg json.RawMessage) error { return decodeConfig(cfg, &fakeConfig{}) }

func (f *fakeChannel) Send(ctx context.Context, cfg json.RawMessage, msg Message) error {
	var c fakeConfig
	if err := decodeConfig(cfg, &c); err != nil {
		return err
	}
	f.mu.Lock()
	n := f.fail[c.Name]
	if n > 0 {
		f.fail[c.Name] = n - 1
	}
	block := f.block[c.Name]
	f.mu.Unlock()
	f.calls <- fakeCall{Name: c.Name, Msg: msg}
	if block {
		<-ctx.Done()
		return ctx.Err()
	}
	if n != 0 {
		return errors.New("boom")
	}
	return nil
}

// Register panics on a duplicate type, so "fake" is registered exactly once and
// routes to the current test's fakeChannel. Dispatcher tests must not run in parallel.
var (
	fakeOnce sync.Once
	fakeMu   sync.Mutex
	fakeCur  *fakeChannel
)

type fakeProxy struct{}

func currentFake() *fakeChannel {
	fakeMu.Lock()
	defer fakeMu.Unlock()
	return fakeCur
}

func (fakeProxy) Type() string { return "fake" }

func (fakeProxy) Validate(cfg json.RawMessage) error { return currentFake().Validate(cfg) }

func (fakeProxy) Send(ctx context.Context, cfg json.RawMessage, msg Message) error {
	return currentFake().Send(ctx, cfg, msg)
}

// signalClock reports every After call so tests can advance time only once
// the worker is actually waiting.
type signalClock struct {
	*clock.Fake
	afters chan time.Duration
	// stall, when set before the first Send, makes every After channel never
	// fire, so tests can move Now past a deadline without waking the worker.
	stall bool
}

func (c *signalClock) After(d time.Duration) <-chan time.Time {
	var ch <-chan time.Time
	if c.stall {
		ch = make(chan time.Time)
	} else {
		ch = c.Fake.After(d)
	}
	c.afters <- d
	return ch
}

type dispEnv struct {
	t    *testing.T
	st   *store.Store
	d    *Dispatcher
	clk  *signalClock
	fake *fakeChannel
}

func newDispEnv(t *testing.T) *dispEnv {
	t.Helper()
	clk := &signalClock{Fake: clock.NewFake(time.UnixMilli(1_800_000_000_000)), afters: make(chan time.Duration, 64)}
	dir := t.TempDir()
	st, err := store.Open(context.Background(), filepath.Join(dir, "ovp.db"), clk)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	box, err := secret.Open(dir, "")
	if err != nil {
		t.Fatalf("open secret box: %v", err)
	}
	fake := &fakeChannel{fail: map[string]int{}, block: map[string]bool{}, calls: make(chan fakeCall, 1000)}
	fakeOnce.Do(func() { Register(fakeProxy{}) })
	fakeMu.Lock()
	fakeCur = fake
	fakeMu.Unlock()
	d := NewDispatcher(st, box, clk)
	t.Cleanup(func() {
		d.Close()
		_ = st.Close()
	})
	return &dispEnv{t: t, st: st, d: d, clk: clk, fake: fake}
}

func (e *dispEnv) addChannel(name string, enabled bool, minSeverity string) int64 {
	e.t.Helper()
	enc, err := e.d.SealConfig(json.RawMessage(`{"name":"` + name + `"}`))
	if err != nil {
		e.t.Fatalf("seal: %v", err)
	}
	id, err := e.st.CreateChannel(context.Background(), &store.Channel{Name: name, Type: "fake", ConfigEnc: enc, Enabled: enabled, MinSeverity: minSeverity, CreatedAt: 1})
	if err != nil {
		e.t.Fatalf("create channel: %v", err)
	}
	return id
}

// editChannel rewrites a channel's config name and enabled flag, as an admin edit would.
func (e *dispEnv) editChannel(id int64, cfgName string, enabled bool) {
	e.t.Helper()
	c, err := e.st.GetChannel(context.Background(), id)
	if err != nil {
		e.t.Fatalf("get channel: %v", err)
	}
	if c.ConfigEnc, err = e.d.SealConfig(json.RawMessage(`{"name":"` + cfgName + `"}`)); err != nil {
		e.t.Fatalf("seal: %v", err)
	}
	c.Enabled = enabled
	if err := e.st.UpdateChannel(context.Background(), c); err != nil {
		e.t.Fatalf("update channel: %v", err)
	}
}

// setFail scripts the fake channel's failures for name while workers may be running.
func (e *dispEnv) setFail(name string, n int) {
	e.fake.mu.Lock()
	e.fake.fail[name] = n
	e.fake.mu.Unlock()
}

func (e *dispEnv) auditCount(action string) int {
	e.t.Helper()
	var n int
	if err := e.st.Reader().QueryRow(`SELECT COUNT(*) FROM audit_log WHERE action=?`, action).Scan(&n); err != nil {
		e.t.Fatal(err)
	}
	return n
}

func (e *dispEnv) hasWorker(id int64) bool {
	e.d.mu.Lock()
	defer e.d.mu.Unlock()
	_, ok := e.d.workers[id]
	return ok
}

func (e *dispEnv) workerCount() int {
	e.d.mu.Lock()
	defer e.d.mu.Unlock()
	return len(e.d.workers)
}

// closeWithin calls Close and fails the test if it does not return; the
// timeout only turns a hang into a failure.
func (e *dispEnv) closeWithin() {
	e.t.Helper()
	done := make(chan struct{})
	go func() {
		e.d.Close()
		close(done)
	}()
	recv(e.t, done)
}

func TestSendTargetsAndSeverityFilter(t *testing.T) {
	e := newDispEnv(t)
	a := e.addChannel("a", true, "info")
	b := e.addChannel("b", true, "critical")
	c := e.addChannel("c", false, "info")

	// Empty id list = every enabled channel that passes its min severity.
	e.d.Send(nil, Message{Event: EventFired, Severity: "warning", Title: "t1"})
	call := recv(t, e.fake.calls)
	if call.Name != "a" || call.Msg.Title != "t1" {
		t.Fatalf("unexpected call: %+v", call)
	}
	if !call.Msg.At.Equal(e.clk.Now()) {
		t.Errorf("At not stamped: %v", call.Msg.At)
	}
	if !e.hasWorker(a) || e.hasWorker(b) || e.hasWorker(c) {
		t.Fatalf("workers: a=%v b=%v c=%v, want only a", e.hasWorker(a), e.hasWorker(b), e.hasWorker(c))
	}

	// Explicit ids: only those; a disabled one is skipped.
	e.d.Send([]int64{b, c}, Message{Event: EventFired, Severity: "critical", Title: "t2"})
	if call := recv(t, e.fake.calls); call.Name != "b" || call.Msg.Title != "t2" {
		t.Fatalf("unexpected call: %+v", call)
	}
	if e.hasWorker(c) {
		t.Fatal("disabled channel got a worker")
	}
}

func TestSecurityBypassesMinSeverity(t *testing.T) {
	e := newDispEnv(t)
	e.addChannel("a", true, "info")
	e.addChannel("b", true, "critical")
	e.addChannel("c", false, "info")

	e.d.Security("Login locked", "Too many failed logins for admin from 203.0.113.9")
	seen := map[string]Message{}
	for i := 0; i < 2; i++ {
		call := recv(t, e.fake.calls)
		seen[call.Name] = call.Msg
	}
	for _, name := range []string{"a", "b"} {
		m, ok := seen[name]
		if !ok || m.Event != EventSecurity || m.Severity != "critical" || m.Title != "Login locked" {
			t.Fatalf("channel %s: %+v (present=%v)", name, m, ok)
		}
	}
}

func TestRetryBackoff(t *testing.T) {
	e := newDispEnv(t)
	a := e.addChannel("a", true, "info")
	e.fake.fail["a"] = 2

	e.d.Send([]int64{a}, Message{Event: EventFired, Severity: "warning", Title: "t"})
	recv(t, e.fake.calls) // attempt 1 fails
	if d := recv(t, e.clk.afters); d != 2*time.Second {
		t.Fatalf("first backoff = %v", d)
	}
	e.clk.Advance(2 * time.Second)
	recv(t, e.fake.calls) // attempt 2 fails
	if d := recv(t, e.clk.afters); d != 8*time.Second {
		t.Fatalf("second backoff = %v", d)
	}
	e.clk.Advance(8 * time.Second)
	recv(t, e.fake.calls) // attempt 3 succeeds

	e.d.Close()
	if len(e.clk.afters) != 0 || len(e.fake.calls) != 0 {
		t.Fatalf("unexpected extra activity: afters=%d calls=%d", len(e.clk.afters), len(e.fake.calls))
	}
	if n := e.auditCount("notify.failed"); n != 0 {
		t.Fatalf("notify.failed audited %d times for a delivered message", n)
	}
}

func TestFallbackAfterAllAttemptsFail(t *testing.T) {
	e := newDispEnv(t)
	a := e.addChannel("a", true, "info")
	b := e.addChannel("b", true, "info")
	e.addChannel("c", false, "info")    // disabled: never a fallback
	e.addChannel("d", true, "critical") // filtered by severity: never a fallback
	e.fake.fail["a"] = -1
	e.fake.fail["b"] = 1

	e.d.Send([]int64{a}, Message{Event: EventFired, Severity: "warning", Title: "disk"})
	for i, wait := range []time.Duration{2 * time.Second, 8 * time.Second, 30 * time.Second} {
		if call := recv(t, e.fake.calls); call.Name != "a" {
			t.Fatalf("attempt %d went to %q", i+1, call.Name)
		}
		if d := recv(t, e.clk.afters); d != wait {
			t.Fatalf("backoff %d = %v, want %v", i+1, d, wait)
		}
		e.clk.Advance(wait)
	}
	if call := recv(t, e.fake.calls); call.Name != "a" {
		t.Fatalf("attempt 4 went to %q", call.Name)
	}

	// All four attempts failed: one fallback send to b, no retry even though it fails.
	if call := recv(t, e.fake.calls); call.Name != "b" || call.Msg.Title != "disk" {
		t.Fatalf("fallback call: %+v", call)
	}
	var detail string
	if err := e.st.Reader().QueryRow(`SELECT detail FROM audit_log WHERE action='notify.failed' AND username='system'`).Scan(&detail); err != nil {
		t.Fatalf("audit row: %v", err)
	}
	var got struct {
		Title    string  `json:"title"`
		Failed   []int64 `json:"failed_channels"`
		Fallback []int64 `json:"fallback_channels"`
	}
	if err := json.Unmarshal([]byte(detail), &got); err != nil {
		t.Fatal(err)
	}
	if got.Title != "disk" || len(got.Failed) != 1 || got.Failed[0] != a || len(got.Fallback) != 1 || got.Fallback[0] != b {
		t.Fatalf("audit detail: %s", detail)
	}
	e.d.Close()
	if len(e.clk.afters) != 0 || len(e.fake.calls) != 0 {
		t.Fatalf("fallback was retried: afters=%d calls=%d", len(e.clk.afters), len(e.fake.calls))
	}
}

func TestTestSendsSynchronously(t *testing.T) {
	e := newDispEnv(t)
	c := e.addChannel("c", false, "critical") // disabled and strict: Test ignores both

	if err := e.d.Test(context.Background(), c); err != nil {
		t.Fatalf("test send: %v", err)
	}
	call := recv(t, e.fake.calls)
	if call.Name != "c" || call.Msg.Event != EventTest || call.Msg.Title != "Test notification" {
		t.Fatalf("unexpected call: %+v", call)
	}
	e.fake.fail["c"] = 1
	if err := e.d.Test(context.Background(), c); err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("channel error not returned: %v", err)
	}
	if err := e.d.Test(context.Background(), 999); err == nil {
		t.Fatal("unknown channel accepted")
	}
}

func TestSendTimeout(t *testing.T) {
	e := newDispEnv(t)
	a := e.addChannel("a", true, "info")
	e.fake.block["a"] = true
	e.d.sendTimeout = 20 * time.Millisecond

	err := e.d.Test(context.Background(), a)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("got %v, want deadline exceeded", err)
	}
}

func TestQueueFullCountsAsFailure(t *testing.T) {
	e := newDispEnv(t)
	a := e.addChannel("a", true, "info")
	e.fake.block["a"] = true
	e.d.sendTimeout = time.Hour

	msg := Message{Event: EventFired, Severity: "warning", Title: "t"}
	e.d.Send([]int64{a}, msg)
	recv(t, e.fake.calls) // the worker is now stuck inside the first send
	for i := 0; i < queueSize; i++ {
		e.d.Send([]int64{a}, msg)
	}
	if n := e.auditCount("notify.failed"); n != 0 {
		t.Fatalf("audited %d failures while the queue still had room", n)
	}
	e.d.Send([]int64{a}, msg) // queue is full: dropped and audited synchronously
	if n := e.auditCount("notify.failed"); n != 1 {
		t.Fatalf("notify.failed audited %d times, want 1", n)
	}
}

func TestCloseStopsBlockedAndWaitingWorkers(t *testing.T) {
	e := newDispEnv(t)
	a := e.addChannel("a", true, "info")
	b := e.addChannel("b", true, "info")
	e.fake.fail["a"] = -1
	e.fake.block["b"] = true
	e.d.sendTimeout = time.Hour

	msg := Message{Event: EventFired, Severity: "warning", Title: "t"}
	e.d.Send([]int64{a}, msg)
	e.d.Send([]int64{b}, msg)
	for i := 0; i < 2; i++ {
		recv(t, e.fake.calls) // a failed once, b is stuck in its send
	}
	if d := recv(t, e.clk.afters); d != 2*time.Second {
		t.Fatalf("backoff = %v", d) // a is now waiting on the clock, which never advances
	}

	e.closeWithin()
	if len(e.fake.calls) != 0 || len(e.clk.afters) != 0 {
		t.Fatalf("activity after Close: calls=%d afters=%d", len(e.fake.calls), len(e.clk.afters))
	}
	if n := e.auditCount("notify.failed"); n != 0 {
		t.Fatalf("shutdown was audited as a delivery failure %d times", n)
	}
}

func TestSendAfterCloseIsNoop(t *testing.T) {
	e := newDispEnv(t)
	a := e.addChannel("a", true, "info")
	b := e.addChannel("b", true, "info")

	e.d.Send([]int64{a}, Message{Event: EventFired, Severity: "warning", Title: "before"})
	recv(t, e.fake.calls)
	e.closeWithin()

	e.d.Send([]int64{a}, Message{Event: EventFired, Severity: "warning", Title: "after"})
	e.d.Send([]int64{b}, Message{Event: EventFired, Severity: "warning", Title: "after"})
	e.d.Security("after", "after")
	e.closeWithin() // a second Close is harmless

	if len(e.fake.calls) != 0 {
		t.Fatalf("sent after Close: %d calls", len(e.fake.calls))
	}
	if e.hasWorker(b) {
		t.Fatal("Send after Close created a worker")
	}
}

func TestConcurrentSendAndClose(t *testing.T) {
	e := newDispEnv(t)
	ids := []int64{e.addChannel("a", true, "info"), e.addChannel("b", true, "info")}

	// Concurrent first use of a channel creates exactly one worker per channel.
	const senders = 8
	var wg sync.WaitGroup
	for i := 0; i < senders; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			e.d.Send(nil, Message{Event: EventFired, Severity: "warning", Title: "t"})
		}()
	}
	wg.Wait()
	for i := 0; i < senders*len(ids); i++ {
		recv(t, e.fake.calls)
	}
	if n := e.workerCount(); n != len(ids) {
		t.Fatalf("workers = %d, want %d", n, len(ids))
	}

	// Sends racing with Close neither panic nor deadlock.
	start := make(chan struct{})
	for i := 0; i < senders; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			for j := 0; j < 10; j++ {
				e.d.Send(nil, Message{Event: EventFired, Severity: "warning", Title: "race"})
			}
		}()
	}
	close(start)
	e.closeWithin()
	wg.Wait()
}

func TestPartialFailureIsNotAFailure(t *testing.T) {
	e := newDispEnv(t)
	a := e.addChannel("a", true, "info")
	b := e.addChannel("b", true, "info")
	c := e.addChannel("c", true, "info") // eligible fallback; must stay unused
	e.fake.fail["a"] = -1

	e.d.Send([]int64{a, b}, Message{Event: EventFired, Severity: "warning", Title: "disk"})
	first := map[string]int{}
	for i := 0; i < 2; i++ {
		first[recv(t, e.fake.calls).Name]++
	}
	if first["a"] != 1 || first["b"] != 1 {
		t.Fatalf("first attempts: %v", first)
	}
	for _, wait := range []time.Duration{2 * time.Second, 8 * time.Second, 30 * time.Second} {
		if d := recv(t, e.clk.afters); d != wait {
			t.Fatalf("backoff = %v, want %v", d, wait)
		}
		e.clk.Advance(wait)
		if call := recv(t, e.fake.calls); call.Name != "a" {
			t.Fatalf("retry went to %q", call.Name)
		}
	}

	// a has given up. Each worker handles its jobs in order, so once a second
	// message has passed through both, the first delivery has been settled.
	e.setFail("a", 0)
	e.d.Send([]int64{a, b}, Message{Event: EventFired, Severity: "warning", Title: "sync"})
	for i := 0; i < 2; i++ {
		if call := recv(t, e.fake.calls); call.Msg.Title != "sync" {
			t.Fatalf("unexpected call: %+v", call)
		}
	}
	if n := e.auditCount("notify.failed"); n != 0 {
		t.Fatalf("notify.failed audited %d times although b delivered", n)
	}
	if e.hasWorker(c) {
		t.Fatal("fallback channel was used although b delivered")
	}
}

func TestAllTargetsFailAuditsAndFallsBackOnce(t *testing.T) {
	e := newDispEnv(t)
	a := e.addChannel("a", true, "info")
	b := e.addChannel("b", true, "info")
	c := e.addChannel("c", true, "info")
	d := e.addChannel("d", true, "warning")
	off := e.addChannel("off", false, "info")          // disabled: never a fallback
	strict := e.addChannel("strict", true, "critical") // filtered by severity: never a fallback
	e.fake.fail["a"] = -1
	e.fake.fail["b"] = -1

	e.d.Send([]int64{a, b}, Message{Event: EventFired, Severity: "warning", Title: "disk"})
	recvTargets := func() {
		t.Helper()
		got := map[string]int{}
		for i := 0; i < 2; i++ {
			got[recv(t, e.fake.calls).Name]++
		}
		if got["a"] != 1 || got["b"] != 1 {
			t.Fatalf("attempts: %v", got)
		}
	}
	recvTargets()
	for _, wait := range []time.Duration{2 * time.Second, 8 * time.Second, 30 * time.Second} {
		for i := 0; i < 2; i++ {
			if d := recv(t, e.clk.afters); d != wait {
				t.Fatalf("backoff = %v, want %v", d, wait)
			}
		}
		e.clk.Advance(wait)
		recvTargets()
	}

	fallback := map[string]int{}
	for i := 0; i < 2; i++ {
		call := recv(t, e.fake.calls)
		if call.Msg.Title != "disk" {
			t.Fatalf("fallback call: %+v", call)
		}
		fallback[call.Name]++
	}
	if fallback["c"] != 1 || fallback["d"] != 1 {
		t.Fatalf("fallback calls: %v", fallback)
	}

	// Settle the delivery before Close so a second fallback would show up:
	// a sync through a and b means both finishes have run (and enqueued any
	// fallback); a sync through c and d then means every queued fallback was sent.
	e.setFail("a", 0)
	e.setFail("b", 0)
	for _, ids := range [][]int64{{a, b}, {c, d}} {
		e.d.Send(ids, Message{Event: EventFired, Severity: "warning", Title: "sync"})
		for i := 0; i < 2; i++ {
			if call := recv(t, e.fake.calls); call.Msg.Title != "sync" {
				t.Fatalf("unexpected call before sync: %+v", call)
			}
		}
	}
	e.d.Close()
	if len(e.fake.calls) != 0 || len(e.clk.afters) != 0 {
		t.Fatalf("extra activity: calls=%d afters=%d", len(e.fake.calls), len(e.clk.afters))
	}
	if n := e.auditCount("notify.failed"); n != 1 {
		t.Fatalf("notify.failed audited %d times, want 1", n)
	}
	if e.hasWorker(off) || e.hasWorker(strict) {
		t.Fatal("an ineligible channel was used as a fallback")
	}
}

func TestPermanentErrorStopsRetries(t *testing.T) {
	e := newDispEnv(t)
	a := e.addChannel("a", true, "info")
	e.addChannel("b", true, "info")
	e.fake.fail["a"] = 1

	e.d.Send([]int64{a}, Message{Event: EventFired, Severity: "warning", Title: "disk"})
	recv(t, e.fake.calls) // attempt 1 fails
	if d := recv(t, e.clk.afters); d != 2*time.Second {
		t.Fatalf("backoff = %v", d)
	}
	e.editChannel(a, "a", false) // disabled while waiting: a permanent error
	e.clk.Advance(2 * time.Second)

	// The disabled channel is not called again; the delivery fails over to b at once.
	if call := recv(t, e.fake.calls); call.Name != "b" || call.Msg.Title != "disk" {
		t.Fatalf("unexpected call: %+v", call)
	}
	if len(e.fake.calls) != 0 || len(e.clk.afters) != 0 {
		t.Fatalf("retried after a permanent error: calls=%d afters=%d", len(e.fake.calls), len(e.clk.afters))
	}
	e.d.Close()
	if len(e.fake.calls) != 0 || len(e.clk.afters) != 0 {
		t.Fatalf("retried after a permanent error: calls=%d afters=%d", len(e.fake.calls), len(e.clk.afters))
	}
	if n := e.auditCount("notify.failed"); n != 1 {
		t.Fatalf("notify.failed audited %d times, want 1", n)
	}
}

func TestConfigEditBetweenRetries(t *testing.T) {
	e := newDispEnv(t)
	a := e.addChannel("a", true, "info")
	e.fake.fail["a"] = 1

	e.d.Send([]int64{a}, Message{Event: EventFired, Severity: "warning", Title: "disk"})
	if call := recv(t, e.fake.calls); call.Name != "a" {
		t.Fatalf("attempt 1 used config %q", call.Name)
	}
	if d := recv(t, e.clk.afters); d != 2*time.Second {
		t.Fatalf("backoff = %v", d)
	}
	e.editChannel(a, "a2", true)
	e.clk.Advance(2 * time.Second)
	if call := recv(t, e.fake.calls); call.Name != "a2" || call.Msg.Title != "disk" {
		t.Fatalf("attempt 2 did not use the edited config: %+v", call)
	}
	e.d.Close()
	if n := e.auditCount("notify.failed"); n != 0 {
		t.Fatalf("notify.failed audited %d times for a delivered message", n)
	}
}

// deadlineChannel reports how much time Send was given; it asks for an hour.
type deadlineChannel struct{ left chan time.Duration }

func (deadlineChannel) Type() string                   { return "deadline" }
func (deadlineChannel) Validate(json.RawMessage) error { return nil }
func (deadlineChannel) SendTimeout() time.Duration     { return time.Hour }
func (c deadlineChannel) Send(ctx context.Context, _ json.RawMessage, _ Message) error {
	dl, ok := ctx.Deadline()
	if !ok {
		c.left <- -1
		return nil
	}
	c.left <- time.Until(dl)
	return nil
}

// A channel type may ask for a longer send budget than the dispatcher's
// default (the app channel waits for the relay); a shorter one is ignored.
func TestChannelSendTimeoutExtendsTheDefault(t *testing.T) {
	e := newDispEnv(t)
	ch := deadlineChannel{left: make(chan time.Duration, 1)}
	e.d.Use(ch)
	enc, err := e.d.SealConfig(json.RawMessage(`{}`))
	if err != nil {
		t.Fatal(err)
	}
	id, err := e.st.CreateChannel(context.Background(), &store.Channel{Name: "slow", Type: "deadline", ConfigEnc: enc, Enabled: true, MinSeverity: "info", CreatedAt: 1})
	if err != nil {
		t.Fatal(err)
	}
	if err := e.d.Test(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	if left := <-ch.left; left < 30*time.Minute {
		t.Fatalf("send budget %v; want the channel's hour", left)
	}
	// The fake type has no SendTimeout: it keeps the default.
	a := e.addChannel("a", true, "info")
	e.fake.block["a"] = true
	e.d.sendTimeout = 20 * time.Millisecond
	if err := e.d.Test(context.Background(), a); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("got %v, want deadline exceeded", err)
	}
}

// An app channel that reaches no phone fails permanently: the panel's Test
// says why, and a real alert is audited as notify.failed and falls back at
// once, without retries.
func TestAppChannelWithoutPhonesFailsOver(t *testing.T) {
	e := newDispEnv(t)
	e.d.Use(NewAppChannel(e.st, ""))
	enc, err := e.d.SealConfig(json.RawMessage(`{"user_ids":[],"relay":"https://relay.invalid"}`))
	if err != nil {
		t.Fatal(err)
	}
	app, err := e.st.CreateChannel(context.Background(), &store.Channel{Name: "phones", Type: AppType, ConfigEnc: enc, Enabled: true, MinSeverity: "info", CreatedAt: 1})
	if err != nil {
		t.Fatal(err)
	}
	e.addChannel("b", true, "info")

	if err := e.d.Test(context.Background(), app); err == nil || !strings.Contains(err.Error(), "no paired phone has push notifications turned on") {
		t.Fatalf("Test = %v; want the no-phone error", err)
	}
	e.d.Send([]int64{app}, Message{Event: EventFired, Severity: "warning", Title: "disk"})
	if call := recv(t, e.fake.calls); call.Name != "b" || call.Msg.Title != "disk" {
		t.Fatalf("fallback call: %+v", call)
	}
	e.d.Close()
	if len(e.clk.afters) != 0 {
		t.Fatalf("the app channel was retried: %d backoffs", len(e.clk.afters))
	}
	if n := e.auditCount("notify.failed"); n != 1 {
		t.Fatalf("notify.failed audited %d times, want 1", n)
	}
}
