package stream

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/tsix2019/omniviewplus/internal/clock"
)

const (
	// MaxStreamsPerUser is the number of concurrent SSE connections one user may hold.
	MaxStreamsPerUser = 6
	// KeepAliveInterval is the spacing of comment lines that keep proxies from closing the stream.
	KeepAliveInterval = 20 * time.Second
)

// sseWriteTimeout bounds each frame write so a half-open peer cannot hold a
// stream slot until the OS TCP timeout.
const sseWriteTimeout = 30 * time.Second

// ErrTooManyStreams is returned by Serve when the user is at MaxStreamsPerUser.
var ErrTooManyStreams = errors.New("stream: too many concurrent streams")

// SSE serves bus events as Server-Sent Events.
type SSE struct {
	bus *Bus
	clk clock.Clock

	mu    sync.Mutex
	conns map[int64]int

	done     chan struct{} // closed by Shutdown
	shutOnce sync.Once
}

func NewSSE(bus *Bus, clk clock.Clock) *SSE {
	return &SSE{bus: bus, clk: clk, conns: map[int64]int{}, done: make(chan struct{})}
}

// Shutdown ends every open stream: each Serve returns nil and releases its
// slot and subscription. A Serve called afterwards still opens a valid
// stream (": ok") and ends it at once, so an EventSource client sees a normal
// end of stream and reconnects later instead of failing permanently. Calling
// Shutdown more than once is harmless.
func (s *SSE) Shutdown() { s.shutOnce.Do(func() { close(s.done) }) }

func (s *SSE) acquire(userID int64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.conns[userID] >= MaxStreamsPerUser {
		return false
	}
	s.conns[userID]++
	return true
}

func (s *SSE) release(userID int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.conns[userID]--; s.conns[userID] <= 0 {
		delete(s.conns, userID)
	}
}

// Active returns the number of open streams of a user.
func (s *SSE) Active(userID int64) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.conns[userID]
}

// lineBreaks turns every SSE line terminator (CRLF, LF, CR) into "\n".
var lineBreaks = strings.NewReplacer("\r\n", "\n", "\r", "\n")

// writeEvent writes one event frame. A newline in the name would end the
// field early, so it becomes a space; a newline in the data is split over
// several "data:" lines, which the client joins back with "\n".
func writeEvent(w io.Writer, ev Event) (int, error) {
	var b strings.Builder
	b.WriteString("event: ")
	b.WriteString(strings.NewReplacer("\r", " ", "\n", " ").Replace(ev.Name))
	b.WriteByte('\n')
	for _, line := range strings.Split(lineBreaks.Replace(string(ev.Data)), "\n") {
		b.WriteString("data: ")
		b.WriteString(line)
		b.WriteByte('\n')
	}
	b.WriteByte('\n')
	return io.WriteString(w, b.String())
}

// Serve streams the events of topics to w until the client disconnects,
// Shutdown is called or recheck fails.
// topics must already be validated with ParseTopics. recheck, when not nil,
// runs on every keep-alive tick before the keep-alive is written; an error
// ends the stream, so revoked credentials stop receiving events within one
// KeepAliveInterval. It returns
// ErrTooManyStreams before writing anything when the user is at the limit;
// once the stream has started it always returns nil.
//
// Wire format: the stream opens with the comment ": ok", each event is
// "event: <name>\ndata: <json>\n\n", and ": keep-alive" is sent every
// KeepAliveInterval.
func (s *SSE) Serve(w http.ResponseWriter, r *http.Request, userID int64, topics []string, recheck func() error) error {
	if !s.acquire(userID) {
		return ErrTooManyStreams
	}
	defer s.release(userID)

	rc := http.NewResponseController(w)
	// The per-write deadline replaces the server-wide WriteTimeout, which must
	// not cut a long-lived stream. It bounds a socket write, so it uses the
	// real time.Now, not the injected clock (a fake clock never moves it).
	// Errors (http.ErrNotSupported on recorders) are ignored.
	arm := func() { _ = rc.SetWriteDeadline(time.Now().Add(sseWriteTimeout)) }

	h := w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-cache")
	h.Set("X-Accel-Buffering", "no") // nginx: do not buffer
	w.WriteHeader(http.StatusOK)

	ticker := s.clk.NewTicker(KeepAliveInterval)
	defer ticker.Stop()
	events, cancel := s.bus.Subscribe(topics)
	defer cancel()

	arm()
	if _, err := fmt.Fprint(w, ": ok\n\n"); err != nil {
		return nil
	}
	if err := rc.Flush(); err != nil {
		return nil
	}
	for {
		select {
		case <-r.Context().Done():
			return nil
		case <-s.done:
			return nil
		case ev, ok := <-events:
			if !ok {
				return nil
			}
			arm()
			if _, err := writeEvent(w, ev); err != nil {
				return nil
			}
		case <-ticker.C():
			if recheck != nil && recheck() != nil {
				return nil
			}
			arm()
			if _, err := fmt.Fprint(w, ": keep-alive\n\n"); err != nil {
				return nil
			}
		}
		arm()
		if err := rc.Flush(); err != nil {
			return nil
		}
	}
}
