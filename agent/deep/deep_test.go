package deep

import (
	"context"
	"io"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/agent/collector"
	"github.com/tsix2019/omniviewplus/internal/clock"
	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
	"github.com/tsix2019/omniviewplus/proto/validate"
)

// fakeSnap is a collector that also publishes a snapshot.
type fakeSnap struct {
	kind      string
	supported bool
	mu        sync.Mutex
	data      []byte
}

func (f *fakeSnap) Name() string          { return f.kind }
func (f *fakeSnap) Unsupported() []string { return nil }
func (f *fakeSnap) Collect(_ context.Context, _ time.Duration, out []collector.Sample) ([]collector.Sample, error) {
	return out, nil
}
func (f *fakeSnap) SnapshotKind() string    { return f.kind }
func (f *fakeSnap) SnapshotSupported() bool { return f.supported }
func (f *fakeSnap) Snapshot() []byte {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.data
}
func (f *fakeSnap) set(s string) {
	f.mu.Lock()
	f.data = []byte(s)
	f.mu.Unlock()
}

// plain is a collector without snapshots.
type plain struct{}

func (plain) Name() string          { return "host" }
func (plain) Unsupported() []string { return nil }
func (plain) Collect(_ context.Context, _ time.Duration, out []collector.Sample) ([]collector.Sample, error) {
	return out, nil
}

// sink records sent messages.
type sink struct {
	mu   sync.Mutex
	msgs []*ovpv1.AgentMessage
	fail bool
}

func (s *sink) send(m *ovpv1.AgentMessage) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fail {
		return false
	}
	s.msgs = append(s.msgs, m)
	return true
}

func (s *sink) count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.msgs)
}

func (s *sink) last() *ovpv1.AgentMessage {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.msgs) == 0 {
		return nil
	}
	return s.msgs[len(s.msgs)-1]
}

func (s *sink) setFail(v bool) {
	s.mu.Lock()
	s.fail = v
	s.mu.Unlock()
}

// eventually spins (without sleeping) until step reports true.
func eventually(t *testing.T, step func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !step() {
		if time.Now().After(deadline) {
			t.Fatal("condition not reached within 5s")
		}
		runtime.Gosched()
	}
}

func testClock() *clock.Fake { return clock.NewFake(time.UnixMilli(1790000000000)) }

// logBackendFunc adapts a function to LogBackend.
type logBackendFunc func(ctx context.Context, name string, tail uint32, follow bool) (io.ReadCloser, error)

func (f logBackendFunc) Logs(ctx context.Context, name string, tail uint32, follow bool) (io.ReadCloser, error) {
	return f(ctx, name, tail, follow)
}

func TestCapabilities(t *testing.T) {
	containers := &fakeSnap{kind: "containers", supported: true}
	smart := &fakeSnap{kind: "smart", supported: false}
	pools := &fakeSnap{kind: "pools", supported: true}
	cs := []collector.Collector{plain{}, containers, smart, pools}
	backend := logBackendFunc(func(context.Context, string, uint32, bool) (io.ReadCloser, error) { return nil, context.Canceled })

	e := New(Options{Collectors: cs, Logs: backend, ContainerLogs: true, Clock: testClock()})
	want := []string{"snapshot.containers", "snapshot.pools", "logs.container"}
	if got := e.Capabilities(); !reflect.DeepEqual(got, want) {
		t.Fatalf("Capabilities = %v, want %v", got, want)
	}

	e = New(Options{Collectors: cs, Logs: backend, ContainerLogs: false, Clock: testClock()})
	if got := e.Capabilities(); !reflect.DeepEqual(got, []string{"snapshot.containers", "snapshot.pools"}) {
		t.Fatalf("OVP_CONTAINER_LOGS=false must drop logs.container: %v", got)
	}

	e = New(Options{Collectors: cs, Logs: nil, ContainerLogs: true, Clock: testClock()})
	if got := e.Capabilities(); !reflect.DeepEqual(got, []string{"snapshot.containers", "snapshot.pools"}) {
		t.Fatalf("no backend must drop logs.container: %v", got)
	}

	containers.supported = false
	e = New(Options{Collectors: cs, Logs: backend, ContainerLogs: true, Clock: testClock()})
	if got := e.Capabilities(); !reflect.DeepEqual(got, []string{"snapshot.pools"}) {
		t.Fatalf("no container runtime must drop both: %v", got)
	}

	e = New(Options{Collectors: []collector.Collector{plain{}}, Clock: testClock()})
	if got := e.Capabilities(); got == nil || len(got) != 0 {
		t.Fatalf("Capabilities = %#v, want empty non-nil", got)
	}
}

func TestTickSendsOnChangeAndAtLeastEveryTenMinutes(t *testing.T) {
	clk, out := testClock(), &sink{}
	snap := &fakeSnap{kind: "containers", supported: true}
	e := New(Options{Collectors: []collector.Collector{snap}, Send: out.send, Clock: clk})

	snap.set(`{"total":1}`)
	e.Tick()
	if out.count() != 0 {
		t.Fatal("nothing may be sent before OnConnected")
	}
	e.OnConnected()
	e.Tick()
	if out.count() != 1 {
		t.Fatalf("first Tick after connect sent %d", out.count())
	}
	s := out.last().GetSnapshot()
	if s.GetKind() != "containers" || string(s.GetJson()) != `{"total":1}` {
		t.Fatalf("snapshot = %v", s)
	}

	clk.Advance(5 * time.Second)
	e.Tick()
	if out.count() != 1 {
		t.Fatal("unchanged snapshot was resent")
	}

	snap.set(`{"total":2}`)
	clk.Advance(5 * time.Second) // 10s since the last send: inside the minimum gap
	e.Tick()
	if out.count() != 1 {
		t.Fatal("changed snapshot was sent inside the 15s minimum gap")
	}
	clk.Advance(5 * time.Second) // 15s
	e.Tick()
	if out.count() != 2 || string(out.last().GetSnapshot().GetJson()) != `{"total":2}` {
		t.Fatalf("changed snapshot not sent after the gap (count=%d)", out.count())
	}

	clk.Advance(10*time.Minute - snapshotTick)
	e.Tick()
	if out.count() != 2 {
		t.Fatal("unchanged snapshot resent a tick before 10 minutes")
	}
	clk.Advance(snapshotTick)
	e.Tick()
	if out.count() != 3 {
		t.Fatal("unchanged snapshot not resent after 10 minutes")
	}
}

// A tick that lands slightly before the 10-minute mark (ticker jitter) still
// forces the resend instead of waiting for the next tick at 10m+5s.
func TestTrackerForcedResendToleratesJitter(t *testing.T) {
	tr := newTracker()
	at := time.UnixMilli(1790000000000)
	data := []byte(`{"same":true}`)
	tr.mark("smart", data, at)
	if tr.due("smart", data, at.Add(snapshotMaxAge-snapshotTick/2-time.Millisecond)) {
		t.Fatal("due more than half a tick before 10 minutes")
	}
	if !tr.due("smart", data, at.Add(snapshotMaxAge-time.Second)) {
		t.Fatal("a tick 1s early did not force the resend")
	}
	if !tr.due("smart", data, at.Add(snapshotMaxAge)) {
		t.Fatal("not due at 10 minutes")
	}
}

func TestTickResendsAfterReconnectAndRetriesFailedSends(t *testing.T) {
	clk, out := testClock(), &sink{}
	snap := &fakeSnap{kind: "smart", supported: true}
	snap.set(`{"disks":[]}`)
	e := New(Options{Collectors: []collector.Collector{snap}, Send: out.send, Clock: clk})
	e.OnConnected()

	out.setFail(true)
	e.Tick()
	out.setFail(false)
	e.Tick()
	if out.count() != 1 {
		t.Fatalf("a failed send must be retried on the next Tick (count=%d)", out.count())
	}

	e.OnDisconnected()
	e.Tick()
	if out.count() != 1 {
		t.Fatal("sent while disconnected")
	}
	e.OnConnected()
	e.Tick()
	if out.count() != 2 {
		t.Fatal("snapshot not resent after reconnect")
	}
}

func TestTickSkipsMissingUnsupportedAndOversized(t *testing.T) {
	clk, out := testClock(), &sink{}
	none := &fakeSnap{kind: "pools", supported: true} // no data yet
	unsup := &fakeSnap{kind: "smart", supported: false}
	unsup.set(`{"disks":[]}`)
	big := &fakeSnap{kind: "containers", supported: true}
	big.set(`{"x":"` + strings.Repeat("a", validate.MaxSnapshotBytes) + `"}`)
	e := New(Options{Collectors: []collector.Collector{none, unsup, big}, Send: out.send, Clock: clk})
	e.OnConnected()
	e.Tick()
	if out.count() != 0 {
		t.Fatalf("sent %d snapshots, want 0", out.count())
	}
}

func TestRunTicksEveryFiveSeconds(t *testing.T) {
	clk, out := testClock(), &sink{}
	snap := &fakeSnap{kind: "services", supported: true}
	snap.set(`{"failed_units":[]}`)
	e := New(Options{Collectors: []collector.Collector{snap}, Send: out.send, Clock: clk})
	e.OnConnected()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { e.Run(ctx); close(done) }()
	eventually(t, func() bool {
		clk.Advance(5 * time.Second)
		return out.count() >= 1
	})
	cancel()
	<-done
}

func TestHandleHub(t *testing.T) {
	out := &sink{}
	e := New(Options{Collectors: []collector.Collector{plain{}}, Send: out.send, Clock: testClock()})
	if e.HandleHub(&ovpv1.HubMessage{Body: &ovpv1.HubMessage_SetRate{SetRate: &ovpv1.SetRate{IntervalSec: 1}}}) {
		t.Fatal("SetRate must be left to the core loop")
	}
	// Logs are not available in this extension: the request is answered with an error.
	req := &ovpv1.HubMessage{Body: &ovpv1.HubMessage_LogRequest{LogRequest: &ovpv1.LogRequest{StreamId: 4, Source: "container", Name: "web"}}}
	if !e.HandleHub(req) {
		t.Fatal("LogRequest must be consumed")
	}
	c := out.last().GetLogChunk()
	if c.GetStreamId() != 4 || !c.GetEof() || c.GetError() != "container logs are disabled" {
		t.Fatalf("chunk = %v", c)
	}
	if !e.HandleHub(&ovpv1.HubMessage{Body: &ovpv1.HubMessage_LogCancel{LogCancel: &ovpv1.LogCancel{StreamId: 4}}}) {
		t.Fatal("LogCancel must be consumed")
	}
}

// waitDone fails the test when wg does not finish within 5 seconds.
func waitDone(t *testing.T, wg *sync.WaitGroup) {
	t.Helper()
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("log streams still running 5s after shutdown")
	}
}

// The agent's shutdown context ends every log stream, even while no Run
// loop is active, and refuses new ones.
func TestShutdownContextStopsLogStreams(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	b, s := newPipeBackend(), newChanSink()
	containers := &fakeSnap{kind: "containers", supported: true}
	e := New(Options{
		Collectors: []collector.Collector{containers}, Send: s.send, Clock: testClock(),
		Logs: b, ContainerLogs: true, Context: ctx,
	})
	e.HandleHub(&ovpv1.HubMessage{Body: &ovpv1.HubMessage_LogRequest{LogRequest: request(1, "web")}})
	w := b.writer(t, "web")
	w.Write([]byte("a"))
	s.next(t)

	cancel()
	waitDone(t, &e.logs.wg)
	if _, err := w.Write([]byte("b")); err == nil {
		t.Fatal("the backend stream must be closed after shutdown")
	}
	if e.logs.active() != 0 {
		t.Fatal("stream not removed after shutdown")
	}

	e.HandleHub(&ovpv1.HubMessage{Body: &ovpv1.HubMessage_LogRequest{LogRequest: request(2, "web")}})
	if c := s.next(t); c.GetStreamId() != 2 || !c.GetEof() || c.GetError() != "agent is shutting down" {
		t.Fatalf("chunk = %v", c)
	}
	if e.logs.active() != 0 {
		t.Fatal("a stream was started after shutdown")
	}
}

// Ending Run's context (agent shutdown) stops the open log streams promptly.
func TestRunStopsLogStreamsOnShutdown(t *testing.T) {
	b, s := newPipeBackend(), newChanSink()
	containers := &fakeSnap{kind: "containers", supported: true}
	e := New(Options{
		Collectors: []collector.Collector{containers}, Send: s.send, Clock: testClock(),
		Logs: b, ContainerLogs: true,
	})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { e.Run(ctx); close(done) }()
	e.HandleHub(&ovpv1.HubMessage{Body: &ovpv1.HubMessage_LogRequest{LogRequest: request(1, "web")}})
	w := b.writer(t, "web")

	cancel()
	<-done
	// Run has waited for the pumps: everything is already closed.
	if e.logs.active() != 0 {
		t.Fatal("Run returned before its log streams ended")
	}
	if _, err := w.Write([]byte("b")); err == nil {
		t.Fatal("the backend stream must be closed after shutdown")
	}
	e.HandleHub(&ovpv1.HubMessage{Body: &ovpv1.HubMessage_LogRequest{LogRequest: request(2, "web")}})
	if c := s.next(t); c.GetStreamId() != 2 || !c.GetEof() || c.GetError() != "agent is shutting down" {
		t.Fatalf("chunk = %v", c)
	}
}

// The stream limits stay inside the protocol's hard limits.
func TestLogLimitsWithinProtocol(t *testing.T) {
	if logChunkBytes > validate.MaxLogChunkBytes {
		t.Fatalf("logChunkBytes %d > %d", logChunkBytes, validate.MaxLogChunkBytes)
	}
	if perSecond := int(time.Second / logMinGap); perSecond > 20 {
		t.Fatalf("%d chunks/second per stream exceeds the hub limit of 20", perSecond)
	}
	if maxLogStreams > 4 || logMaxDuration > 30*time.Minute {
		t.Fatal("stream count or duration above the protocol limits")
	}
	if snapshotMaxAge > 10*time.Minute || time.Minute/snapshotMinGap > 6 {
		t.Fatal("snapshot cadence outside the protocol limits")
	}
}

// A container runtime socket that appears after start-up brings
// logs.container with it: the capability follows the containers collector on
// every call (each Hello asks again), and log requests are served once the
// runtime is there.
func TestLogsCapabilityFollowsContainerRuntime(t *testing.T) {
	b, s := newPipeBackend(), newChanSink()
	containers := &fakeSnap{kind: "containers", supported: false}
	e := New(Options{
		Collectors: []collector.Collector{containers}, Send: s.send, Clock: testClock(),
		Logs: b, ContainerLogs: true,
	})
	if got := e.Capabilities(); len(got) != 0 {
		t.Fatalf("Capabilities without a runtime = %v, want none", got)
	}
	e.HandleHub(&ovpv1.HubMessage{Body: &ovpv1.HubMessage_LogRequest{LogRequest: request(1, "web")}})
	if c := s.next(t); c.GetStreamId() != 1 || !c.GetEof() || c.GetError() != "container runtime is not available" {
		t.Fatalf("chunk = %v", c)
	}

	containers.supported = true // the socket showed up
	want := []string{"snapshot.containers", "logs.container"}
	if got := e.Capabilities(); !reflect.DeepEqual(got, want) {
		t.Fatalf("Capabilities = %v, want %v", got, want)
	}
	e.HandleHub(&ovpv1.HubMessage{Body: &ovpv1.HubMessage_LogRequest{LogRequest: request(2, "web")}})
	w := b.writer(t, "web")
	w.Write([]byte("hello"))
	if c := s.next(t); c.GetStreamId() != 2 || string(c.GetData()) != "hello" {
		t.Fatalf("chunk = %v", c)
	}
	e.logs.shutdown()
}
