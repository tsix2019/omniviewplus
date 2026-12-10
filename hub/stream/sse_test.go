package stream

import (
	"bufio"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/internal/clock"
)

type sseEnv struct {
	bus *Bus
	sse *SSE
	clk *clock.Fake
	srv *httptest.Server
}

// newSSEEnv serves SSE at /?topics=... for user 1 (or the user in ?user=2).
func newSSEEnv(t *testing.T) *sseEnv {
	t.Helper()
	e := &sseEnv{bus: NewBus(), clk: clock.NewFake(time.UnixMilli(1_790_000_000_000))}
	e.sse = NewSSE(e.bus, e.clk)
	e.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		topics, err := ParseTopics(r.URL.Query().Get("topics"))
		if err != nil {
			http.Error(w, "bad topics", http.StatusBadRequest)
			return
		}
		user := int64(1)
		if r.URL.Query().Get("user") == "2" {
			user = 2
		}
		if err := e.sse.Serve(w, r, user, topics); errors.Is(err, ErrTooManyStreams) {
			http.Error(w, "too many", http.StatusTooManyRequests)
		}
	}))
	t.Cleanup(e.srv.Close)
	return e
}

type sseConn struct {
	resp   *http.Response
	rd     *bufio.Reader
	cancel context.CancelFunc
}

func (e *sseEnv) open(t *testing.T, query string) *sseConn {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	req, _ := http.NewRequestWithContext(ctx, "GET", e.srv.URL+"/?"+query, nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { resp.Body.Close() })
	return &sseConn{resp: resp, rd: bufio.NewReader(resp.Body), cancel: cancel}
}

// frame reads lines up to the blank line that ends an SSE frame.
func (c *sseConn) frame(t *testing.T) string {
	t.Helper()
	var lines []string
	for {
		line, err := c.rd.ReadString('\n')
		if err != nil {
			t.Fatalf("read stream: %v (got %q so far)", err, lines)
		}
		line = strings.TrimRight(line, "\n")
		if line == "" {
			return strings.Join(lines, "\n")
		}
		lines = append(lines, line)
	}
}

func TestSSEStreamsEvents(t *testing.T) {
	e := newSSEEnv(t)
	c := e.open(t, "topics=overview,device:7")
	if c.resp.StatusCode != 200 {
		t.Fatalf("status = %d", c.resp.StatusCode)
	}
	if ct := c.resp.Header.Get("Content-Type"); ct != "text/event-stream" {
		t.Fatalf("Content-Type = %q", ct)
	}
	if cc := c.resp.Header.Get("Cache-Control"); cc != "no-cache" {
		t.Fatalf("Cache-Control = %q", cc)
	}
	if got := c.frame(t); got != ": ok" {
		t.Fatalf("first frame = %q; want \": ok\"", got)
	}
	// ": ok" is written after subscribing, so these cannot be missed.
	e.bus.Publish("overview", "device.status", StatusEvent{ID: 7, Online: true, LastSeen: 5})
	e.bus.Publish("alerts", "alert.fired", map[string]int{"id": 1}) // not subscribed
	e.bus.Publish("device:7", "metrics", MetricsEvent{TS: 9, Samples: []SampleEvent{}})

	if got := c.frame(t); got != "event: device.status\ndata: {\"id\":7,\"online\":true,\"last_seen\":5}" {
		t.Fatalf("frame = %q", got)
	}
	if got := c.frame(t); got != "event: metrics\ndata: {\"ts\":9,\"samples\":[]}" {
		t.Fatalf("frame = %q", got)
	}
}

func TestSSEKeepAlive(t *testing.T) {
	e := newSSEEnv(t)
	c := e.open(t, "topics=alerts")
	c.frame(t) // ": ok" — the keep-alive ticker exists by now
	e.clk.Advance(KeepAliveInterval)
	if got := c.frame(t); got != ": keep-alive" {
		t.Fatalf("frame = %q; want \": keep-alive\"", got)
	}
}

func TestSSEPerUserLimitAndRelease(t *testing.T) {
	e := newSSEEnv(t)
	var conns []*sseConn
	for i := 0; i < MaxStreamsPerUser; i++ {
		c := e.open(t, "topics=overview")
		c.frame(t)
		conns = append(conns, c)
	}
	if n := e.sse.Active(1); n != MaxStreamsPerUser {
		t.Fatalf("Active = %d; want %d", n, MaxStreamsPerUser)
	}
	if over := e.open(t, "topics=overview"); over.resp.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("7th stream status = %d; want 429", over.resp.StatusCode)
	}
	// Another user is not affected.
	other := e.open(t, "topics=overview&user=2")
	if other.resp.StatusCode != 200 {
		t.Fatalf("other user's status = %d", other.resp.StatusCode)
	}

	conns[0].cancel() // client goes away
	eventually(t, "the slot to be released", func() bool { return e.sse.Active(1) == MaxStreamsPerUser-1 })
	eventually(t, "the bus subscription to be dropped", func() bool {
		e.bus.mu.RLock()
		defer e.bus.mu.RUnlock()
		return e.bus.counts["overview"] == MaxStreamsPerUser // 5 of user 1 + 1 of user 2
	})
	again := e.open(t, "topics=overview")
	if again.resp.StatusCode != 200 {
		t.Fatalf("stream after release status = %d", again.resp.StatusCode)
	}
}

func TestSSESubscribingBoostsDevice(t *testing.T) {
	e := newSSEEnv(t)
	br := NewBridge(e.bus, e.clk)
	var log boostLog
	br.SetBooster(log.add)
	c := e.open(t, "topics=device:42")
	c.frame(t)
	if got := log.take(); len(got) != 1 || got[0] != 42 {
		t.Fatalf("boosts = %v; want [42]", got)
	}
}

func TestWriteEventFraming(t *testing.T) {
	cases := []struct {
		name string
		ev   Event
		want string
	}{
		{"plain", Event{Name: "m", Data: []byte(`{"a":1}`)}, "event: m\ndata: {\"a\":1}\n\n"},
		{"newline in data", Event{Name: "m", Data: []byte("a\nb")}, "event: m\ndata: a\ndata: b\n\n"},
		{"crlf and cr in data", Event{Name: "m", Data: []byte("a\r\nb\rc")}, "event: m\ndata: a\ndata: b\ndata: c\n\n"},
		{"newline in name", Event{Name: "x\ny", Data: []byte("{}")}, "event: x y\ndata: {}\n\n"},
		{"empty data", Event{Name: "m"}, "event: m\ndata: \n\n"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var sb strings.Builder
			if _, err := writeEvent(&sb, c.ev); err != nil {
				t.Fatal(err)
			}
			if sb.String() != c.want {
				t.Fatalf("got %q; want %q", sb.String(), c.want)
			}
		})
	}
}
