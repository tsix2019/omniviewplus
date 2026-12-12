package transport

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
	"google.golang.org/protobuf/proto"

	"github.com/tsix2019/omniviewplus/internal/clock"
	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
	"github.com/tsix2019/omniviewplus/proto/validate"
)

const (
	protocolVersion = ovpv1.ProtocolVersion

	defaultInterval = 30 * time.Second
	minInterval     = time.Second
	maxInterval     = time.Hour
	maxBoostTTL     = 120 * time.Second
	netInfoInterval = 5 * time.Minute
	// The hub limits Report frames per connection with a token bucket: two
	// frames per second, burst 600 (spec 19.2). After Welcome the first
	// backfillBurst buffered reports are sent back-to-back, which leaves about
	// 100 tokens for live reports; any remainder follows one per backfillGap.
	backfillBurst = 500
	backfillGap   = 600 * time.Millisecond
	maxReportAge  = time.Hour // the hub discards older reports

	dialTimeout  = 15 * time.Second
	writeTimeout = 10 * time.Second

	maxHardwareBytes = validate.MaxHardwareBytes
	maxNetInfoBytes  = validate.MaxNetInfoBytes

	statusNone websocket.StatusCode = -1
)

// Close codes of spec section 6.2, typed for use with coder/websocket.
const (
	CloseProtocol    websocket.StatusCode = ovpv1.CloseProtocol    // 4001: protocol not supported by the hub
	CloseBadToken    websocket.StatusCode = ovpv1.CloseBadToken    // 4003: token invalid
	CloseReplaced    websocket.StatusCode = ovpv1.CloseReplaced    // 4008: a newer connection took over
	CloseRateLimited websocket.StatusCode = ovpv1.CloseRateLimited // 4029: rate limited
)

const (
	pingInterval   = ovpv1.PingInterval
	pongTimeout    = ovpv1.PingTimeout
	welcomeTimeout = 15 * time.Second
	badTokenRetry  = 5 * time.Minute
)

// ErrProtocolMismatch is returned by Run after the hub closed the connection
// with code 4001. The client does not reconnect.
var ErrProtocolMismatch = errors.New("transport: hub does not support this agent's protocol version")

// Options configures a Client. Collect and Hello are required, and so is
// either Token or EnrollToken plus Fingerprint.
type Options struct {
	HubURL      string
	Token       string
	EnrollToken string
	Fingerprint string
	Hello       *ovpv1.Hello
	// BuildHello, if set, is called on the loop goroutine before every
	// connection's Hello, so that what the agent declares (capabilities,
	// unsupported metrics) is evaluated again on each reconnect. A nil
	// result sends the previous Hello again; Hello is the first one.
	BuildHello func() *ovpv1.Hello
	HTTPClient *http.Client
	Clock      clock.Clock
	Log        *slog.Logger
	Rand       func() float64

	Collect     func(ctx context.Context) []*ovpv1.Sample
	DrainProbes func() []*ovpv1.ProbeResult
	SetProbes   func(specs []*ovpv1.ProbeSpec)
	Hardware    func(ctx context.Context) ([]byte, error)
	NetInfo     func(ctx context.Context) ([]byte, error)
	OnWelcome   func(w *ovpv1.Welcome)
	OnUpgrade   func(u *ovpv1.Upgrade)

	// v0.2 extension hooks, all optional. They run on the loop goroutine and
	// must not block. OnConnected runs once Welcome has arrived.
	// OnDisconnected runs whenever a connection attempt ends: after a
	// welcomed connection ends, but also after a failed dial or a connection
	// that never got its Welcome, so it may run without a preceding
	// OnConnected and several times in a row. It also runs for the final
	// close after a protocol mismatch (4001), after which Run returns
	// without dialling again. It does not run when Run returns because ctx
	// is done. HandleHub returns true when it consumed the message.
	OnConnected    func()
	OnDisconnected func()
	HandleHub      func(m *ovpv1.HubMessage) bool

	// v0.5 hooks for the status file, optional, on the loop goroutine, must
	// not block. OnConnError runs right after OnDisconnected, in the same
	// cases, with the error that ended the attempt or the connection.
	// OnReportSent runs after a Report frame was written (live or
	// backfilled); at is when that report was collected.
	OnConnError  func(err error)
	OnReportSent func(at time.Time)
}

type eventKind int

const (
	evDial      eventKind = iota // a dial attempt finished
	evMessage                    // the hub sent a message
	evReadError                  // the read loop ended
	evSend                       // an inventory message is ready to send
	evResult                     // an UpgradeResult should be sent
)

type event struct {
	kind eventKind
	gen  uint64
	conn *websocket.Conn
	code websocket.StatusCode
	err  error
	hub  *ovpv1.HubMessage
	out  *ovpv1.AgentMessage
}

// snapshot is what the test barrier returns.
type snapshot struct {
	Connected bool
	Ready     bool
	Dialing   bool
	Queued    int
	Sent      uint64
	NextDial  time.Time
	Interval  time.Duration
}

// Client maintains the connection to the hub. All mutable state belongs to
// the goroutine running Run; other goroutines talk to it through events.
type Client struct {
	o     Options
	hello *ovpv1.Hello
	wsURL string
	clk   clock.Clock
	log   *slog.Logger

	events chan event
	syncC  chan chan snapshot // test barrier
	done   chan struct{}      // closed when Run returns

	// ---- owned by Run ----
	token   string
	conn    *websocket.Conn
	gen     uint64 // bumped on every dial and every disconnect; stale events are ignored
	dialing bool
	ready   bool  // Welcome received on the current connection
	fatal   error // set when reconnecting must stop

	base     time.Duration // interval from Config
	boost    time.Duration // interval from SetRate, valid until boostEnd
	boostEnd time.Time

	q             queue // reports waiting for backfill
	bo            backoff
	burstLeft     int       // backfill frames this connection may still send without pacing
	lastBackfill  time.Time // when the last backfill frame went out
	sent          uint64
	pendingResult *ovpv1.AgentMessage

	// Deadlines; the zero time means "not scheduled".
	nextDial    time.Time
	nextCollect time.Time
	nextFlush   time.Time
	nextNetInfo time.Time
	welcomeDue  time.Time // set in task 14
	nextPing    time.Time // set in task 14
	pongDue     time.Time // set in task 14

	pingEvery time.Duration
	pingSeq   uint64        // sequence number of the last ping sent (owned by Run)
	pongSeq   atomic.Uint64 // sequence number of the last ping that was answered

	hookDisconnect func(code websocket.StatusCode) // test hook
	hookPong       func()                          // test hook

	online atomic.Bool // mirrors ready for Send; written only by the loop
}

// New validates the options and returns a Client.
func New(o Options) (*Client, error) {
	if o.Token == "" && (o.EnrollToken == "" || o.Fingerprint == "") {
		return nil, errors.New("transport: need a device token, or an enrollment token plus fingerprint")
	}
	if o.Collect == nil {
		return nil, errors.New("transport: Options.Collect is required")
	}
	if o.Hello == nil {
		return nil, errors.New("transport: Options.Hello is required")
	}
	ws, err := WSURL(o.HubURL)
	if err != nil {
		return nil, err
	}
	if o.Clock == nil {
		o.Clock = clock.Real()
	}
	if o.Log == nil {
		o.Log = slog.Default()
	}
	if o.Rand == nil {
		o.Rand = rand.Float64
	}
	hello := proto.Clone(o.Hello).(*ovpv1.Hello)
	hello.Protocol = protocolVersion

	c := &Client{
		o:         o,
		hello:     hello,
		wsURL:     ws,
		clk:       o.Clock,
		log:       o.Log,
		events:    make(chan event, 64),
		syncC:     make(chan chan snapshot),
		done:      make(chan struct{}),
		token:     o.Token,
		base:      defaultInterval,
		bo:        backoff{rnd: o.Rand},
		pingEvery: pingInterval,
	}
	c.q.setLimit(queueCap(defaultInterval))
	return c, nil
}

// Run connects, reports and reconnects until ctx is done.
func (c *Client) Run(ctx context.Context) error {
	ctx, cancel := context.WithCancel(ctx)
	defer close(c.done)
	defer cancel()
	defer func() {
		if c.conn != nil {
			c.conn.CloseNow()
		}
	}()

	start := c.clk.Now()
	c.nextDial, c.nextCollect = start, start

	var ack chan snapshot
	for {
		now := c.clk.Now()
		c.handleDue(ctx, now)
		if c.fatal != nil {
			return c.fatal
		}
		timer := c.clk.After(c.untilNext(now))
		if ack != nil {
			ack <- c.snapshot(now)
			ack = nil
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case ev := <-c.events:
			c.handleEvent(ctx, c.clk.Now(), ev)
		case ack = <-c.syncC:
		case <-timer:
		}
	}
}

// SendUpgradeResult queues an UpgradeResult; it is sent once the hub has
// welcomed us. Safe to call from any goroutine.
func (c *Client) SendUpgradeResult(r *ovpv1.UpgradeResult) {
	c.post(event{kind: evResult, out: &ovpv1.AgentMessage{Body: &ovpv1.AgentMessage_UpgradeResult{UpgradeResult: r}}})
}

// post hands an event to the loop. It reports false when Run has returned.
func (c *Client) post(ev event) bool {
	select {
	case c.events <- ev:
		return true
	case <-c.done:
		return false
	}
}

func (c *Client) snapshot(now time.Time) snapshot {
	return snapshot{
		Connected: c.conn != nil,
		Ready:     c.ready,
		Dialing:   c.dialing,
		Queued:    c.q.len(),
		Sent:      c.sent,
		NextDial:  c.nextDial,
		Interval:  c.interval(now),
	}
}

// ---------- scheduling ----------

func due(t, now time.Time) bool { return !t.IsZero() && !now.Before(t) }

// untilNext returns how long to sleep until the earliest deadline.
func (c *Client) untilNext(now time.Time) time.Duration {
	next := c.nextCollect
	for _, t := range []time.Time{c.nextDial, c.nextFlush, c.nextNetInfo, c.welcomeDue, c.nextPing, c.pongDue} {
		if !t.IsZero() && t.Before(next) {
			next = t
		}
	}
	if d := next.Sub(now); d > time.Millisecond {
		return d
	}
	return time.Millisecond
}

// interval is the current report interval: the boost while it lasts, else
// the base interval.
func (c *Client) interval(now time.Time) time.Duration {
	if c.boost > 0 && now.Before(c.boostEnd) {
		return min(c.boost, c.base) // a boost is never slower than the base interval
	}
	return c.base
}

// pullIn moves the next collection earlier when the interval just shrank.
func (c *Client) pullIn(now time.Time) {
	if t := now.Add(c.interval(now)); t.Before(c.nextCollect) {
		c.nextCollect = t
	}
}

func clampInterval(sec uint32) time.Duration {
	if sec == 0 {
		return defaultInterval
	}
	d := time.Duration(sec) * time.Second
	if d > maxInterval {
		return maxInterval
	}
	return d
}

// handleDue runs every action whose deadline has passed.
func (c *Client) handleDue(ctx context.Context, now time.Time) {
	if due(c.nextDial, now) {
		c.nextDial = time.Time{}
		c.startDial(ctx)
	}
	if due(c.welcomeDue, now) {
		c.welcomeDue = time.Time{}
		if c.conn != nil && !c.ready {
			c.disconnect(now, statusNone, errors.New("no Welcome within 15s of Hello"))
		}
	}
	if due(c.pongDue, now) {
		c.pongDue = time.Time{}
		if c.conn != nil && c.pongSeq.Load() != c.pingSeq {
			c.disconnect(now, statusNone, errors.New("no pong within 10s"))
		}
	}
	if due(c.nextPing, now) {
		c.nextPing = time.Time{}
		if c.conn != nil {
			c.startPing(ctx)
			c.pongDue = now.Add(pongTimeout)
			c.nextPing = now.Add(c.pingEvery)
		}
	}
	if due(c.nextCollect, now) {
		c.collect(ctx, now)
		c.nextCollect = now.Add(c.interval(now))
	}
	if due(c.nextNetInfo, now) {
		c.nextNetInfo = now.Add(netInfoInterval)
		c.sendAsync(ctx, c.buildNetInfo)
	}
	c.flush(ctx, now)
}

// startPing sends a ping in the background. The loop checks at pongDue
// whether this ping has been answered.
func (c *Client) startPing(ctx context.Context) {
	c.pingSeq++
	seq, conn := c.pingSeq, c.conn
	go func() {
		if conn.Ping(ctx) != nil {
			return
		}
		c.pongSeq.Store(seq)
		if c.hookPong != nil {
			c.hookPong()
		}
	}()
}

// ---------- collecting and sending reports ----------

func (c *Client) collect(ctx context.Context, now time.Time) {
	samples := c.o.Collect(ctx)
	var probes []*ovpv1.ProbeResult
	if c.o.DrainProbes != nil {
		probes = c.o.DrainProbes()
	}
	// The slices from the callbacks may be reused by their owner: encode now
	// and keep only the bytes.
	body, err := encodeReportBody(now, samples, probes)
	if err != nil {
		c.log.Warn("cannot encode report", "err", err)
		return
	}
	c.q.setLimit(queueCap(c.interval(now)))
	it := item{at: now, body: body}
	if c.ready && c.writeReport(ctx, now, it) {
		return // live report: sent at once, never behind the backfill
	}
	// Not connected, or the write just failed: keep it for the backfill.
	c.q.push(it)
}

// writeReport sends one Report frame with the age it has right now. On a
// write error it drops the connection and reports false.
func (c *Client) writeReport(ctx context.Context, now time.Time, it item) bool {
	age := max(now.Sub(it.at), 0)
	if err := c.write(ctx, frameReport(it.body, uint32(age/time.Millisecond))); err != nil {
		c.disconnect(now, statusNone, err)
		return false
	}
	c.sent++
	if c.o.OnReportSent != nil {
		c.o.OnReportSent(it.at)
	}
	return true
}

// flush sends buffered reports, oldest first, while the connection is ready.
// The first backfillBurst frames of a connection go out back-to-back; after
// that one frame is sent per backfillGap. Reports older than maxReportAge are
// dropped without being sent.
func (c *Client) flush(ctx context.Context, now time.Time) {
	c.nextFlush = time.Time{}
	for c.ready && c.q.len() > 0 {
		it := c.q.peek()
		if now.Sub(it.at) > maxReportAge {
			c.q.pop()
			continue
		}
		if c.burstLeft == 0 {
			if wait := c.lastBackfill.Add(backfillGap); now.Before(wait) {
				c.nextFlush = wait
				return
			}
		}
		if !c.writeReport(ctx, now, it) {
			return
		}
		c.q.pop()
		if c.burstLeft > 0 {
			c.burstLeft--
		}
		c.lastBackfill = now
	}
}

func (c *Client) write(ctx context.Context, frame []byte) error {
	if len(frame) > validate.MaxFrameBytes {
		c.log.Warn("dropping oversized frame", "bytes", len(frame))
		return nil
	}
	wctx, cancel := context.WithTimeout(ctx, writeTimeout)
	defer cancel()
	return c.conn.Write(wctx, websocket.MessageBinary, frame)
}

func (c *Client) send(ctx context.Context, m *ovpv1.AgentMessage) error {
	b, err := proto.Marshal(m)
	if err != nil {
		return err
	}
	return c.write(ctx, b)
}

// ---------- inventory ----------

type builder func(ctx context.Context) (*ovpv1.AgentMessage, error)

// sendAsync builds messages off the loop goroutine (inventory may touch the
// network) and posts them back, in order, for sending.
func (c *Client) sendAsync(ctx context.Context, builders ...builder) {
	gen := c.gen
	go func() {
		for _, build := range builders {
			m, err := build(ctx)
			if err != nil {
				c.log.Warn("inventory failed", "err", err)
				continue
			}
			if m == nil {
				continue
			}
			if !c.post(event{kind: evSend, gen: gen, out: m}) {
				return
			}
		}
	}()
}

func (c *Client) buildHardware(ctx context.Context) (*ovpv1.AgentMessage, error) {
	if c.o.Hardware == nil {
		return nil, nil
	}
	b, err := c.o.Hardware(ctx)
	if err != nil {
		return nil, err
	}
	if len(b) > maxHardwareBytes {
		return nil, fmt.Errorf("hardware inventory is %d bytes, limit %d", len(b), maxHardwareBytes)
	}
	return &ovpv1.AgentMessage{Body: &ovpv1.AgentMessage_Hardware{Hardware: &ovpv1.Hardware{Json: b}}}, nil
}

func (c *Client) buildNetInfo(ctx context.Context) (*ovpv1.AgentMessage, error) {
	if c.o.NetInfo == nil {
		return nil, nil
	}
	b, err := c.o.NetInfo(ctx)
	if err != nil {
		return nil, err
	}
	if len(b) > maxNetInfoBytes {
		return nil, fmt.Errorf("net info is %d bytes, limit %d", len(b), maxNetInfoBytes)
	}
	return &ovpv1.AgentMessage{Body: &ovpv1.AgentMessage_NetInfo{NetInfo: &ovpv1.NetInfo{Json: b}}}, nil
}

// ---------- connection ----------

func (c *Client) startDial(ctx context.Context) {
	c.gen++
	c.dialing = true
	gen, token := c.gen, c.token
	go func() {
		conn, code, err := c.dial(ctx, token)
		if !c.post(event{kind: evDial, gen: gen, conn: conn, code: code, err: err}) && conn != nil {
			conn.CloseNow()
		}
	}()
}

// dial performs the WebSocket handshake. The returned status code tells the
// caller how to treat a failure (statusNone: ordinary network error).
func (c *Client) dial(ctx context.Context, token string) (*websocket.Conn, websocket.StatusCode, error) {
	dctx, cancel := context.WithTimeout(ctx, dialTimeout)
	defer cancel()

	h := http.Header{}
	if token != "" {
		h.Set("Authorization", "Bearer "+token)
	} else {
		h.Set(ovpv1.HeaderEnroll, c.o.EnrollToken)
		h.Set(ovpv1.HeaderFingerprint, c.o.Fingerprint)
	}
	conn, resp, err := websocket.Dial(dctx, c.wsURL, &websocket.DialOptions{
		HTTPClient:   c.o.HTTPClient,
		HTTPHeader:   h,
		Subprotocols: []string{Subprotocol},
	})
	if err != nil {
		// A hub (or a proxy in front of it) may refuse the handshake with a
		// plain HTTP status instead of accepting and closing with a code.
		code := statusNone
		if resp != nil {
			switch resp.StatusCode {
			case http.StatusUnauthorized, http.StatusForbidden:
				code = CloseBadToken
			case http.StatusTooManyRequests:
				code = CloseRateLimited
			}
		}
		return nil, code, err
	}
	if conn.Subprotocol() != Subprotocol {
		conn.CloseNow()
		return nil, statusNone, fmt.Errorf("hub did not accept subprotocol %s", Subprotocol)
	}
	conn.SetReadLimit(validate.MaxFrameBytes)
	return conn, statusNone, nil
}

func (c *Client) readLoop(ctx context.Context, conn *websocket.Conn, gen uint64) {
	for {
		typ, data, err := conn.Read(ctx)
		if err != nil {
			c.post(event{kind: evReadError, gen: gen, err: err})
			return
		}
		if typ != websocket.MessageBinary {
			continue
		}
		m := &ovpv1.HubMessage{}
		if err := proto.Unmarshal(data, m); err != nil {
			c.post(event{kind: evReadError, gen: gen, err: fmt.Errorf("undecodable hub frame: %w", err)})
			return
		}
		if !c.post(event{kind: evMessage, gen: gen, hub: m}) {
			return
		}
	}
}

func (c *Client) handleEvent(ctx context.Context, now time.Time, ev event) {
	switch ev.kind {
	case evDial:
		c.dialing = false
		if ev.err != nil {
			c.afterFailure(now, ev.code, ev.err)
			return
		}
		c.conn = ev.conn
		c.ready = false
		if c.o.BuildHello != nil {
			if h := c.o.BuildHello(); h != nil {
				c.hello = proto.Clone(h).(*ovpv1.Hello)
				c.hello.Protocol = protocolVersion
			}
		}
		if err := c.send(ctx, &ovpv1.AgentMessage{Body: &ovpv1.AgentMessage_Hello{Hello: c.hello}}); err != nil {
			c.disconnect(now, statusNone, err)
			return
		}
		c.welcomeDue = now.Add(welcomeTimeout)
		c.nextPing = now.Add(c.pingEvery)
		go c.readLoop(ctx, ev.conn, ev.gen)

	case evMessage:
		if ev.gen == c.gen && c.conn != nil {
			c.handleHub(ctx, now, ev.hub)
		}

	case evReadError:
		if ev.gen == c.gen && c.conn != nil {
			c.disconnect(now, websocket.CloseStatus(ev.err), ev.err)
		}

	case evSend:
		if ev.gen == c.gen && c.ready {
			if err := c.send(ctx, ev.out); err != nil {
				c.disconnect(now, statusNone, err)
			}
		}

	case evResult:
		c.pendingResult = ev.out
		c.sendPendingResult(ctx, now)

	case evExtSend:
		c.handleExtSend(ctx, now, ev.out)
	}
}

func (c *Client) sendPendingResult(ctx context.Context, now time.Time) {
	if !c.ready || c.pendingResult == nil {
		return
	}
	if err := c.send(ctx, c.pendingResult); err != nil {
		c.disconnect(now, statusNone, err) // the result stays pending for the next connection
		return
	}
	c.pendingResult = nil
}

func (c *Client) handleHub(ctx context.Context, now time.Time, m *ovpv1.HubMessage) {
	if c.o.HandleHub != nil && c.o.HandleHub(m) {
		return
	}
	switch b := m.GetBody().(type) {
	case *ovpv1.HubMessage_Welcome:
		w := b.Welcome
		c.ready = true
		c.burstLeft = backfillBurst // the hub's token bucket is per connection and starts full
		c.welcomeDue = time.Time{}
		c.bo.reset()
		if t := w.GetIssuedToken(); t != "" {
			c.token = t
		}
		c.log.Info("connected to hub", "device_id", w.GetDeviceId(), "hub_version", w.GetHubVersion())
		if c.o.OnWelcome != nil {
			c.o.OnWelcome(w)
		}
		c.online.Store(true)
		if c.o.OnConnected != nil {
			c.o.OnConnected()
		}
		c.sendAsync(ctx, c.buildHardware, c.buildNetInfo)
		c.nextNetInfo = now.Add(netInfoInterval)
		c.sendPendingResult(ctx, now)

	case *ovpv1.HubMessage_Config:
		c.base = clampInterval(b.Config.GetIntervalSec())
		c.pullIn(now)
		if c.o.SetProbes != nil {
			c.o.SetProbes(b.Config.GetProbes())
		}

	case *ovpv1.HubMessage_SetRate:
		ttl := time.Duration(b.SetRate.GetTtlSec()) * time.Second
		if ttl <= 0 {
			return
		}
		c.boost = max(minInterval, time.Duration(b.SetRate.GetIntervalSec())*time.Second)
		c.boostEnd = now.Add(min(ttl, maxBoostTTL))
		c.pullIn(now)

	case *ovpv1.HubMessage_RefreshHardware:
		c.sendAsync(ctx, c.buildHardware)

	case *ovpv1.HubMessage_Upgrade:
		if c.o.OnUpgrade != nil {
			go c.o.OnUpgrade(b.Upgrade)
		}
	}
}

// disconnect drops the current connection and schedules a reconnect.
func (c *Client) disconnect(now time.Time, code websocket.StatusCode, err error) {
	if c.conn != nil {
		c.conn.CloseNow()
		c.conn = nil
	}
	c.afterFailure(now, code, err)
}

// afterFailure resets per-connection state and schedules the next dial.
func (c *Client) afterFailure(now time.Time, code websocket.StatusCode, err error) {
	c.ready = false
	c.online.Store(false)
	if c.o.OnDisconnected != nil {
		c.o.OnDisconnected()
	}
	if c.o.OnConnError != nil {
		c.o.OnConnError(err)
	}
	c.gen++
	c.nextFlush, c.nextNetInfo = time.Time{}, time.Time{}
	c.welcomeDue, c.nextPing, c.pongDue = time.Time{}, time.Time{}, time.Time{}

	wait := c.retryDelay(code)
	if c.fatal != nil {
		// Reconnecting is pointless; Run returns c.fatal without dialling again.
		c.nextDial = time.Time{}
		c.log.Error("hub connection closed for good", "close_code", int(code), "err", c.fatal)
		if c.hookDisconnect != nil {
			c.hookDisconnect(code)
		}
		return
	}
	c.nextDial = now.Add(wait)
	c.log.Warn("hub connection failed", "close_code", int(code), "err", err, "retry_in", wait)
	if c.hookDisconnect != nil {
		c.hookDisconnect(code)
	}
}

// retryDelay decides how long to wait before the next dial.
func (c *Client) retryDelay(code websocket.StatusCode) time.Duration {
	switch code {
	case CloseProtocol:
		c.fatal = ErrProtocolMismatch
		return 0
	case CloseBadToken:
		// The device may have been deleted on the hub. With an enrollment
		// token at hand, register again instead of retrying a dead token.
		if c.token != "" && c.o.EnrollToken != "" && c.o.Fingerprint != "" {
			c.log.Warn("device token rejected; falling back to the enrollment token")
			c.token = ""
		}
		return badTokenRetry
	case CloseReplaced, CloseRateLimited:
		return backoffMax
	default:
		return c.bo.next()
	}
}
