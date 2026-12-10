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

	maxAgeMS = 3_600_000 // reports older than one hour are dropped
)

type Options struct {
	Store          *store.Store
	Clock          clock.Clock
	ReportInterval time.Duration
	HubVersion     string
	OnReport       func(deviceID int64, tsMS int64, samples []*ovpv1.Sample)
	OnProbe        func(deviceID int64, r *ovpv1.ProbeResult)
	OnStatus       func(deviceID int64, online bool)
}

// Hub accepts agent connections and keeps the registry of live sessions.
type Hub struct {
	o   Options
	log *slog.Logger
	lim limits

	statusMu  sync.Mutex // held across a registry change and its OnStatus call
	mu        sync.Mutex
	sessions  map[int64]*session
	closed    bool
	onUpgrade func(deviceID int64, r *ovpv1.UpgradeResult)

	frameDone func() // test hook: called after each agent frame was handled
}

func New(o Options) *Hub {
	if o.Clock == nil {
		o.Clock = clock.Real()
	}
	if o.ReportInterval <= 0 {
		o.ReportInterval = 30 * time.Second
	}
	return &Hub{o: o, log: slog.Default(), lim: defaultLimits(), sessions: make(map[int64]*session)}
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
	case errors.Is(err, store.ErrNotFound), errors.Is(err, store.ErrEnrollExpired):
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
	cred, err := h.authenticate(r)
	if err != nil {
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
	if err != nil {
		conn.Close(websocket.StatusPolicyViolation, "valid hello expected")
		return
	}
	if hello.GetProtocol() > ovpv1.ProtocolVersion {
		conn.Close(ovpv1.CloseProtocol, "unsupported protocol version")
		return
	}

	deviceID, issued, tokenHash, err := h.resolveDevice(ctx, cred, hello)
	if err == nil {
		err = h.o.Store.UpdateDeviceHello(ctx, deviceID, hello, remoteIP(r))
	}
	switch {
	case err == nil:
	case errors.Is(err, store.ErrNotFound), errors.Is(err, store.ErrEnrollExpired), errors.Is(err, store.ErrEnrollExhausted):
		conn.Close(ovpv1.CloseBadToken, "invalid token")
		return
	default:
		h.log.Error("ingest: handshake failed", "err", err)
		conn.Close(websocket.StatusInternalError, "internal error")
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
	// any later Disconnect will find this one.
	if err := h.recheckToken(ctx, deviceID, tokenHash); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			conn.Close(ovpv1.CloseBadToken, "invalid token")
		} else {
			h.log.Error("ingest: credential lookup failed", "device", deviceID, "err", err)
			conn.Close(websocket.StatusInternalError, "internal error")
		}
		return
	}

	welcome := &ovpv1.Welcome{DeviceId: deviceID, IssuedToken: issued, HubVersion: h.o.HubVersion}
	if !s.send(&ovpv1.HubMessage{Body: &ovpv1.HubMessage_Welcome{Welcome: welcome}}) {
		return
	}
	if !h.sendConfig(s) {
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
	if err := validate.Hello(hello); err != nil {
		return nil, err
	}
	if hello.GetProtocol() == 0 {
		return nil, errors.New("protocol version missing")
	}
	return hello, nil
}

// resolveDevice maps the credential to a device id. For enroll-token auth it
// creates the device (or re-binds a known fingerprint) and returns the new
// device token to hand out in Welcome. tokenHash is the hash of the device
// token the session is bound to.
func (h *Hub) resolveDevice(ctx context.Context, cred credential, hello *ovpv1.Hello) (deviceID int64, issued, tokenHash string, err error) {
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
		EnrollHash: cred.enrollHash, Fingerprint: cred.fingerprint, Name: name, NewTokenHash: hash,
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

// sendConfig sends the base interval and the device's enabled probes. Calls
// for one session are serialized, so the Config sent last is built from the
// newest probe list and matches what knownProbe checks against.
func (h *Hub) sendConfig(s *session) bool {
	s.cfgMu.Lock()
	defer s.cfgMu.Unlock()
	probes, err := h.o.Store.ListProbes(s.ctx, s.deviceID)
	if err != nil {
		h.log.Error("ingest: cannot load probes", "device", s.deviceID, "err", err)
		return false
	}
	cfg := &ovpv1.Config{IntervalSec: uint32(h.o.ReportInterval / time.Second)}
	var ids []int64
	for _, p := range probes {
		if !p.Enabled || p.DeviceID != s.deviceID {
			continue
		}
		ids = append(ids, p.ID)
		cfg.Probes = append(cfg.Probes, &ovpv1.ProbeSpec{
			Id: p.ID, Kind: p.Kind, Target: p.Target,
			IntervalSec: uint32(p.IntervalSec), TimeoutSec: uint32(p.TimeoutSec),
			Expect: p.Expect, ExpectStatus: uint32(p.ExpectStatus),
		})
	}
	s.setProbes(ids)
	return s.send(&ovpv1.HubMessage{Body: &ovpv1.HubMessage_Config{Config: cfg}})
}

// Online reports whether the device has a live connection.
func (h *Hub) Online(deviceID int64) bool { return h.get(deviceID) != nil }

// PushConfig re-sends Config; call it after the device's probes changed.
func (h *Hub) PushConfig(deviceID int64) {
	if s := h.get(deviceID); s != nil {
		h.sendConfig(s)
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

// OnUpgradeResult registers the callback for UpgradeResult frames.
func (h *Hub) OnUpgradeResult(fn func(deviceID int64, r *ovpv1.UpgradeResult)) {
	h.mu.Lock()
	h.onUpgrade = fn
	h.mu.Unlock()
}

// Close shuts the hub down: every session is closed with 1001 (going away)
// and new connections are refused. It may be called more than once.
func (h *Hub) Close() {
	h.mu.Lock()
	h.closed = true
	list := make([]*session, 0, len(h.sessions))
	for _, s := range h.sessions {
		list = append(list, s)
	}
	h.mu.Unlock()
	var wg sync.WaitGroup
	for _, s := range list {
		wg.Add(1)
		go func() {
			defer wg.Done()
			s.conn.Close(websocket.StatusGoingAway, "hub shutting down")
		}()
	}
	wg.Wait()
}
