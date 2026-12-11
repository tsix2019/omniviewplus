package ingest_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"google.golang.org/protobuf/proto"

	"github.com/tsix2019/omniviewplus/hub/ingest"
	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/clock"
	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
)

type p2Snap struct {
	device int64
	kind   string
	at     int64
}

type p2Agent struct {
	t   *testing.T
	ctx context.Context
	c   *websocket.Conn
}

func (a *p2Agent) send(m *ovpv1.AgentMessage) {
	a.t.Helper()
	raw, err := proto.Marshal(m)
	if err != nil {
		a.t.Fatal(err)
	}
	if err := a.c.Write(a.ctx, websocket.MessageBinary, raw); err != nil {
		a.t.Fatalf("write: %v", err)
	}
}

// until reads hub messages until match returns true, skipping the others
// (Config, SetRate, ...).
func (a *p2Agent) until(what string, match func(*ovpv1.HubMessage) bool) *ovpv1.HubMessage {
	a.t.Helper()
	for {
		_, raw, err := a.c.Read(a.ctx)
		if err != nil {
			a.t.Fatalf("waiting for %s: %v", what, err)
		}
		m := &ovpv1.HubMessage{}
		if err := proto.Unmarshal(raw, m); err != nil {
			a.t.Fatal(err)
		}
		if match(m) {
			return m
		}
	}
}

func p2Dial(t *testing.T, ctx context.Context, url, token string, caps []string) *p2Agent {
	t.Helper()
	c, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(url, "http"), &websocket.DialOptions{
		Subprotocols: []string{ovpv1.Subprotocol},
		HTTPHeader:   http.Header{"Authorization": {"Bearer " + token}},
	})
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	a := &p2Agent{t: t, ctx: ctx, c: c}
	a.send(&ovpv1.AgentMessage{Body: &ovpv1.AgentMessage_Hello{Hello: &ovpv1.Hello{
		Protocol: ovpv1.ProtocolVersion, AgentVersion: "0.2.0", InstallType: "binary",
		Hostname: "nas", Os: "linux", Arch: "amd64", Platform: "debian 13", Kernel: "6.12.0",
		Capabilities: caps,
	}}})
	a.until("Welcome", func(m *ovpv1.HubMessage) bool { return m.GetWelcome() != nil })
	return a
}

func TestP2OverWebSocket(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "ovp.db"), clock.Real())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	plain, hash := ingest.NewToken(ingest.PrefixDevice)
	id, err := st.CreateDevice(ctx, "nas", "", hash, "")
	if err != nil {
		t.Fatal(err)
	}

	snaps := make(chan p2Snap, 8)
	hub := ingest.New(ingest.Options{
		Store: st, Clock: clock.Real(), ReportInterval: 3 * time.Second, HubVersion: "0.2.0-test",
		OnSnapshot: func(d int64, kind string, at int64) { snaps <- p2Snap{d, kind, at} },
	})
	srv := httptest.NewServer(hub)
	defer srv.Close()

	// Before the agent ever connected: no capability.
	if _, err := hub.OpenLog(ctx, id, "web", 10, true); !errors.Is(err, ingest.ErrNoCapability) {
		t.Fatalf("OpenLog before Hello: err = %v, want ErrNoCapability", err)
	}
	if _, err := hub.OpenLog(ctx, id+100, "web", 10, true); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("OpenLog for an unknown device: err = %v, want store.ErrNotFound", err)
	}

	caps := []string{"snapshot.containers", "logs.container", "Not A Capability"}
	agent := p2Dial(t, ctx, srv.URL, plain, caps)
	defer agent.c.Close(websocket.StatusNormalClosure, "")

	// 1. Capabilities from Hello are stored (malformed entries dropped).
	got, err := st.DeviceCapabilities(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"snapshot.containers", "logs.container"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("stored capabilities = %v, want %v", got, want)
	}

	// 2. A Snapshot frame is stored and announced.
	body := `{"total":1,"truncated":false,"containers":[]}`
	agent.send(&ovpv1.AgentMessage{Body: &ovpv1.AgentMessage_Snapshot{
		Snapshot: &ovpv1.Snapshot{Kind: "containers", Json: []byte(body)},
	}})
	var ev p2Snap
	select {
	case ev = <-snaps:
	case <-ctx.Done():
		t.Fatal("OnSnapshot was not called")
	}
	js, at, err := st.GetSnapshot(ctx, id, "containers")
	if err != nil {
		t.Fatal(err)
	}
	if string(js) != body {
		t.Fatalf("stored snapshot = %s", js)
	}
	if ev != (p2Snap{id, "containers", at}) {
		t.Fatalf("OnSnapshot(%+v), stored updated_at = %d", ev, at)
	}

	// 3. An invalid snapshot is dropped without closing the connection.
	agent.send(&ovpv1.AgentMessage{Body: &ovpv1.AgentMessage_Snapshot{
		Snapshot: &ovpv1.Snapshot{Kind: "bogus", Json: []byte(`{}`)},
	}})

	// 4. A log stream: LogRequest goes out, LogChunk comes back, LogCancel on close.
	stream, err := hub.OpenLog(ctx, id, "web", 10, true)
	if err != nil {
		t.Fatalf("OpenLog: %v", err)
	}
	req := agent.until("LogRequest", func(m *ovpv1.HubMessage) bool { return m.GetLogRequest() != nil }).GetLogRequest()
	if req.GetStreamId() != stream.ID || req.GetSource() != "container" || req.GetName() != "web" || req.GetTail() != 10 || !req.GetFollow() {
		t.Fatalf("LogRequest = %v", req)
	}
	agent.send(&ovpv1.AgentMessage{Body: &ovpv1.AgentMessage_LogChunk{
		LogChunk: &ovpv1.LogChunk{StreamId: stream.ID, Data: []byte("hello\n")},
	}})
	select {
	case le := <-stream.C:
		if string(le.Data) != "hello\n" || le.EOF {
			t.Fatalf("log event = %+v", le)
		}
	case <-ctx.Done():
		t.Fatal("log chunk not delivered")
	}
	hub.CloseLog(stream)
	cancelMsg := agent.until("LogCancel", func(m *ovpv1.HubMessage) bool { return m.GetLogCancel() != nil })
	if cancelMsg.GetLogCancel().GetStreamId() != stream.ID {
		t.Fatalf("LogCancel = %v", cancelMsg.GetLogCancel())
	}
	hub.CloseLog(stream) // idempotent

	// 5. A reconnect ends the streams of the old connection.
	old, err := hub.OpenLog(ctx, id, "web", 0, true)
	if err != nil {
		t.Fatal(err)
	}
	agent2 := p2Dial(t, ctx, srv.URL, plain, []string{"snapshot.containers"})
	defer agent2.c.Close(websocket.StatusNormalClosure, "")
	select {
	case le := <-old.C:
		if !le.EOF || le.Err != "agent reconnected" {
			t.Fatalf("event after reconnect = %+v", le)
		}
	case <-ctx.Done():
		t.Fatal("old stream not ended on reconnect")
	}
	// The new connection did not announce logs.container.
	if _, err := hub.OpenLog(ctx, id, "web", 0, true); !errors.Is(err, ingest.ErrNoCapability) {
		t.Fatalf("OpenLog after capability loss: err = %v, want ErrNoCapability", err)
	}
}

// Close ends every open log stream, so their watchers do not outlive the
// hub, and refuses new ones (watch A17-3).
func TestP2HubCloseEndsLogStreams(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "ovp.db"), clock.Real())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	plain, hash := ingest.NewToken(ingest.PrefixDevice)
	id, err := st.CreateDevice(ctx, "nas", "", hash, "")
	if err != nil {
		t.Fatal(err)
	}
	hub := ingest.New(ingest.Options{Store: st, Clock: clock.Real(), ReportInterval: 3 * time.Second, HubVersion: "0.2.0-test"})
	srv := httptest.NewServer(hub)
	defer srv.Close()
	agent := p2Dial(t, ctx, srv.URL, plain, []string{"logs.container"})
	defer agent.c.Close(websocket.StatusNormalClosure, "")

	stream, err := hub.OpenLog(ctx, id, "web", 0, true)
	if err != nil {
		t.Fatal(err)
	}
	agent.until("LogRequest", func(m *ovpv1.HubMessage) bool { return m.GetLogRequest() != nil })
	// The agent must keep reading for the close handshake to finish.
	go func() {
		for {
			if _, _, err := agent.c.Read(ctx); err != nil {
				return
			}
		}
	}()
	hub.Close()
	select {
	case le, ok := <-stream.C:
		if !ok || !le.EOF || le.Err != "hub shutting down" {
			t.Fatalf("event after Close = %+v ok=%v", le, ok)
		}
	case <-ctx.Done():
		t.Fatal("stream not ended by Close")
	}
	if _, err := hub.OpenLog(ctx, id, "web", 0, true); !errors.Is(err, ingest.ErrAgentOffline) {
		t.Fatalf("OpenLog after Close: err = %v, want ErrAgentOffline", err)
	}
}

// LogChunk frames are validated before they are routed: a chunk without a
// stream id or with oversized data is dropped, the connection stays up.
func TestP2InvalidLogChunkIsDropped(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "ovp.db"), clock.Real())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	plain, hash := ingest.NewToken(ingest.PrefixDevice)
	id, err := st.CreateDevice(ctx, "nas", "", hash, "")
	if err != nil {
		t.Fatal(err)
	}
	hub := ingest.New(ingest.Options{Store: st, Clock: clock.Real(), ReportInterval: 3 * time.Second, HubVersion: "0.2.0-test"})
	defer hub.Close()
	srv := httptest.NewServer(hub)
	defer srv.Close()
	agent := p2Dial(t, ctx, srv.URL, plain, []string{"logs.container"})
	defer agent.c.Close(websocket.StatusNormalClosure, "")

	stream, err := hub.OpenLog(ctx, id, "web", 0, true)
	if err != nil {
		t.Fatal(err)
	}
	defer hub.CloseLog(stream)
	agent.until("LogRequest", func(m *ovpv1.HubMessage) bool { return m.GetLogRequest() != nil })
	agent.send(&ovpv1.AgentMessage{Body: &ovpv1.AgentMessage_LogChunk{
		LogChunk: &ovpv1.LogChunk{StreamId: stream.ID, Data: make([]byte, 64<<10+1)},
	}})
	agent.send(&ovpv1.AgentMessage{Body: &ovpv1.AgentMessage_LogChunk{
		LogChunk: &ovpv1.LogChunk{StreamId: stream.ID, Data: []byte("ok\n")},
	}})
	select {
	case le := <-stream.C:
		if string(le.Data) != "ok\n" || le.EOF {
			t.Fatalf("first delivered event = %d bytes, EOF=%v; want the valid chunk only", len(le.Data), le.EOF)
		}
	case <-ctx.Done():
		t.Fatal("valid chunk not delivered")
	}
}
