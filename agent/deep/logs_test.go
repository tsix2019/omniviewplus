package deep

import (
	"bytes"
	"context"
	"errors"
	"io"
	"sync"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/agent/collector"
	"github.com/tsix2019/omniviewplus/agent/dockerapi"
	"github.com/tsix2019/omniviewplus/agent/dockerapi/dockertest"
	"github.com/tsix2019/omniviewplus/internal/clock"
	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
)

// pipeBackend hands out one io.Pipe per stream; tests write log data into it.
type pipeBackend struct {
	mu      sync.Mutex
	writers map[string]*io.PipeWriter
	args    map[string][2]uint32 // name → {tail, follow}
	err     error
}

func newPipeBackend() *pipeBackend {
	return &pipeBackend{writers: map[string]*io.PipeWriter{}, args: map[string][2]uint32{}}
}

func (p *pipeBackend) Logs(ctx context.Context, name string, tail uint32, follow bool) (io.ReadCloser, error) {
	if p.err != nil {
		return nil, p.err
	}
	r, w := io.Pipe()
	f := uint32(0)
	if follow {
		f = 1
	}
	p.mu.Lock()
	p.writers[name] = w
	p.args[name] = [2]uint32{tail, f}
	p.mu.Unlock()
	return r, nil
}

// writer waits until the stream for name has been opened.
func (p *pipeBackend) writer(t *testing.T, name string) *io.PipeWriter {
	t.Helper()
	var w *io.PipeWriter
	eventually(t, func() bool {
		p.mu.Lock()
		defer p.mu.Unlock()
		w = p.writers[name]
		return w != nil
	})
	return w
}

// chanSink delivers sent messages on a channel.
type chanSink struct {
	ch chan *ovpv1.AgentMessage
	ok bool
}

func newChanSink() *chanSink { return &chanSink{ch: make(chan *ovpv1.AgentMessage, 256), ok: true} }

func (s *chanSink) send(m *ovpv1.AgentMessage) bool {
	if !s.ok {
		return false
	}
	s.ch <- m
	return true
}

func (s *chanSink) next(t *testing.T) *ovpv1.LogChunk {
	t.Helper()
	select {
	case m := <-s.ch:
		return m.GetLogChunk()
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for a log chunk")
		return nil
	}
}

func request(id uint64, name string) *ovpv1.LogRequest {
	return &ovpv1.LogRequest{StreamId: id, Source: "container", Name: name, Tail: 10, Follow: true}
}

func newTestManager(b LogBackend, s *chanSink, clk clock.Clock) *logManager {
	m := newLogManager(b, s.send, clk)
	m.minGap = 0
	return m
}

func TestLogStreamForwardsChunksAndEOF(t *testing.T) {
	b, s := newPipeBackend(), newChanSink()
	m := newTestManager(b, s, testClock())
	m.start(request(5, "web"))
	w := b.writer(t, "web")
	if got := b.args["web"]; got != [2]uint32{10, 1} {
		t.Fatalf("backend args = %v, want tail 10 follow true", got)
	}

	w.Write([]byte("hello\n"))
	c := s.next(t)
	if c.GetStreamId() != 5 || string(c.GetData()) != "hello\n" || c.GetEof() {
		t.Fatalf("chunk = %v", c)
	}
	w.Close() // the container's log stream ends
	c = s.next(t)
	if !c.GetEof() || c.GetError() != "" || len(c.GetData()) != 0 {
		t.Fatalf("eof chunk = %v", c)
	}
	m.wg.Wait()
	if m.active() != 0 {
		t.Fatal("stream not removed after EOF")
	}
}

func TestLogStreamCancelStopsReadingWithoutEOF(t *testing.T) {
	b, s := newPipeBackend(), newChanSink()
	m := newTestManager(b, s, testClock())
	m.start(request(5, "web"))
	w := b.writer(t, "web")
	w.Write([]byte("a"))
	s.next(t)

	m.cancel(5)
	m.wg.Wait()
	if _, err := w.Write([]byte("b")); err == nil {
		t.Fatal("the backend stream must be closed after cancel")
	}
	select {
	case msg := <-s.ch:
		t.Fatalf("unexpected message after cancel: %v", msg)
	default:
	}
	if m.active() != 0 {
		t.Fatal("stream not removed after cancel")
	}
}

func TestLogStreamErrorsAreReported(t *testing.T) {
	s := newChanSink()
	b := newPipeBackend()
	b.err = dockerapi.ErrNotFound
	m := newTestManager(b, s, testClock())
	m.start(request(7, "gone"))
	if c := s.next(t); !c.GetEof() || c.GetError() != dockerapi.ErrNotFound.Error() {
		t.Fatalf("chunk = %v", c)
	}

	m.start(&ovpv1.LogRequest{StreamId: 8, Source: "container", Name: "../etc"})
	if c := s.next(t); c.GetStreamId() != 8 || !c.GetEof() || c.GetError() != "invalid request" {
		t.Fatalf("chunk = %v", c)
	}
	m.wg.Wait()
}

func TestLogStreamLimitIsFour(t *testing.T) {
	b, s := newPipeBackend(), newChanSink()
	m := newTestManager(b, s, testClock())
	names := []string{"a", "b", "c", "d"}
	for i, n := range names {
		m.start(request(uint64(i+1), n))
	}
	m.start(request(9, "e"))
	if c := s.next(t); c.GetStreamId() != 9 || !c.GetEof() || c.GetError() != "too many streams" {
		t.Fatalf("chunk = %v", c)
	}
	if m.active() != 4 {
		t.Fatalf("active = %d, want 4", m.active())
	}
	m.cancelAll()
	m.wg.Wait()
	if m.active() != 0 {
		t.Fatal("cancelAll left streams behind")
	}
}

func TestLogStreamTimeLimit(t *testing.T) {
	b, s := newPipeBackend(), newChanSink()
	clk := testClock()
	m := newTestManager(b, s, clk)
	m.start(request(3, "web"))
	w := b.writer(t, "web")
	w.Write([]byte("x"))
	s.next(t)

	var c *ovpv1.LogChunk
	eventually(t, func() bool {
		clk.Advance(logMaxDuration)
		select {
		case msg := <-s.ch:
			c = msg.GetLogChunk()
			return true
		default:
			return false
		}
	})
	if !c.GetEof() || c.GetError() != "time limit reached" {
		t.Fatalf("chunk = %v", c)
	}
	m.wg.Wait()
}

func TestLogStreamStopsWhenSendFails(t *testing.T) {
	b, s := newPipeBackend(), newChanSink()
	s.ok = false // offline
	m := newTestManager(b, s, testClock())
	m.start(request(3, "web"))
	w := b.writer(t, "web")
	w.Write([]byte("x"))
	m.wg.Wait()
	if _, err := w.Write([]byte("y")); err == nil {
		t.Fatal("the backend stream must be closed once sending fails")
	}
}

func TestLogStreamSplitsLargeReads(t *testing.T) {
	b, s := newPipeBackend(), newChanSink()
	m := newTestManager(b, s, testClock())
	m.start(request(3, "web"))
	w := b.writer(t, "web")
	payload := bytes.Repeat([]byte("0123456789abcdef"), 100000/16*2) // 200000 bytes
	go func() {
		w.Write(payload)
		w.Close()
	}()
	var got []byte
	for {
		c := s.next(t)
		if len(c.GetData()) > logChunkBytes {
			t.Fatalf("chunk of %d bytes exceeds %d", len(c.GetData()), logChunkBytes)
		}
		got = append(got, c.GetData()...)
		if c.GetEof() {
			break
		}
	}
	if !bytes.Equal(got, payload) {
		t.Fatalf("payload corrupted: got %d bytes, want %d", len(got), len(payload))
	}
	m.wg.Wait()
}

func TestLogStreamPacing(t *testing.T) {
	b, s := newPipeBackend(), newChanSink()
	clk := testClock()
	m := newLogManager(b, s.send, clk) // default 100ms gap
	m.start(request(3, "web"))
	w := b.writer(t, "web")
	w.Write([]byte("a"))
	s.next(t)
	w.Write([]byte("b")) // read immediately, but held back until 100ms have passed
	select {
	case msg := <-s.ch:
		t.Fatalf("second chunk sent without waiting: %v", msg)
	default:
	}
	var c *ovpv1.LogChunk
	eventually(t, func() bool {
		clk.Advance(logMinGap)
		select {
		case msg := <-s.ch:
			c = msg.GetLogChunk()
			return true
		default:
			return false
		}
	})
	if string(c.GetData()) != "b" {
		t.Fatalf("chunk = %v", c)
	}
	m.cancelAll()
	m.wg.Wait()
}

// End to end against the fake Docker daemon: frames are demultiplexed.
func TestLogStreamWithDockerFake(t *testing.T) {
	f := dockertest.New(&dockertest.Container{
		ID: "abc", Name: "web", Image: "nginx", State: "running",
		Logs: []dockertest.LogFrame{{Stream: 1, Data: "hello\n"}, {Stream: 2, Data: "oops\n"}, {Stream: 1, Data: "world\n"}},
	})
	defer f.Close()
	cli, err := dockerapi.New(f.Host())
	if err != nil {
		t.Fatal(err)
	}
	s := newChanSink()
	m := newTestManager(cli, s, testClock())
	m.start(&ovpv1.LogRequest{StreamId: 1, Source: "container", Name: "web", Tail: 100, Follow: false})
	var got []byte
	for {
		c := s.next(t)
		got = append(got, c.GetData()...)
		if c.GetEof() {
			if c.GetError() != "" {
				t.Fatalf("error = %q", c.GetError())
			}
			break
		}
	}
	if string(got) != "hello\noops\nworld\n" {
		t.Fatalf("logs = %q", got)
	}
	m.wg.Wait()
}

func TestErrText(t *testing.T) {
	if got := errText(errors.New("short")); got != "short" {
		t.Fatalf("got %q", got)
	}
	long := errors.New(string(bytes.Repeat([]byte("e"), 500)))
	if got := errText(long); len(got) != 200 {
		t.Fatalf("len = %d, want 200", len(got))
	}
}

// cancelOnRead returns data, but cancels its stream first, as a LogCancel
// or a shutdown arriving between Read and send would.
type cancelOnRead struct {
	cancel func()
	done   bool
}

func (c *cancelOnRead) Read(p []byte) (int, error) {
	if c.done {
		return 0, io.EOF
	}
	c.done = true
	c.cancel()
	return copy(p, "late"), nil
}

func (c *cancelOnRead) Close() error { return nil }

func TestLogStreamSendsNothingAfterCancel(t *testing.T) {
	s := newChanSink()
	var m *logManager
	b := logBackendFunc(func(context.Context, string, uint32, bool) (io.ReadCloser, error) {
		return &cancelOnRead{cancel: func() { m.cancel(3) }}, nil
	})
	m = newTestManager(b, s, testClock())
	m.start(request(3, "web"))
	m.wg.Wait()
	select {
	case msg := <-s.ch:
		t.Fatalf("sent after cancel: %v", msg)
	default:
	}
}

// busySink refuses messages the way transport.Client.Send does when its
// queue is full, while the agent stays connected.
type busySink struct {
	*chanSink
	mu      sync.Mutex
	refuse  int                              // refuse this many more messages
	refuseF func(m *ovpv1.AgentMessage) bool // refuse every message it matches
	refused int
}

func (b *busySink) send(m *ovpv1.AgentMessage) bool {
	b.mu.Lock()
	if b.refuse > 0 || (b.refuseF != nil && b.refuseF(m)) {
		if b.refuse > 0 {
			b.refuse--
		}
		b.refused++
		b.mu.Unlock()
		return false
	}
	b.mu.Unlock()
	return b.chanSink.send(m)
}

func (b *busySink) refusedCount() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.refused
}

// nextAdvancing waits for the next message, moving the fake clock on so
// that a pump waiting to retry gets to run.
func nextAdvancing(t *testing.T, s *chanSink, clk *clock.Fake, step time.Duration) *ovpv1.LogChunk {
	t.Helper()
	var c *ovpv1.LogChunk
	eventually(t, func() bool {
		select {
		case msg := <-s.ch:
			c = msg.GetLogChunk()
			return true
		default:
			clk.Advance(step)
			return false
		}
	})
	return c
}

// A full transport queue while the agent is still connected is not a lost
// connection: the chunk is sent again once there is room, and nothing is lost.
func TestLogStreamRetriesWhileSendQueueIsFull(t *testing.T) {
	b, clk := newPipeBackend(), testClock()
	s := &busySink{chanSink: newChanSink(), refuse: 3}
	m := newLogManager(b, s.send, clk)
	m.minGap = 0
	m.online = func() bool { return true }
	m.start(request(7, "web"))
	w := b.writer(t, "web")
	w.Write([]byte("first"))
	if c := nextAdvancing(t, s.chanSink, clk, 100*time.Millisecond); c.GetStreamId() != 7 || string(c.GetData()) != "first" {
		t.Fatalf("chunk = %v", c)
	}
	if n := s.refusedCount(); n != 3 {
		t.Fatalf("refused %d sends, want 3 before the chunk went through", n)
	}
	w.Close()
	if c := s.next(t); !c.GetEof() || c.GetError() != "" {
		t.Fatalf("eof chunk = %v", c)
	}
	m.wg.Wait()
}

// When the queue stays full, the stream ends with an explicit error instead
// of silently: the panel's viewer stops rather than waiting for data that
// will never come.
func TestLogStreamEndsWithErrorWhenSendQueueStaysFull(t *testing.T) {
	b, clk := newPipeBackend(), testClock()
	s := &busySink{chanSink: newChanSink(), refuseF: func(m *ovpv1.AgentMessage) bool { return !m.GetLogChunk().GetEof() }}
	m := newLogManager(b, s.send, clk)
	m.minGap = 0
	m.online = func() bool { return true }
	m.start(request(8, "web"))
	w := b.writer(t, "web")
	w.Write([]byte("never delivered"))
	c := nextAdvancing(t, s.chanSink, clk, time.Second)
	if c.GetStreamId() != 8 || !c.GetEof() || c.GetError() != "agent send queue full" || len(c.GetData()) != 0 {
		t.Fatalf("chunk = %v, want an EOF with the queue error", c)
	}
	m.wg.Wait()
	if _, err := w.Write([]byte("more")); err == nil {
		t.Fatal("the backend stream must be closed after the stream ended")
	}
	if m.active() != 0 {
		t.Fatal("stream not removed")
	}
}

// The Extension reports its connection state to the log streams: while it is
// connected a refused send is a full queue, after a disconnect it is not.
func TestExtensionTellsLogStreamsWhetherItIsConnected(t *testing.T) {
	containers := &fakeSnap{kind: "containers", supported: true}
	e := New(Options{
		Collectors: []collector.Collector{containers}, Send: newChanSink().send, Clock: testClock(),
		Logs: newPipeBackend(), ContainerLogs: true,
	})
	if e.logs.online() {
		t.Fatal("online before OnConnected")
	}
	e.OnConnected()
	if !e.logs.online() {
		t.Fatal("not online after OnConnected")
	}
	e.OnDisconnected()
	if e.logs.online() {
		t.Fatal("online after OnDisconnected")
	}
}

// refuseFirstEOF refuses the first EOF frame, the way a full transport queue
// would, and lets everything else through.
func refuseFirstEOF() func(m *ovpv1.AgentMessage) bool {
	var once sync.Once
	return func(m *ovpv1.AgentMessage) bool {
		if !m.GetLogChunk().GetEof() {
			return false
		}
		refused := false
		once.Do(func() { refused = true })
		return refused
	}
}

// A stream that ends on its own (the backend's EOF, a read error, a backend
// that cannot open, the time limit) must still deliver its EOF when the
// transport refuses the first attempt because its queue is full: otherwise
// the panel's viewer waits until the hub's cap.
func TestLogStreamEOFIsRetriedWhileSendQueueIsFull(t *testing.T) {
	cases := []struct {
		name    string
		openErr error
		end     func(w *io.PipeWriter)
		step    time.Duration
		want    string
	}{
		{name: "backend eof", end: func(w *io.PipeWriter) { w.Close() }, step: 100 * time.Millisecond, want: ""},
		{name: "read error", end: func(w *io.PipeWriter) { w.CloseWithError(errors.New("boom")) }, step: 100 * time.Millisecond, want: "boom"},
		{name: "open error", openErr: dockerapi.ErrNotFound, step: 100 * time.Millisecond, want: dockerapi.ErrNotFound.Error()},
		{name: "time limit", end: func(*io.PipeWriter) {}, step: logMaxDuration, want: "time limit reached"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			b, clk := newPipeBackend(), testClock()
			b.err = tc.openErr
			s := &busySink{chanSink: newChanSink(), refuseF: refuseFirstEOF()}
			m := newLogManager(b, s.send, clk)
			m.minGap = 0
			m.online = func() bool { return true }
			m.start(request(9, "web"))
			if tc.end != nil {
				w := b.writer(t, "web")
				w.Write([]byte("data"))
				if c := s.next(t); string(c.GetData()) != "data" {
					t.Fatalf("chunk = %v", c)
				}
				tc.end(w)
			}
			c := nextAdvancing(t, s.chanSink, clk, tc.step)
			if c.GetStreamId() != 9 || !c.GetEof() || c.GetError() != tc.want {
				t.Fatalf("chunk = %v, want an EOF with error %q", c, tc.want)
			}
			if n := s.refusedCount(); n != 1 {
				t.Fatalf("refused %d sends, want the first EOF only", n)
			}
			m.wg.Wait()
			if m.active() != 0 {
				t.Fatal("stream not removed")
			}
		})
	}
}
