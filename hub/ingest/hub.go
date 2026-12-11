package ingest

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"google.golang.org/protobuf/proto"

	"github.com/tsix2019/omniviewplus/hub/display"
	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/clock"
	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
	"github.com/tsix2019/omniviewplus/proto/validate"
)

const (
	// Network deadlines. These bound I/O waits and deliberately use real
	// time (as does ovpv1.PingTimeout); scheduling (ping interval, rate
	// limits, timestamps) uses the injected clock.
	helloTimeout = 10 * time.Second
	writeTimeout = 10 * time.Second
	// inventoryWriteTimeout bounds how long the read loop waits for an
	// inventory write, well under ovpv1.PingTimeout: pongs are only read
	// while the read loop runs.
	inventoryWriteTimeout = 5 * time.Second

	maxAgeMS = 3_600_000 // reports older than one hour are dropped

	maxProbeDetail = 256 // characters of ProbeResult.detail kept

	// configBudget is the largest encoded Config the hub sends. An agent
	// drops a connection whose frame exceeds validate.MaxFrameBytes, so an
	// oversized Config would make it reconnect and receive the same Config
	// again, forever. The margin covers the HubMessage envelope.
	configBudget = validate.MaxFrameBytes - 4<<10
)

// Options configures a Hub.
//
// The callbacks run on the goroutine that serves the device's connection,
// which is also the one reading its frames: while a callback runs, nothing
// else from that agent is read, not even the pong the ping loop waits for.
// A callback must therefore return quickly (well under ovpv1.PingTimeout;
// hand slow work to another goroutine) and must not call Hub.Close, which
// waits for these goroutines to finish.
type Options struct {
	Store          *store.Store
	Clock          clock.Clock
	ReportInterval time.Duration
	HubVersion     string
	// OnReport is called for every accepted Report with the hub time the
	// samples were stored at. See the callback rules above.
	OnReport func(deviceID int64, tsMS int64, samples []*ovpv1.Sample)
	// OnProbe is called for every accepted probe result, with CheckedAtMs
	// already converted to hub time. See the callback rules above.
	OnProbe func(deviceID int64, r *ovpv1.ProbeResult)
	// OnStatus is called when a device comes online or goes offline. Calls
	// are serialized across devices. See the callback rules above.
	OnStatus func(deviceID int64, online bool)
	// OnSnapshot is called once for every state snapshot (v0.2) that was
	// stored, with the stored updated_at. May be nil. See the callback rules
	// above.
	OnSnapshot func(deviceID int64, kind string, updatedAtMS int64)
}

// Hub accepts agent connections and keeps the registry of live sessions.
type Hub struct {
	o   Options
	log *slog.Logger
	lim limits

	statusMu  sync.Mutex // held across a registry change and its OnStatus call
	mu        sync.Mutex
	sessions  map[int64]*session
	conns     map[*websocket.Conn]struct{} // every upgraded connection, registered or not
	closed    bool
	onUpgrade func(deviceID int64, r *ovpv1.UpgradeResult)
	handlers  sync.WaitGroup // ServeHTTP calls admitted before Close

	frameDone  func()        // test hook: called after each agent frame was handled
	invTimeout time.Duration // inventoryWriteTimeout; tests shorten it

	p2 p2State // v0.2: snapshots and container logs
}

func New(o Options) *Hub {
	if o.Clock == nil {
		o.Clock = clock.Real()
	}
	if o.ReportInterval <= 0 {
		o.ReportInterval = 30 * time.Second
	}
	h := &Hub{
		o: o, log: slog.Default(), lim: defaultLimits(), invTimeout: inventoryWriteTimeout,
		sessions: make(map[int64]*session), conns: make(map[*websocket.Conn]struct{}),
	}
	h.initP2(o)
	return h
}

// errNewerProtocol means the agent speaks a protocol version newer than this hub.
var errNewerProtocol = errors.New("ingest: unsupported protocol version")

// logFailure logs an internal error unless ctx is done: then the client or
// the hub went away and the error is only a consequence of that.
func (h *Hub) logFailure(ctx context.Context, msg string, args ...any) {
	if ctx.Err() != nil {
		h.log.Debug(msg, args...)
		return
	}
	h.log.Error(msg, args...)
}

// credential is what the handshake headers proved.
type credential struct {
	ok          bool
	device      *store.Device // device-token auth
	tokenHash   string        // device-token auth: hash of the presented token
	enrollHash  string        // enroll-token auth
	fingerprint string
}

func (h *Hub) authenticate(r *http.Request) (credential, error) {
	ctx := r.Context()
	if auth := r.Header.Get("Authorization"); auth != "" {
		token, found := strings.CutPrefix(auth, "Bearer ")
		if !found || !validToken(token, PrefixDevice) {
			return credential{}, nil
		}
		hash := HashToken(token)
		d, err := h.o.Store.DeviceByTokenHash(ctx, hash)
		if errors.Is(err, store.ErrNotFound) {
			return credential{}, nil
		}
		if err != nil {
			return credential{}, err
		}
		return credential{ok: true, device: d, tokenHash: hash}, nil
	}
	enroll := r.Header.Get(ovpv1.HeaderEnroll)
	fp := strings.ToLower(r.Header.Get(ovpv1.HeaderFingerprint))
	if !validToken(enroll, PrefixEnroll) || !validFingerprint(fp) {
		return credential{}, nil
	}
	hash := HashToken(enroll)
	err := h.o.Store.EnrollTokenUsable(ctx, hash)
	switch {
	case err == nil:
		return credential{ok: true, enrollHash: hash, fingerprint: fp}, nil
	case errors.Is(err, store.ErrNotFound), errors.Is(err, store.ErrEnrollExpired), errors.Is(err, store.ErrEnrollExhausted):
		return credential{}, nil
	default:
		return credential{}, err
	}
}

func remoteIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// ServeHTTP handles GET /ws/agent.
func (h *Hub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !h.admit() {
		h.refuse(w, r)
		return
	}
	defer h.handlers.Done() // runs last, after unregister and its OnStatus

	cred, err := h.authenticate(r)
	if err != nil {
		if r.Context().Err() != nil {
			return // the client is gone; nobody to answer
		}
		h.log.Error("ingest: credential lookup failed", "err", err)
		http.Error(w, "temporarily unavailable", http.StatusServiceUnavailable)
		return
	}
	// The upgrade happens even for bad credentials: only a WebSocket close
	// frame can carry the 4003 code the agent acts on.
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{Subprotocols: []string{ovpv1.Subprotocol}})
	if err != nil {
		return // Accept has already written the HTTP error
	}
	defer conn.CloseNow()
	conn.SetReadLimit(validate.MaxFrameBytes)
	if !h.track(conn) {
		conn.Close(websocket.StatusGoingAway, "hub shutting down")
		return
	}
	defer h.untrack(conn)
	if conn.Subprotocol() != ovpv1.Subprotocol {
		conn.Close(websocket.StatusPolicyViolation, "subprotocol ovp.v1 required")
		return
	}
	if !cred.ok {
		conn.Close(ovpv1.CloseBadToken, "invalid token")
		return
	}
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()

	hello, err := readHello(ctx, conn)
	if errors.Is(err, errNewerProtocol) {
		conn.Close(ovpv1.CloseProtocol, "unsupported protocol version")
		return
	}
	if err != nil {
		conn.Close(websocket.StatusPolicyViolation, "valid hello expected")
		return
	}

	deviceID, issued, tokenHash, err := h.resolveDevice(ctx, cred, hello, remoteIP(r))
	if err != nil {
		h.closeHandshake(ctx, conn, "ingest: enrollment failed", err)
		return
	}

	s := &session{hub: h, deviceID: deviceID, conn: conn, ctx: ctx, lim: newLimiter(h.lim, h.o.Clock.Now())}
	if !h.register(s) {
		conn.Close(websocket.StatusGoingAway, "hub shutting down")
		return
	}
	defer h.unregister(s)

	// The token was checked before the session became visible. If it was
	// rotated or the device deleted in between, the Disconnect issued for
	// that change found no session to close, so check once more now that
	// any later Disconnect will find this one. Only then is the Hello
	// recorded, so a revoked connection leaves no trace on the device.
	err = h.recheckToken(ctx, deviceID, tokenHash)
	if err == nil {
		err = h.o.Store.UpdateDeviceHello(ctx, deviceID, hello, remoteIP(r))
	}
	if err != nil {
		h.closeHandshake(ctx, conn, "ingest: handshake failed", err, "device", deviceID)
		return
	}
	// v0.2: end the log streams of the previous connection before Welcome.
	h.onHelloP2(deviceID)

	welcome := &ovpv1.Welcome{DeviceId: deviceID, IssuedToken: issued, HubVersion: h.o.HubVersion}
	if !s.send(&ovpv1.HubMessage{Body: &ovpv1.HubMessage_Welcome{Welcome: welcome}}) {
		return
	}
	if !h.sendConfig(s) {
		conn.Close(websocket.StatusInternalError, "internal error")
		return
	}
	pingDone := make(chan struct{})
	go func() {
		defer close(pingDone)
		s.pingLoop()
	}()
	s.readLoop()
	cancel()
	<-pingDone
}

// closeHandshake ends a handshake that failed with err: credential problems
// close with 4003, anything else is an internal error (1011). A re-bind
// refused for the token's group gets the same 4003 as an unknown token, so
// the answer does not tell whether the fingerprint is known.
func (h *Hub) closeHandshake(ctx context.Context, conn *websocket.Conn, msg string, err error, args ...any) {
	if errors.Is(err, store.ErrNotFound) || errors.Is(err, store.ErrEnrollExpired) || errors.Is(err, store.ErrEnrollExhausted) ||
		errors.Is(err, store.ErrEnrollWrongGroup) {
		conn.Close(ovpv1.CloseBadToken, "invalid token")
		return
	}
	h.logFailure(ctx, msg, append(args, "err", err)...)
	conn.Close(websocket.StatusInternalError, "internal error")
}

// admit counts a request as in flight unless the hub is closed.
func (h *Hub) admit() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return false
	}
	h.handlers.Add(1)
	return true
}

// refuse answers a request that arrived after Close: the agent gets 1001
// (going away) and reconnects later.
func (h *Hub) refuse(w http.ResponseWriter, r *http.Request) {
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{Subprotocols: []string{ovpv1.Subprotocol}})
	if err != nil {
		return
	}
	defer conn.CloseNow()
	conn.Close(websocket.StatusGoingAway, "hub shutting down")
}

// track records an upgraded connection so that Close can shut it down. It
// returns false once the hub is closed.
func (h *Hub) track(c *websocket.Conn) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return false
	}
	h.conns[c] = struct{}{}
	return true
}

func (h *Hub) untrack(c *websocket.Conn) {
	h.mu.Lock()
	delete(h.conns, c)
	h.mu.Unlock()
}

// recheckToken returns store.ErrNotFound unless tokenHash still belongs to
// the device.
func (h *Hub) recheckToken(ctx context.Context, deviceID int64, tokenHash string) error {
	d, err := h.o.Store.DeviceByTokenHash(ctx, tokenHash)
	if err != nil {
		return err
	}
	if d.ID != deviceID {
		return store.ErrNotFound
	}
	return nil
}

// readHello reads and validates the first frame.
func readHello(ctx context.Context, conn *websocket.Conn) (*ovpv1.Hello, error) {
	rctx, cancel := context.WithTimeout(ctx, helloTimeout)
	defer cancel()
	typ, data, err := conn.Read(rctx)
	if err != nil {
		return nil, err
	}
	if typ != websocket.MessageBinary {
		return nil, errors.New("binary frame expected")
	}
	var m ovpv1.AgentMessage
	if err := proto.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	hello := m.GetHello()
	if hello == nil {
		return nil, errors.New("first frame must be hello")
	}
	// Checked before validation: a newer agent's Hello need not pass the v1
	// rules, and it must get 4001 (stop reconnecting) rather than 1008.
	if hello.GetProtocol() > ovpv1.ProtocolVersion {
		return nil, errNewerProtocol
	}
	if err := validate.Hello(hello); err != nil {
		return nil, err
	}
	if hello.GetProtocol() == 0 {
		return nil, errors.New("protocol version missing")
	}
	// These are shown in the panel (the host name and the name hint become
	// the device's displayed name and host name): drop bidi controls, which
	// validate keeps.
	hello.Hostname = display.StripBidi(hello.Hostname)
	hello.NameHint = display.StripBidi(hello.NameHint)
	hello.Os = display.StripBidi(hello.Os)
	hello.Platform = display.StripBidi(hello.Platform)
	hello.Kernel = display.StripBidi(hello.Kernel)
	hello.AgentVersion = display.StripBidi(hello.AgentVersion)
	return hello, nil
}

// resolveDevice maps the credential to a device id. For enroll-token auth it
// creates the device (or re-binds a known fingerprint, which needs a usable
// token of the device's group; see store.EnrollDevice) and returns the new
// device token to hand out in Welcome. tokenHash is the hash of the device
// token the session is bound to. ip is the agent's address, recorded in the
// enrolment audit entry.
func (h *Hub) resolveDevice(ctx context.Context, cred credential, hello *ovpv1.Hello, ip string) (deviceID int64, issued, tokenHash string, err error) {
	if cred.device != nil {
		return cred.device.ID, "", cred.tokenHash, nil
	}
	plain, hash := NewToken(PrefixDevice)
	name := hello.GetNameHint()
	if name == "" {
		name = hello.GetHostname()
	}
	if name == "" {
		name = "device-" + cred.fingerprint[:8]
	}
	res, err := h.o.Store.EnrollDevice(ctx, store.EnrollParams{
		EnrollHash: cred.enrollHash, Fingerprint: cred.fingerprint, Name: name, NewTokenHash: hash, IP: ip,
	})
	if err != nil {
		return 0, "", "", err
	}
	return res.DeviceID, plain, hash, nil
}

// register makes s the session of its device. A previous session is closed
// with 4008 and no status change is reported.
func (h *Hub) register(s *session) bool {
	h.statusMu.Lock()
	defer h.statusMu.Unlock()
	h.mu.Lock()
	if h.closed {
		h.mu.Unlock()
		return false
	}
	old := h.sessions[s.deviceID]
	h.sessions[s.deviceID] = s
	h.mu.Unlock()
	if old != nil {
		old.close(ovpv1.CloseReplaced, "replaced by a new connection")
	} else if h.o.OnStatus != nil {
		h.o.OnStatus(s.deviceID, true)
	}
	return true
}

func (h *Hub) unregister(s *session) {
	h.statusMu.Lock()
	defer h.statusMu.Unlock()
	h.mu.Lock()
	current := h.sessions[s.deviceID] == s
	if current {
		delete(h.sessions, s.deviceID)
	}
	h.mu.Unlock()
	if current && h.o.OnStatus != nil {
		h.o.OnStatus(s.deviceID, false)
	}
}

func (h *Hub) get(deviceID int64) *session {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.sessions[deviceID]
}

// sendConfig sends the base interval and those enabled probes of the device
// that the agent can run, by the capabilities it declared in Hello. Calls
// for one session are serialized, so the Config sent last is built from the
// newest probe list and matches what knownProbe checks against.
func (h *Hub) sendConfig(s *session) bool {
	s.cfgMu.Lock()
	defer s.cfgMu.Unlock()
	probes, err := h.o.Store.ListProbes(s.ctx, s.deviceID)
	if err != nil {
		h.logFailure(s.ctx, "ingest: cannot load probes", "device", s.deviceID, "err", err)
		return false
	}
	caps, err := h.o.Store.DeviceCapabilities(s.ctx, s.deviceID)
	if errors.Is(err, store.ErrNotFound) {
		// Deleted while connected: no probes and no capabilities; the
		// agent gets an empty Config, as in phase 1.
		caps, err = nil, nil
	}
	if err != nil {
		h.logFailure(s.ctx, "ingest: cannot load capabilities", "device", s.deviceID, "err", err)
		return false
	}
	// ListProbes filters by device already; the guard keeps a probe of
	// another device out of this agent's Config whatever the query does.
	own := probes[:0]
	for _, p := range probes {
		if p.DeviceID == s.deviceID {
			own = append(own, p)
		}
	}
	cfg := &ovpv1.Config{IntervalSec: uint32(h.o.ReportInterval / time.Second)}
	cfg.Probes = SpecsForDevice(own, caps)
	if dropped := fitConfig(cfg, configBudget); len(dropped) > 0 {
		h.log.Warn("ingest: probes left out of the Config, it would not fit in one frame",
			"device", s.deviceID, "probes", dropped)
	}
	ids := make([]int64, 0, len(cfg.Probes))
	for _, p := range cfg.Probes {
		ids = append(ids, p.GetId())
	}
	s.setProbes(ids)
	return s.send(&ovpv1.HubMessage{Body: &ovpv1.HubMessage_Config{Config: cfg}})
}

// fitConfig removes probes from cfg until its encoded size is at most
// budget bytes, keeping the order of the probes that fit, and returns the ids
// of the removed ones.
func fitConfig(cfg *ovpv1.Config, budget int) (dropped []int64) {
	size := proto.Size(&ovpv1.Config{IntervalSec: cfg.GetIntervalSec()})
	kept := cfg.Probes[:0]
	for _, p := range cfg.Probes {
		// The size of a one-probe Config is exactly what the probe adds:
		// its field tag, length prefix and message.
		n := proto.Size(&ovpv1.Config{Probes: []*ovpv1.ProbeSpec{p}})
		if size+n > budget {
			dropped = append(dropped, p.GetId())
			continue
		}
		size += n
		kept = append(kept, p)
	}
	clear(cfg.Probes[len(kept):])
	cfg.Probes = kept
	return dropped
}

// Online reports whether the device has a live connection.
func (h *Hub) Online(deviceID int64) bool { return h.get(deviceID) != nil }

// PushConfig re-sends Config; call it after the device's probes changed. If
// the Config cannot be sent the connection is closed with 1011, so the agent
// reconnects and receives a fresh one instead of keeping a stale probe list.
func (h *Hub) PushConfig(deviceID int64) {
	if s := h.get(deviceID); s != nil && !h.sendConfig(s) && s.ctx.Err() == nil {
		s.close(int(websocket.StatusInternalError), "internal error")
	}
}

// Boost asks the agent to report every second for the next 90 seconds.
func (h *Hub) Boost(deviceID int64) {
	if s := h.get(deviceID); s != nil {
		s.send(&ovpv1.HubMessage{Body: &ovpv1.HubMessage_SetRate{SetRate: &ovpv1.SetRate{IntervalSec: 1, TtlSec: 90}}})
	}
}

// RefreshHardware asks the agent to send its hardware inventory again.
func (h *Hub) RefreshHardware(deviceID int64) bool {
	s := h.get(deviceID)
	return s != nil && s.send(&ovpv1.HubMessage{Body: &ovpv1.HubMessage_RefreshHardware{RefreshHardware: &ovpv1.RefreshHardware{}}})
}

// SendUpgrade tells the agent to upgrade itself.
func (h *Hub) SendUpgrade(deviceID int64, u *ovpv1.Upgrade) bool {
	s := h.get(deviceID)
	return s != nil && s.send(&ovpv1.HubMessage{Body: &ovpv1.HubMessage_Upgrade{Upgrade: u}})
}

// Disconnect closes the device's connection with the given close code, for
// example ovpv1.CloseBadToken after its token was rotated or the device deleted.
func (h *Hub) Disconnect(deviceID int64, code int) {
	if s := h.get(deviceID); s != nil {
		s.close(code, "disconnected by hub")
	}
}

// OnUpgradeResult registers the callback for UpgradeResult frames. Version
// and Error are cleaned before the call. The callback follows the same rules
// as the Options callbacks: it runs on the connection's read goroutine, must
// return quickly (well under ovpv1.PingTimeout) and must not call Close.
func (h *Hub) OnUpgradeResult(fn func(deviceID int64, r *ovpv1.UpgradeResult)) {
	h.mu.Lock()
	h.onUpgrade = fn
	h.mu.Unlock()
}

// Close shuts the hub down: every connection, registered or still in its
// handshake, is closed with 1001 (going away), every log stream ends and
// new connections and log streams are refused. Close returns after the
// handlers it admitted have finished, so their final OnStatus calls have
// been made. It may be called more than once, but not from an Options
// callback.
func (h *Hub) Close() {
	h.mu.Lock()
	h.closed = true
	list := make([]*websocket.Conn, 0, len(h.conns))
	for c := range h.conns {
		list = append(list, c)
	}
	h.mu.Unlock()
	// v0.2: end the open log streams, so their watchers stop now instead of
	// at the time limit, and refuse new ones.
	h.p2.logs.shutdown("hub shutting down")
	var wg sync.WaitGroup
	for _, c := range list {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c.Close(websocket.StatusGoingAway, "hub shutting down")
		}()
	}
	wg.Wait()
	h.handlers.Wait()
}
