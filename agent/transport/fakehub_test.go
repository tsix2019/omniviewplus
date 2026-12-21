package transport

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"google.golang.org/protobuf/proto"

	"github.com/tsix2019/omniviewplus/internal/clock"
	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
	"github.com/tsix2019/omniviewplus/proto/validate"
)

// t0 is where the fake clock starts.
var t0 = time.Unix(1_800_000_000, 0)

// recv waits for a value; the timeout only exists to fail a stuck test.
func recv[T any](t *testing.T, ch <-chan T, what string) T {
	t.Helper()
	select {
	case v := <-ch:
		return v
	case <-time.After(5 * time.Second):
		t.Fatalf("timed out waiting for %s", what)
	}
	var zero T
	return zero
}

// ---------- fake hub ----------

type fakeHub struct {
	t     *testing.T
	srv   *httptest.Server
	conns chan *hubConn

	reject          atomic.Int32 // non-zero: answer the handshake with this HTTP status
	closeAfterHello atomic.Int32 // non-zero: close with this code right after Hello
	noPong          atomic.Bool  // true: do not answer pings
	handshakes      atomic.Int32 // number of requests that reached /ws/agent
}

type hubConn struct {
	t           *testing.T
	ws          *websocket.Conn
	hdr         http.Header
	subprotocol string

	hellos   chan *ovpv1.Hello
	reports  chan *ovpv1.Report
	hardware chan *ovpv1.Hardware
	netinfo  chan *ovpv1.NetInfo
	results  chan *ovpv1.UpgradeResult
}

func newFakeHub(t *testing.T) *fakeHub {
	h := &fakeHub{t: t, conns: make(chan *hubConn, 64)}
	h.srv = httptest.NewServer(http.HandlerFunc(h.serve))
	t.Cleanup(h.srv.Close)
	return h
}

func (h *fakeHub) serve(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/ws/agent" {
		http.NotFound(w, r)
		return
	}
	h.handshakes.Add(1)
	if code := h.reject.Load(); code != 0 {
		http.Error(w, "rejected", int(code))
		return
	}
	ws, err := websocket.Accept(w, r, &websocket.AcceptOptions{
		Subprotocols:   []string{Subprotocol},
		OnPingReceived: func(context.Context, []byte) bool { return !h.noPong.Load() },
	})
	if err != nil {
		return
	}
	defer ws.CloseNow()
	ws.SetReadLimit(validate.MaxFrameBytes)

	hc := &hubConn{
		t: h.t, ws: ws, hdr: r.Header.Clone(), subprotocol: ws.Subprotocol(),
		hellos:   make(chan *ovpv1.Hello, 4),
		reports:  make(chan *ovpv1.Report, 1024),
		hardware: make(chan *ovpv1.Hardware, 64),
		netinfo:  make(chan *ovpv1.NetInfo, 64),
		results:  make(chan *ovpv1.UpgradeResult, 64),
	}
	h.conns <- hc

	for {
		_, data, err := ws.Read(context.Background())
		if err != nil {
			return
		}
		m := &ovpv1.AgentMessage{}
		if err := proto.Unmarshal(data, m); err != nil {
			h.t.Errorf("hub: undecodable agent frame: %v", err)
			return
		}
		switch b := m.GetBody().(type) {
		case *ovpv1.AgentMessage_Hello:
			hc.hellos <- b.Hello
			if code := h.closeAfterHello.Load(); code != 0 {
				ws.Close(websocket.StatusCode(code), "closed by test")
				return
			}
		case *ovpv1.AgentMessage_Report:
			hc.reports <- b.Report
		case *ovpv1.AgentMessage_Hardware:
			hc.hardware <- b.Hardware
		case *ovpv1.AgentMessage_NetInfo:
			hc.netinfo <- b.NetInfo
		case *ovpv1.AgentMessage_UpgradeResult:
			hc.results <- b.UpgradeResult
		}
	}
}

func (h *fakeHub) accept() *hubConn { return recv(h.t, h.conns, "an agent connection") }

func (c *hubConn) send(m *ovpv1.HubMessage) {
	c.t.Helper()
	b, err := proto.Marshal(m)
	if err != nil {
		c.t.Fatal(err)
	}
	if err := c.ws.Write(context.Background(), websocket.MessageBinary, b); err != nil {
		c.t.Fatalf("hub: write: %v", err)
	}
}

func (c *hubConn) welcome(issuedToken string) {
	c.send(&ovpv1.HubMessage{Body: &ovpv1.HubMessage_Welcome{Welcome: &ovpv1.Welcome{
		DeviceId: 12, IssuedToken: issuedToken, HubVersion: "0.1.0",
	}}})
}

func (c *hubConn) config(intervalSec uint32, probes ...*ovpv1.ProbeSpec) {
	c.send(&ovpv1.HubMessage{Body: &ovpv1.HubMessage_Config{Config: &ovpv1.Config{
		IntervalSec: intervalSec, Probes: probes,
	}}})
}

func (c *hubConn) setRate(intervalSec, ttlSec uint32) {
	c.send(&ovpv1.HubMessage{Body: &ovpv1.HubMessage_SetRate{SetRate: &ovpv1.SetRate{
		IntervalSec: intervalSec, TtlSec: ttlSec,
	}}})
}

func (c *hubConn) refreshHardware() {
	c.send(&ovpv1.HubMessage{Body: &ovpv1.HubMessage_RefreshHardware{RefreshHardware: &ovpv1.RefreshHardware{}}})
}

// drop cuts the connection without a close handshake.
func (c *hubConn) drop() { c.ws.CloseNow() }

// ---------- client harness ----------

type harness struct {
	t   *testing.T
	hub *fakeHub
	clk *clock.Fake
	c   *Client

	done chan struct{} // closed when Run returns
	err  error         // Run's return value; read only after done is closed

	disc      chan websocket.StatusCode
	welcomes  chan *ovpv1.Welcome
	upgrades  chan *ovpv1.Upgrade
	probeSets chan []*ovpv1.ProbeSpec
	collects  atomic.Int64
	pongs     chan struct{}
	pingEvery time.Duration // defaults to 24h so pings do not interfere; ping tests lower it
}

// newHarness starts a client against a fake hub. mod may adjust the hub and
// the options before the client starts.
func newHarness(t *testing.T, mod func(h *harness, o *Options)) *harness {
	h := &harness{
		t:         t,
		hub:       newFakeHub(t),
		clk:       clock.NewFake(t0),
		done:      make(chan struct{}),
		disc:      make(chan websocket.StatusCode, 64),
		welcomes:  make(chan *ovpv1.Welcome, 16),
		upgrades:  make(chan *ovpv1.Upgrade, 16),
		probeSets: make(chan []*ovpv1.ProbeSpec, 16),
		pongs:     make(chan struct{}, 64),
		pingEvery: 24 * time.Hour,
	}
	o := Options{
		HubURL: h.hub.srv.URL,
		Token:  "ovp_dev_test",
		Hello:  &ovpv1.Hello{AgentVersion: "0.1.0", Hostname: "box", Os: "linux", Arch: "amd64"},
		Clock:  h.clk,
		Log:    slog.New(slog.DiscardHandler),
		Rand:   func() float64 { return 0.5 }, // no jitter
		Collect: func(context.Context) []*ovpv1.Sample {
			n := h.collects.Add(1)
			return []*ovpv1.Sample{{Metric: "cpu.usage", Value: float64(n)}}
		},
		SetProbes: func(specs []*ovpv1.ProbeSpec) { h.probeSets <- specs },
		Hardware:  func(context.Context) ([]byte, error) { return []byte(`{"hw":1}`), nil },
		NetInfo:   func(context.Context) ([]byte, error) { return []byte(`{"private_ips":[]}`), nil },
		OnWelcome: func(w *ovpv1.Welcome) { h.welcomes <- w },
		OnUpgrade: func(u *ovpv1.Upgrade) { h.upgrades <- u },
	}
	if mod != nil {
		mod(h, &o)
	}
	c, err := New(o)
	if err != nil {
		t.Fatal(err)
	}
	c.hookDisconnect = func(code websocket.StatusCode) { h.disc <- code }
	c.hookPong = func() { h.pongs <- struct{}{} }
	c.pingEvery = h.pingEvery
	h.c = c

	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		h.err = c.Run(ctx)
		close(h.done)
	}()
	t.Cleanup(func() {
		cancel()
		select {
		case <-h.done:
		case <-time.After(5 * time.Second):
			t.Error("client did not stop")
		}
	})
	return h
}

// sync passes the client's barrier: when it returns, every action due at the
// current fake time has run and the loop has re-armed its timer.
func (h *harness) sync() snapshot {
	h.t.Helper()
	ack := make(chan snapshot, 1)
	select {
	case h.c.syncC <- ack:
	case <-time.After(5 * time.Second):
		h.t.Fatal("client loop did not reach its barrier")
	}
	return <-ack
}

func (h *harness) advance(d time.Duration) snapshot {
	h.t.Helper()
	h.clk.Advance(d)
	return h.sync()
}

// connect completes the handshake on the next incoming connection and
// consumes the Hardware and NetInfo messages that follow Welcome.
func (h *harness) connect() *hubConn {
	h.t.Helper()
	hc := h.hub.accept()
	recv(h.t, hc.hellos, "Hello")
	hc.welcome("")
	recv(h.t, h.welcomes, "OnWelcome")
	recv(h.t, hc.hardware, "Hardware")
	recv(h.t, hc.netinfo, "NetInfo")
	return hc
}

// redial advances the fake clock one second at a time until the client's next
// dial reaches the hub, and returns that connection with Hello not yet
// consumed. Use it when the moment of the next dial is not known exactly
// (after a long outage with many failed attempts).
//
// Once the client is dialling or connected, the clock stands still: the hub
// queues the connection a moment after the handshake, and advancing the clock
// meanwhile could run past the client's Welcome timeout (seen on loaded CI
// runners: "no Welcome within 15s of Hello", then the test wrote to a
// connection the client had closed).
func (h *harness) redial() *hubConn {
	h.t.Helper()
	deadline := time.Now().Add(5 * time.Second) // only to fail a stuck test
	for {
		select {
		case hc := <-h.hub.conns:
			return hc
		default:
		}
		if time.Now().After(deadline) {
			h.t.Fatal("the client did not reconnect")
		}
		if s := h.sync(); s.Dialing || s.Connected {
			select {
			case hc := <-h.hub.conns:
				return hc
			case <-time.After(10 * time.Millisecond):
			}
			continue
		}
		h.advance(time.Second)
	}
}
