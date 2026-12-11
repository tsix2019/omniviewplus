package ingest

import (
	"errors"
	"runtime"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/internal/clock"
	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
)

// p2Link fakes the connection table: it records what would be sent to agents.
type p2Link struct {
	mu      sync.Mutex
	sent    []*ovpv1.HubMessage
	offline map[int64]bool
	broken  bool // send fails although the device looks online
}

func (l *p2Link) send(deviceID int64, m *ovpv1.HubMessage) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.broken || l.offline[deviceID] {
		return false
	}
	l.sent = append(l.sent, m)
	return true
}

func (l *p2Link) online(deviceID int64) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return !l.offline[deviceID]
}

func (l *p2Link) setOffline(deviceID int64) {
	l.mu.Lock()
	l.offline[deviceID] = true
	l.mu.Unlock()
}

func (l *p2Link) cancels() []uint64 {
	l.mu.Lock()
	defer l.mu.Unlock()
	var ids []uint64
	for _, m := range l.sent {
		if c := m.GetLogCancel(); c != nil {
			ids = append(ids, c.GetStreamId())
		}
	}
	return ids
}

func (l *p2Link) requests() []*ovpv1.LogRequest {
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []*ovpv1.LogRequest
	for _, m := range l.sent {
		if r := m.GetLogRequest(); r != nil {
			out = append(out, r)
		}
	}
	return out
}

func newP2Broker() (*logBroker, *p2Link, *clock.Fake) {
	clk := clock.NewFake(time.UnixMilli(1790000000000))
	link := &p2Link{offline: map[int64]bool{}}
	return newLogBroker(clk, link.send, link.online), link, clk
}

// p2Eventually spins (without sleeping) until step reports true.
func p2Eventually(t *testing.T, step func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !step() {
		if time.Now().After(deadline) {
			t.Fatal("condition not reached within 5s")
		}
		runtime.Gosched()
	}
}

// p2Recv reads the next event; ok is false when the channel was closed.
func p2Recv(t *testing.T, s *LogStream) (LogEvent, bool) {
	t.Helper()
	select {
	case ev, ok := <-s.C:
		return ev, ok
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for a log event")
		return LogEvent{}, false
	}
}

func p2Data(id uint64, s string) *ovpv1.LogChunk {
	return &ovpv1.LogChunk{StreamId: id, Data: []byte(s)}
}

func TestLogBrokerOpenAndDeliver(t *testing.T) {
	b, link, _ := newP2Broker()
	s, err := b.open(7, "web", 50, true)
	if err != nil {
		t.Fatal(err)
	}
	defer b.close(s)
	reqs := link.requests()
	if len(reqs) != 1 {
		t.Fatalf("requests = %v", reqs)
	}
	r := reqs[0]
	if r.GetStreamId() != s.ID || s.ID == 0 || r.GetSource() != "container" || r.GetName() != "web" || r.GetTail() != 50 || !r.GetFollow() {
		t.Fatalf("LogRequest = %v (stream id %d)", r, s.ID)
	}
	if s.DeviceID != 7 {
		t.Fatalf("DeviceID = %d", s.DeviceID)
	}

	b.chunk(7, p2Data(s.ID, "hello\n"))
	ev, ok := p2Recv(t, s)
	if !ok || string(ev.Data) != "hello\n" || ev.EOF {
		t.Fatalf("event = %+v ok=%v", ev, ok)
	}

	// Chunks for unknown streams or from the wrong device are ignored.
	b.chunk(8, p2Data(s.ID, "spoofed"))
	b.chunk(7, p2Data(s.ID+100, "stray"))
	b.chunk(7, p2Data(s.ID, "")) // empty non-EOF chunk carries nothing
	select {
	case ev := <-s.C:
		t.Fatalf("unexpected event %+v", ev)
	default:
	}
}

func TestLogBrokerEOFFromAgent(t *testing.T) {
	b, link, _ := newP2Broker()
	s, _ := b.open(7, "web", 0, false)
	b.chunk(7, &ovpv1.LogChunk{StreamId: s.ID, Data: []byte("last"), Eof: true, Error: "No such container: web"})
	ev, ok := p2Recv(t, s)
	if !ok || !ev.EOF || string(ev.Data) != "last" || ev.Err != "No such container: web" {
		t.Fatalf("event = %+v", ev)
	}
	if _, ok := p2Recv(t, s); ok {
		t.Fatal("channel must be closed after EOF")
	}
	b.close(s) // closing a finished stream is a no-op
	if len(link.cancels()) != 0 {
		t.Fatalf("LogCancel sent for a stream the agent already ended: %v", link.cancels())
	}
	// The slot is free again.
	for i := 0; i < MaxLogStreamsPerAgent; i++ {
		if _, err := b.open(7, "web", 0, true); err != nil {
			t.Fatalf("open %d: %v", i, err)
		}
	}
}

func TestLogBrokerCloseSendsCancel(t *testing.T) {
	b, link, _ := newP2Broker()
	s, _ := b.open(7, "web", 0, true)
	b.close(s)
	if got := link.cancels(); len(got) != 1 || got[0] != s.ID {
		t.Fatalf("cancels = %v, want [%d]", got, s.ID)
	}
	if _, ok := p2Recv(t, s); ok {
		t.Fatal("channel must be closed after close()")
	}
	b.close(s)
	if len(link.cancels()) != 1 {
		t.Fatal("second close sent another LogCancel")
	}
	b.chunk(7, p2Data(s.ID, "late")) // must not panic on a closed stream
	b.close(nil)
	b.close(&LogStream{ID: 99}) // a stream this broker never created
}

func TestLogBrokerLimitPerAgent(t *testing.T) {
	b, _, _ := newP2Broker()
	var open []*LogStream
	for i := 0; i < MaxLogStreamsPerAgent; i++ {
		s, err := b.open(7, "web", 0, true)
		if err != nil {
			t.Fatalf("open %d: %v", i, err)
		}
		open = append(open, s)
	}
	if _, err := b.open(7, "web", 0, true); !errors.Is(err, ErrTooManyStreams) {
		t.Fatalf("5th stream: err = %v, want ErrTooManyStreams", err)
	}
	if _, err := b.open(8, "web", 0, true); err != nil {
		t.Fatalf("another agent must not be affected: %v", err)
	}
	b.close(open[0])
	if _, err := b.open(7, "web", 0, true); err != nil {
		t.Fatalf("slot not freed by close: %v", err)
	}
	// Stream ids are unique.
	seen := map[uint64]bool{}
	for _, s := range open {
		if seen[s.ID] {
			t.Fatalf("duplicate stream id %d", s.ID)
		}
		seen[s.ID] = true
	}
}

func TestLogBrokerOffline(t *testing.T) {
	b, link, _ := newP2Broker()
	link.setOffline(7)
	if _, err := b.open(7, "web", 0, true); !errors.Is(err, ErrAgentOffline) {
		t.Fatalf("err = %v, want ErrAgentOffline", err)
	}
	// Online according to the table, but the write fails: no stream may leak.
	link.broken = true
	for i := 0; i < MaxLogStreamsPerAgent+1; i++ {
		if _, err := b.open(8, "web", 0, true); !errors.Is(err, ErrAgentOffline) {
			t.Fatalf("attempt %d: err = %v, want ErrAgentOffline", i, err)
		}
	}
}

func TestLogBrokerTimeLimit(t *testing.T) {
	b, link, clk := newP2Broker()
	s, _ := b.open(7, "web", 0, true)
	var ev LogEvent
	p2Eventually(t, func() bool {
		clk.Advance(LogStreamMaxDuration)
		select {
		case ev = <-s.C:
			return true
		default:
			return false
		}
	})
	if !ev.EOF || ev.Err != "time limit reached" {
		t.Fatalf("event = %+v", ev)
	}
	p2Eventually(t, func() bool { return len(link.cancels()) == 1 })
	if link.cancels()[0] != s.ID {
		t.Fatalf("cancels = %v", link.cancels())
	}
}

func TestLogBrokerDetectsDisconnect(t *testing.T) {
	b, link, clk := newP2Broker()
	s, _ := b.open(7, "web", 0, true)
	link.setOffline(7)
	var ev LogEvent
	p2Eventually(t, func() bool {
		clk.Advance(5 * time.Second)
		select {
		case ev = <-s.C:
			return true
		default:
			return false
		}
	})
	if !ev.EOF || ev.Err != "agent disconnected" {
		t.Fatalf("event = %+v", ev)
	}
}

func TestLogBrokerDropDevice(t *testing.T) {
	b, link, _ := newP2Broker()
	s1, _ := b.open(7, "a", 0, true)
	s2, _ := b.open(7, "b", 0, true)
	other, _ := b.open(8, "c", 0, true)
	b.dropDevice(7, "agent reconnected", false)
	for _, s := range []*LogStream{s1, s2} {
		ev, ok := p2Recv(t, s)
		if !ok || !ev.EOF || ev.Err != "agent reconnected" {
			t.Fatalf("event = %+v ok=%v", ev, ok)
		}
	}
	if len(link.cancels()) != 0 {
		t.Fatal("dropDevice without cancel must not send LogCancel")
	}
	b.chunk(8, p2Data(other.ID, "x"))
	if ev, ok := p2Recv(t, other); !ok || string(ev.Data) != "x" {
		t.Fatal("streams of other devices must survive")
	}
}

// On a reconnect the hub cancels the dropped streams on the new connection
// (cleanup item a): a LogRequest that went out on it just before would
// otherwise leave the agent streaming a log nobody reads.
func TestLogBrokerDropDeviceCancel(t *testing.T) {
	b, link, _ := newP2Broker()
	s1, _ := b.open(7, "a", 0, true)
	s2, _ := b.open(7, "b", 0, true)
	other, _ := b.open(8, "c", 0, true)
	b.dropDevice(7, "agent reconnected", true)
	for _, s := range []*LogStream{s1, s2} {
		if ev, ok := p2Recv(t, s); !ok || !ev.EOF || ev.Err != "agent reconnected" {
			t.Fatalf("event = %+v ok=%v", ev, ok)
		}
	}
	got := link.cancels()
	slices.Sort(got)
	if want := []uint64{s1.ID, s2.ID}; !slices.Equal(got, want) {
		t.Fatalf("cancels = %v, want %v", got, want)
	}
	b.chunk(8, p2Data(other.ID, "x"))
	if ev, ok := p2Recv(t, other); !ok || string(ev.Data) != "x" {
		t.Fatal("streams of other devices must survive")
	}
}

func TestLogBrokerRateLimit(t *testing.T) {
	b, _, clk := newP2Broker()
	s, _ := b.open(7, "web", 0, true)
	for i := 0; i < 25; i++ {
		b.chunk(7, p2Data(s.ID, "x"))
	}
	if got := len(s.C); got != 20 {
		t.Fatalf("delivered %d chunks in one second, want 20", got)
	}
	clk.Advance(time.Second)
	b.chunk(7, p2Data(s.ID, "y"))
	if got := len(s.C); got != 21 {
		t.Fatalf("chunk in the next second not delivered (len = %d)", got)
	}
	// An EOF chunk is never rate limited.
	for i := 0; i < 25; i++ {
		b.chunk(7, p2Data(s.ID, "z"))
	}
	b.chunk(7, &ovpv1.LogChunk{StreamId: s.ID, Eof: true})
	var last LogEvent
	for ev := range s.C {
		last = ev
	}
	if !last.EOF {
		t.Fatal("EOF lost to the rate limit")
	}
}

func TestLogBrokerSlowClient(t *testing.T) {
	b, link, clk := newP2Broker()
	s, _ := b.open(7, "web", 0, true)
	sent := 0
	for sent < 300 { // nobody reads s.C
		for i := 0; i < 20; i++ {
			b.chunk(7, p2Data(s.ID, "x"))
			sent++
		}
		clk.Advance(time.Second)
	}
	data, eof := 0, LogEvent{}
	for ev := range s.C { // terminates: the broker closed the channel
		if ev.EOF {
			eof = ev
		} else {
			data++
		}
	}
	if data != 256 {
		t.Fatalf("buffered %d chunks, want 256", data)
	}
	if !eof.EOF || eof.Err != "client too slow" {
		t.Fatalf("eof = %+v", eof)
	}
	if got := link.cancels(); len(got) != 1 || got[0] != s.ID {
		t.Fatalf("cancels = %v", got)
	}
}

// LogChunk.Error is shown to the user as the end reason: it loses control
// and bidi characters (decision D2).
func TestLogBrokerCleansAgentError(t *testing.T) {
	b, _, _ := newP2Broker()
	s, _ := b.open(7, "web", 0, false)
	b.chunk(7, &ovpv1.LogChunk{StreamId: s.ID, Eof: true, Error: "No such\u202e container\x07: web"})
	ev, ok := p2Recv(t, s)
	if !ok || !ev.EOF || ev.Err != "No such container: web" {
		t.Fatalf("event = %+v", ev)
	}
}

func TestLogBrokerShutdown(t *testing.T) {
	b, link, _ := newP2Broker()
	s1, _ := b.open(7, "a", 0, true)
	s2, _ := b.open(8, "b", 0, true)
	b.shutdown("hub shutting down")
	for _, s := range []*LogStream{s1, s2} {
		ev, ok := p2Recv(t, s)
		if !ok || !ev.EOF || ev.Err != "hub shutting down" {
			t.Fatalf("event = %+v ok=%v", ev, ok)
		}
		if _, ok := p2Recv(t, s); ok {
			t.Fatal("channel must be closed after shutdown")
		}
	}
	if len(link.cancels()) != 0 {
		t.Fatal("shutdown must not send LogCancel")
	}
	if _, err := b.open(7, "a", 0, true); !errors.Is(err, ErrAgentOffline) {
		t.Fatalf("open after shutdown: err = %v, want ErrAgentOffline", err)
	}
	if n := len(link.requests()); n != 2 {
		t.Fatalf("LogRequests = %d, want 2 (none after shutdown)", n)
	}
}

// A stream that ends while its LogRequest is on the way (the agent
// reconnected in between) is cancelled, so the new agent connection does
// not keep sending a log nobody reads.
func TestLogBrokerCancelsStreamEndedDuringOpen(t *testing.T) {
	clk := clock.NewFake(time.UnixMilli(1790000000000))
	link := &p2Link{offline: map[int64]bool{}}
	var b *logBroker
	send := func(id int64, m *ovpv1.HubMessage) bool {
		if m.GetLogRequest() != nil {
			b.dropDevice(id, "agent reconnected", false)
		}
		return link.send(id, m)
	}
	b = newLogBroker(clk, send, link.online)
	s, err := b.open(7, "web", 0, true)
	if err != nil {
		t.Fatal(err)
	}
	ev, ok := p2Recv(t, s)
	if !ok || !ev.EOF || ev.Err != "agent reconnected" {
		t.Fatalf("event = %+v ok=%v", ev, ok)
	}
	if got := link.cancels(); len(got) != 1 || got[0] != s.ID {
		t.Fatalf("cancels = %v, want [%d]", got, s.ID)
	}
}
