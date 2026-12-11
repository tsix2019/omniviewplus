package deep

import (
	"context"
	"errors"
	"io"
	"sync"
	"sync/atomic"
	"time"

	"github.com/tsix2019/omniviewplus/internal/clock"
	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
	"github.com/tsix2019/omniviewplus/proto/validate"
)

const (
	maxLogStreams  = 4
	logChunkBytes  = 32 << 10               // below validate.MaxLogChunkBytes (64 KiB)
	logMinGap      = 100 * time.Millisecond // at most 10 chunks/second per stream (hub limit: 20)
	logMaxDuration = 30 * time.Minute
)

// LogBackend opens a container's log stream as plain bytes.
// *dockerapi.Client implements it.
type LogBackend interface {
	Logs(ctx context.Context, name string, tail uint32, follow bool) (io.ReadCloser, error)
}

// logManager runs the log streams requested by the hub. Nothing is buffered
// or written to disk: what is read is forwarded.
type logManager struct {
	backend LogBackend
	send    Sender
	clk     clock.Clock
	minGap  time.Duration
	base    context.Context // the agent's shutdown context; parent of every stream

	mu      sync.Mutex
	streams map[uint64]context.CancelFunc
	closed  bool // set by shutdown: no new streams
	wg      sync.WaitGroup
}

func newLogManager(b LogBackend, send Sender, clk clock.Clock) *logManager {
	return &logManager{
		backend: b, send: send, clk: clk, minGap: logMinGap,
		base: context.Background(), streams: map[uint64]context.CancelFunc{},
	}
}

func errText(err error) string {
	s := err.Error()
	if len(s) > 200 {
		s = s[:200]
	}
	return s
}

func sendEOF(send Sender, id uint64, msg string) {
	send(&ovpv1.AgentMessage{Body: &ovpv1.AgentMessage_LogChunk{
		LogChunk: &ovpv1.LogChunk{StreamId: id, Eof: true, Error: msg},
	}})
}

func (m *logManager) active() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.streams)
}

func (m *logManager) start(req *ovpv1.LogRequest) {
	if err := validate.LogRequest(req); err != nil {
		if req.GetStreamId() != 0 {
			sendEOF(m.send, req.GetStreamId(), "invalid request")
		}
		return
	}
	m.mu.Lock()
	if m.closed || m.base.Err() != nil {
		m.mu.Unlock()
		sendEOF(m.send, req.StreamId, "agent is shutting down")
		return
	}
	if _, dup := m.streams[req.StreamId]; dup {
		m.mu.Unlock()
		return
	}
	if len(m.streams) >= maxLogStreams {
		m.mu.Unlock()
		sendEOF(m.send, req.StreamId, "too many streams")
		return
	}
	ctx, cancel := context.WithCancel(m.base)
	m.streams[req.StreamId] = cancel
	m.wg.Add(1)
	m.mu.Unlock()
	go m.pump(ctx, req)
}

// cancel stops one stream; the pump removes it from the table.
func (m *logManager) cancel(id uint64) {
	m.mu.Lock()
	cancel := m.streams[id]
	m.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (m *logManager) cancelAll() {
	m.mu.Lock()
	cancels := make([]context.CancelFunc, 0, len(m.streams))
	for _, c := range m.streams {
		cancels = append(cancels, c)
	}
	m.mu.Unlock()
	for _, c := range cancels {
		c()
	}
}

// shutdown stops every stream, refuses new ones and waits for the pumps to
// return. wg.Add only happens under mu while closed is false, so no Add can
// race with the Wait.
func (m *logManager) shutdown() {
	m.mu.Lock()
	m.closed = true
	m.mu.Unlock()
	m.cancelAll()
	m.wg.Wait()
}

func (m *logManager) forget(id uint64) {
	m.mu.Lock()
	if cancel := m.streams[id]; cancel != nil {
		cancel()
		delete(m.streams, id)
	}
	m.mu.Unlock()
}

func (m *logManager) pump(ctx context.Context, req *ovpv1.LogRequest) {
	id := req.StreamId
	defer m.wg.Done()
	defer m.forget(id)

	rc, err := m.backend.Logs(ctx, req.Name, req.Tail, req.Follow)
	if err != nil {
		if ctx.Err() == nil {
			sendEOF(m.send, id, errText(err))
		}
		return
	}
	defer rc.Close()

	// Closing the stream unblocks Read on cancellation and at the time limit.
	var timedOut atomic.Bool
	stop := make(chan struct{})
	defer close(stop)
	go func() {
		select {
		case <-m.clk.After(logMaxDuration):
			timedOut.Store(true)
			rc.Close()
		case <-ctx.Done():
			rc.Close()
		case <-stop:
		}
	}()

	buf := make([]byte, logChunkBytes)
	var last time.Time
	sent := false
	for {
		n, err := rc.Read(buf)
		if n > 0 {
			if sent && m.minGap > 0 {
				if wait := m.minGap - m.clk.Now().Sub(last); wait > 0 {
					select {
					case <-m.clk.After(wait):
					case <-ctx.Done():
						return
					}
				}
			}
			if ctx.Err() != nil {
				return // cancelled or shutting down: send nothing more
			}
			data := append([]byte(nil), buf[:n]...)
			ok := m.send(&ovpv1.AgentMessage{Body: &ovpv1.AgentMessage_LogChunk{
				LogChunk: &ovpv1.LogChunk{StreamId: id, Data: data},
			}})
			if !ok {
				return // connection lost; the hub side is gone too
			}
			sent, last = true, m.clk.Now()
		}
		if err != nil {
			switch {
			case ctx.Err() != nil:
				// Cancelled by the hub, a disconnect or shutdown: nobody is listening.
			case timedOut.Load():
				sendEOF(m.send, id, "time limit reached")
			case errors.Is(err, io.EOF):
				sendEOF(m.send, id, "")
			default:
				sendEOF(m.send, id, errText(err))
			}
			return
		}
	}
}
