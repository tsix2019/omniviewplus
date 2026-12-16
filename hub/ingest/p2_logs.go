package ingest

import (
	"errors"
	"sync"
	"time"

	"github.com/tsix2019/omniviewplus/hub/display"
	"github.com/tsix2019/omniviewplus/internal/clock"
	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
	"github.com/tsix2019/omniviewplus/proto/validate"
)

const (
	// MaxLogStreamsPerAgent is the number of concurrent log streams per agent.
	MaxLogStreamsPerAgent = 4
	// LogStreamMaxDuration is how long one log stream may stay open.
	LogStreamMaxDuration = 30 * time.Minute

	logChunksPerSecond = 20
	logBuffer          = 256 // chunks waiting for a slow browser
	logOnlinePoll      = 5 * time.Second
)

var (
	ErrAgentOffline   = errors.New("ingest: agent offline")
	ErrTooManyStreams = errors.New("ingest: too many log streams for this agent")
	ErrNoCapability   = errors.New("ingest: agent does not support this")
)

// LogEvent is one piece of a log stream. After an event with EOF set the
// stream's channel is closed.
type LogEvent struct {
	Data []byte
	EOF  bool
	Err  string // set together with EOF when the stream ended abnormally
}

// LogStream is an open log stream, keyed by its ID and the device ID (device
// names are not unique). Read events from C.
type LogStream struct {
	ID       uint64
	DeviceID int64
	C        <-chan LogEvent

	ch       chan LogEvent
	done     chan struct{}
	ended    bool
	winStart time.Time
	winCount int
}

// logBroker keeps the table of open log streams and routes LogChunk frames
// to them. Log data only passes through; nothing is stored.
type logBroker struct {
	clk    clock.Clock
	send   func(deviceID int64, m *ovpv1.HubMessage) bool
	online func(deviceID int64) bool

	mu      sync.Mutex
	next    uint64
	streams map[uint64]*LogStream
	closed  bool // shutdown ran: no new streams
}

func newLogBroker(clk clock.Clock, send func(int64, *ovpv1.HubMessage) bool, online func(int64) bool) *logBroker {
	return &logBroker{clk: clk, send: send, online: online, streams: map[uint64]*LogStream{}}
}

// open asks the agent of deviceID for a container's log. name must be a
// validated container name (validate.ContainerName).
func (b *logBroker) open(deviceID int64, name string, tail uint32, follow bool) (*LogStream, error) {
	return b.openRequest(deviceID, &ovpv1.LogRequest{
		Source: validate.LogSourceContainer, Name: name, Tail: tail, Follow: follow,
	})
}

// openRequest registers a new stream and sends the agent of deviceID a copy
// of req (Source, Name, Tail, Follow, Priority) with the new stream id; req
// itself is not modified. Every log source opens through here, so they all
// share the per-agent stream limit, the time limit, the chunk rate limit,
// the slow-consumer handling and the shutdown and reconnect races below.
// The caller has validated req's values.
func (b *logBroker) openRequest(deviceID int64, req *ovpv1.LogRequest) (*LogStream, error) {
	if !b.online(deviceID) {
		return nil, ErrAgentOffline
	}
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return nil, ErrAgentOffline
	}
	n := 0
	for _, s := range b.streams {
		if s.DeviceID == deviceID {
			n++
		}
	}
	if n >= MaxLogStreamsPerAgent {
		b.mu.Unlock()
		return nil, ErrTooManyStreams
	}
	b.next++
	// One extra slot is reserved for the final EOF event.
	ch := make(chan LogEvent, logBuffer+1)
	s := &LogStream{ID: b.next, DeviceID: deviceID, C: ch, ch: ch, done: make(chan struct{})}
	b.streams[s.ID] = s
	b.mu.Unlock()

	ok := b.send(deviceID, &ovpv1.HubMessage{Body: &ovpv1.HubMessage_LogRequest{
		LogRequest: &ovpv1.LogRequest{
			StreamId: s.ID,
			Source:   req.GetSource(),
			Name:     req.GetName(),
			Tail:     req.GetTail(),
			Follow:   req.GetFollow(),
			Priority: req.GetPriority(),
		},
	}})
	if !ok {
		b.end(s, nil, false)
		return nil, ErrAgentOffline
	}
	b.mu.Lock()
	ended := s.ended
	b.mu.Unlock()
	if ended {
		// Ended while the request was on its way: dropDevice (the agent
		// reconnected) or shutdown ran, or the agent already answered with
		// EOF. In the first two cases the agent may have started the stream,
		// so stop it; in the last the LogCancel is an extra one the agent
		// ignores (it no longer knows the id), as it is when it reaches a
		// closing connection. The caller reads the final event from C.
		b.sendCancel(s)
		return s, nil
	}
	go b.watch(s)
	return s, nil
}

// end finishes a stream exactly once. last, when not nil, is delivered as
// the final event. cancel tells the agent to stop sending.
func (b *logBroker) end(s *LogStream, last *LogEvent, cancel bool) {
	b.mu.Lock()
	if s.ended {
		b.mu.Unlock()
		return
	}
	s.ended = true
	delete(b.streams, s.ID)
	if last != nil {
		s.ch <- *last // never blocks: data events leave one slot free
	}
	close(s.ch)
	close(s.done)
	b.mu.Unlock()
	if cancel {
		b.sendCancel(s)
	}
}

func (b *logBroker) sendCancel(s *LogStream) {
	b.send(s.DeviceID, &ovpv1.HubMessage{Body: &ovpv1.HubMessage_LogCancel{
		LogCancel: &ovpv1.LogCancel{StreamId: s.ID},
	}})
}

// close is called by the consumer when it stops reading (browser gone).
func (b *logBroker) close(s *LogStream) {
	if s == nil || s.ch == nil {
		return
	}
	b.end(s, nil, true)
}

// chunk routes one LogChunk received from deviceID; c has passed
// validate.LogChunk. Log data passes through unchanged (it is content: the
// panel must show it as text); the error text is shown as the end reason,
// so it is cleaned like every other agent-supplied text (decision D2).
func (b *logBroker) chunk(deviceID int64, c *ovpv1.LogChunk) {
	now := b.clk.Now()
	b.mu.Lock()
	s := b.streams[c.GetStreamId()]
	if s == nil || s.DeviceID != deviceID {
		b.mu.Unlock()
		return
	}
	if c.GetEof() {
		b.mu.Unlock()
		b.end(s, &LogEvent{Data: c.GetData(), EOF: true, Err: display.Clean(c.GetError(), 256)}, false)
		return
	}
	if len(c.GetData()) == 0 {
		b.mu.Unlock()
		return
	}
	if now.Before(s.winStart) || now.Sub(s.winStart) >= time.Second {
		s.winStart, s.winCount = now, 0
	}
	if s.winCount >= logChunksPerSecond {
		b.mu.Unlock()
		return // over the limit: dropped
	}
	s.winCount++
	if len(s.ch) >= logBuffer {
		b.mu.Unlock()
		b.end(s, &LogEvent{EOF: true, Err: "client too slow"}, true)
		return
	}
	s.ch <- LogEvent{Data: c.GetData()}
	b.mu.Unlock()
}

// dropDevice ends all streams of a device, e.g. when its agent reconnects.
// cancel sends a LogCancel for each of them to the device's current
// connection. On a reconnect that connection is the new one: a stream the
// agent started there in the short window before dropDevice ran would
// otherwise keep sending a log nobody reads, while an agent that never saw
// a stream ignores the LogCancel (stream ids are never reused).
func (b *logBroker) dropDevice(deviceID int64, reason string, cancel bool) {
	b.mu.Lock()
	var list []*LogStream
	for _, s := range b.streams {
		if s.DeviceID == deviceID {
			list = append(list, s)
		}
	}
	b.mu.Unlock()
	for _, s := range list {
		b.end(s, &LogEvent{EOF: true, Err: reason}, cancel)
	}
}

// shutdown ends every stream with reason and refuses new ones. It sends no
// LogCancel: the hub is closing the agent connections, and an agent ends
// its log streams when its connection goes. (An open that races with
// shutdown may still send one LogCancel for its own stream; see
// openRequest. It is harmless.)
func (b *logBroker) shutdown(reason string) {
	b.mu.Lock()
	b.closed = true
	list := make([]*LogStream, 0, len(b.streams))
	for _, s := range b.streams {
		list = append(list, s)
	}
	b.mu.Unlock()
	for _, s := range list {
		b.end(s, &LogEvent{EOF: true, Err: reason}, false)
	}
}

// watch enforces the time limit and notices a vanished agent.
func (b *logBroker) watch(s *LogStream) {
	deadline := b.clk.After(LogStreamMaxDuration)
	tk := b.clk.NewTicker(logOnlinePoll)
	defer tk.Stop()
	for {
		select {
		case <-s.done:
			return
		case <-deadline:
			b.end(s, &LogEvent{EOF: true, Err: "time limit reached"}, true)
			return
		case <-tk.C():
			if !b.online(s.DeviceID) {
				b.end(s, &LogEvent{EOF: true, Err: "agent disconnected"}, false)
				return
			}
		}
	}
}
