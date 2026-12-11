package ingest

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"google.golang.org/protobuf/proto"

	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/clock"
	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
)

// t0 is 2027-01-15T08:00:00Z.
const t0 = int64(1_800_000_000_000)

const ioTimeout = 10 * time.Second // upper bound for network waits, not a sleep

type statusEvent struct {
	id     int64
	online bool
}

type reportEvent struct {
	id, ts  int64
	samples []*ovpv1.Sample
}

type probeEvent struct {
	id int64
	r  *ovpv1.ProbeResult
}

type env struct {
	st      *store.Store
	clk     *clock.Fake
	hub     *Hub
	url     string
	status  chan statusEvent
	reports chan reportEvent
	probes  chan probeEvent
	frames  chan struct{}
}

func newEnv(t *testing.T) *env {
	t.Helper()
	clk := clock.NewFake(time.UnixMilli(t0))
	st, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "ovp.db"), clk)
	if err != nil {
		t.Fatal(err)
	}
	e := &env{
		st: st, clk: clk,
		status:  make(chan statusEvent, 64),
		reports: make(chan reportEvent, 1024),
		probes:  make(chan probeEvent, 1024),
		frames:  make(chan struct{}, 4096),
	}
	e.hub = New(Options{
		Store: st, Clock: clk, ReportInterval: 30 * time.Second, HubVersion: "0.1.0-test",
		OnReport: func(id, ts int64, s []*ovpv1.Sample) { e.reports <- reportEvent{id, ts, s} },
		OnProbe:  func(id int64, r *ovpv1.ProbeResult) { e.probes <- probeEvent{id, r} },
		OnStatus: func(id int64, online bool) { e.status <- statusEvent{id, online} },
	})
	e.hub.frameDone = func() { e.frames <- struct{}{} }
	srv := httptest.NewServer(e.hub)
	e.url = "ws" + strings.TrimPrefix(srv.URL, "http")
	t.Cleanup(func() {
		e.hub.Close()
		srv.Close()
		st.Close()
	})
	return e
}

func (e *env) exec(t *testing.T, q string, args ...any) {
	t.Helper()
	err := e.st.Write(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec(q, args...)
		return err
	})
	if err != nil {
		t.Fatalf("exec %q: %v", q, err)
	}
}

func (e *env) count(t *testing.T, q string, args ...any) int64 {
	t.Helper()
	var n int64
	if err := e.st.Reader().QueryRow(q, args...).Scan(&n); err != nil {
		t.Fatalf("query %q: %v", q, err)
	}
	return n
}

func (e *env) addDevice(t *testing.T, name string) (int64, string) {
	t.Helper()
	plain, hash := NewToken(PrefixDevice)
	id, err := e.st.CreateDevice(context.Background(), name, "", hash, "")
	if err != nil {
		t.Fatal(err)
	}
	return id, plain
}

// addEnrollToken inserts an enroll token; expiresAt may be nil.
func (e *env) addEnrollToken(t *testing.T, group string, maxUses int, expiresAt any) string {
	t.Helper()
	plain, hash := NewToken(PrefixEnroll)
	e.exec(t, `INSERT INTO enroll_tokens(name, token_hash, grp, expires_at, max_uses, created_at) VALUES('test', ?, ?, ?, ?, ?)`,
		hash, group, expiresAt, maxUses, t0)
	return plain
}

func (e *env) addProbe(t *testing.T, dev int64, name, kind string, enabled bool) int64 {
	t.Helper()
	e.exec(t, `INSERT INTO probes(device_id, name, kind, target, interval_sec, timeout_sec, expect, expect_status, enabled, created_at)
		VALUES(?, ?, ?, 'localhost:80', 30, 5, 'ok', 204, ?, ?)`, dev, name, kind, enabled, t0)
	return e.count(t, `SELECT id FROM probes WHERE name = ?`, name)
}

func bearer(token string) http.Header {
	h := http.Header{}
	h.Set("Authorization", "Bearer "+token)
	return h
}

func enrollHeader(token, fp string) http.Header {
	h := http.Header{}
	h.Set(ovpv1.HeaderEnroll, token)
	h.Set(ovpv1.HeaderFingerprint, fp)
	return h
}

func fingerprint(seed string) string {
	sum := sha256.Sum256([]byte(seed))
	return hex.EncodeToString(sum[:])
}

func helloMsg() *ovpv1.AgentMessage {
	return &ovpv1.AgentMessage{Body: &ovpv1.AgentMessage_Hello{Hello: &ovpv1.Hello{
		Protocol: 1, AgentVersion: "0.1.0", InstallType: "binary", Hostname: "web-1",
		Os: "linux", Arch: "amd64", Platform: "ubuntu 24.04", Kernel: "6.8.0",
	}}}
}

func (e *env) dialWith(t *testing.T, hdr http.Header, subprotocols []string) *websocket.Conn {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), ioTimeout)
	defer cancel()
	c, _, err := websocket.Dial(ctx, e.url, &websocket.DialOptions{HTTPHeader: hdr, Subprotocols: subprotocols})
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	t.Cleanup(func() { c.CloseNow() })
	return c
}

func (e *env) dial(t *testing.T, hdr http.Header) *websocket.Conn {
	t.Helper()
	return e.dialWith(t, hdr, []string{ovpv1.Subprotocol})
}

func send(t *testing.T, c *websocket.Conn, m *ovpv1.AgentMessage) {
	t.Helper()
	data, err := proto.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), ioTimeout)
	defer cancel()
	if err := c.Write(ctx, websocket.MessageBinary, data); err != nil {
		t.Fatalf("write: %v", err)
	}
}

func recv(t *testing.T, c *websocket.Conn) *ovpv1.HubMessage {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), ioTimeout)
	defer cancel()
	_, data, err := c.Read(ctx)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	var m ovpv1.HubMessage
	if err := proto.Unmarshal(data, &m); err != nil {
		t.Fatal(err)
	}
	return &m
}

// wantClose reads until the connection ends and checks the close code.
func wantClose(t *testing.T, c *websocket.Conn, code int) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), ioTimeout)
	defer cancel()
	for {
		_, _, err := c.Read(ctx)
		if err == nil {
			continue
		}
		if got := int(websocket.CloseStatus(err)); got != code {
			t.Fatalf("close status = %d (%v), want %d", got, err, code)
		}
		return
	}
}

// connect performs the full handshake and returns Welcome and the first Config.
func (e *env) connect(t *testing.T, hdr http.Header, hello *ovpv1.AgentMessage) (*websocket.Conn, *ovpv1.Welcome, *ovpv1.Config) {
	t.Helper()
	c := e.dial(t, hdr)
	send(t, c, hello)
	w := recv(t, c).GetWelcome()
	if w == nil {
		t.Fatal("first hub message must be Welcome")
	}
	cfg := recv(t, c).GetConfig()
	if cfg == nil {
		t.Fatal("second hub message must be Config")
	}
	return c, w, cfg
}

func (e *env) waitStatus(t *testing.T) statusEvent {
	t.Helper()
	select {
	case s := <-e.status:
		return s
	case <-time.After(ioTimeout):
		t.Fatal("no OnStatus callback")
		return statusEvent{}
	}
}

func (e *env) waitFrames(t *testing.T, n int) {
	t.Helper()
	for i := 0; i < n; i++ {
		select {
		case <-e.frames:
		case <-time.After(ioTimeout):
			t.Fatalf("hub handled only %d of %d frames", i, n)
		}
	}
}

func TestDeviceTokenHandshake(t *testing.T) {
	e := newEnv(t)
	id, tok := e.addDevice(t, "web-1")
	c, w, cfg := e.connect(t, bearer(tok), helloMsg())
	if w.GetDeviceId() != id || w.GetIssuedToken() != "" || w.GetHubVersion() != "0.1.0-test" {
		t.Fatalf("welcome = %+v", w)
	}
	if cfg.GetIntervalSec() != 30 || len(cfg.GetProbes()) != 0 {
		t.Fatalf("config = %+v", cfg)
	}
	if s := e.waitStatus(t); s != (statusEvent{id, true}) {
		t.Fatalf("status = %+v", s)
	}
	if !e.hub.Online(id) {
		t.Fatal("Online = false after the handshake")
	}
	d, err := e.st.GetDevice(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	if d.Hostname != "web-1" || d.AgentVersion != "0.1.0" || d.Platform != "ubuntu 24.04" || d.LastIP != "127.0.0.1" || d.LastSeen != t0 {
		t.Fatalf("device after hello = %+v", d)
	}

	c.Close(websocket.StatusNormalClosure, "")
	if s := e.waitStatus(t); s != (statusEvent{id, false}) {
		t.Fatalf("status = %+v", s)
	}
	if e.hub.Online(id) {
		t.Fatal("Online = true after disconnect")
	}
}

func TestInvalidCredentialsClose4003(t *testing.T) {
	e := newEnv(t)
	_, devTok := e.addDevice(t, "web-1")
	unknownDev, _ := NewToken(PrefixDevice)
	unknownEnr, _ := NewToken(PrefixEnroll)
	enr := e.addEnrollToken(t, "", 0, nil)
	expired := e.addEnrollToken(t, "", 0, t0-1)
	fp := fingerprint("m1")
	cases := map[string]http.Header{
		"no credentials":         {},
		"unknown device token":   bearer(unknownDev),
		"malformed device token": bearer("ovp_dev_short"),
		"wrong scheme":           {"Authorization": {devTok}},
		"unknown enroll token":   enrollHeader(unknownEnr, fp),
		"expired enroll token":   enrollHeader(expired, fp),
		"bad fingerprint":        enrollHeader(enr, "not-a-fingerprint"),
		"missing fingerprint":    {"X-Ovp-Enroll": {enr}},
		"device token as enroll": enrollHeader(devTok, fp),
		"enroll token as bearer": bearer(enr),
		// Authorization takes precedence: a bad bearer token does not fall
		// through to a valid enroll token in the same request.
		"bad bearer beside valid enroll": func() http.Header {
			h := enrollHeader(enr, fp)
			h.Set("Authorization", "Bearer "+unknownDev)
			return h
		}(),
	}
	for name, hdr := range cases {
		t.Run(name, func(t *testing.T) {
			wantClose(t, e.dial(t, hdr), ovpv1.CloseBadToken)
		})
	}
	if n := e.count(t, `SELECT COUNT(*) FROM devices`); n != 1 {
		t.Fatalf("devices = %d; rejected connections must not create devices", n)
	}
}

func TestSubprotocolAndHelloAreRequired(t *testing.T) {
	e := newEnv(t)
	_, tok := e.addDevice(t, "web-1")

	wantClose(t, e.dialWith(t, bearer(tok), nil), int(websocket.StatusPolicyViolation))

	c := e.dial(t, bearer(tok))
	send(t, c, &ovpv1.AgentMessage{Body: &ovpv1.AgentMessage_Report{Report: &ovpv1.Report{}}})
	wantClose(t, c, int(websocket.StatusPolicyViolation))

	c = e.dial(t, bearer(tok))
	h := helloMsg()
	h.GetHello().Protocol = 0
	send(t, c, h)
	wantClose(t, c, int(websocket.StatusPolicyViolation))

	c = e.dial(t, bearer(tok))
	h = helloMsg()
	h.GetHello().Protocol = 2
	send(t, c, h)
	wantClose(t, c, ovpv1.CloseProtocol)

	select {
	case s := <-e.status:
		t.Fatalf("no session was established, but OnStatus fired: %+v", s)
	default:
	}
}

func TestEnrollCreatesDeviceAndIssuesToken(t *testing.T) {
	e := newEnv(t)
	enr := e.addEnrollToken(t, "lab", 0, nil)
	fp := fingerprint("machine-1")
	h := helloMsg()
	h.GetHello().NameHint = "edge-box"

	c1, w1, _ := e.connect(t, enrollHeader(enr, strings.ToUpper(fp)), h)
	if !validToken(w1.GetIssuedToken(), PrefixDevice) {
		t.Fatalf("issued token %q", w1.GetIssuedToken())
	}
	d, err := e.st.GetDevice(context.Background(), w1.GetDeviceId())
	if err != nil {
		t.Fatal(err)
	}
	if d.Name != "edge-box" || d.Group != "lab" || d.Fingerprint != fp {
		t.Fatalf("enrolled device = %+v", d)
	}
	if n := e.count(t, `SELECT uses FROM enroll_tokens`); n != 1 {
		t.Fatalf("uses = %d, want 1", n)
	}
	if s := e.waitStatus(t); s != (statusEvent{d.ID, true}) {
		t.Fatalf("status = %+v", s)
	}

	// The agent stores the token and uses it from now on. The new
	// connection replaces the old one, which is closed with 4008.
	_, w2, _ := e.connect(t, bearer(w1.GetIssuedToken()), helloMsg())
	if w2.GetDeviceId() != d.ID || w2.GetIssuedToken() != "" {
		t.Fatalf("second welcome = %+v", w2)
	}
	wantClose(t, c1, ovpv1.CloseReplaced)
	select {
	case s := <-e.status:
		t.Fatalf("a replaced connection must not change the status, got %+v", s)
	default:
	}
	if !e.hub.Online(d.ID) {
		t.Fatal("device must stay online across the replacement")
	}
}

// The device name an agent suggests at enrolment, and its host name, are
// shown in the panel: bidi control characters are dropped.
func TestEnrollDropsBidiControlsFromNames(t *testing.T) {
	e := newEnv(t)
	enr := e.addEnrollToken(t, "", 0, nil)
	h := helloMsg()
	h.GetHello().NameHint = "edge\u202E-box"
	h.GetHello().Hostname = "\u2067host-1\u2069"
	h.GetHello().Platform = "Ubuntu\u202E 24.04"
	h.GetHello().Kernel = "6.8\u202A.0"
	h.GetHello().AgentVersion = "0.1\u2068.0"
	_, w, _ := e.connect(t, enrollHeader(enr, fingerprint("machine-bidi")), h)
	d, err := e.st.GetDevice(context.Background(), w.GetDeviceId())
	if err != nil {
		t.Fatal(err)
	}
	if d.Name != "edge-box" || d.Hostname != "host-1" {
		t.Fatalf("device name %q, hostname %q; want the bidi controls removed", d.Name, d.Hostname)
	}
	if d.Platform != "Ubuntu 24.04" || d.Kernel != "6.8.0" || d.AgentVersion != "0.1.0" {
		t.Fatalf("platform %q, kernel %q, agent version %q; want the bidi controls removed", d.Platform, d.Kernel, d.AgentVersion)
	}
}

func TestEnrollSameMachineKeepsDevice(t *testing.T) {
	e := newEnv(t)
	enr := e.addEnrollToken(t, "", 0, nil)
	fp := fingerprint("machine-1")

	c1, w1, _ := e.connect(t, enrollHeader(enr, fp), helloMsg())
	_, w2, _ := e.connect(t, enrollHeader(enr, fp), helloMsg())
	if w2.GetDeviceId() != w1.GetDeviceId() {
		t.Fatalf("same fingerprint produced devices %d and %d", w1.GetDeviceId(), w2.GetDeviceId())
	}
	if w2.GetIssuedToken() == "" || w2.GetIssuedToken() == w1.GetIssuedToken() {
		t.Fatal("re-enrolling must issue a fresh token")
	}
	wantClose(t, c1, ovpv1.CloseReplaced)
	wantClose(t, e.dial(t, bearer(w1.GetIssuedToken())), ovpv1.CloseBadToken)
	if n := e.count(t, `SELECT uses FROM enroll_tokens`); n != 2 {
		t.Fatalf("uses = %d, want 2 (a re-bind consumes a use)", n)
	}

	_, w3, _ := e.connect(t, enrollHeader(enr, fingerprint("machine-2")), helloMsg())
	if w3.GetDeviceId() == w1.GetDeviceId() {
		t.Fatal("a different machine must become a different device")
	}
	if n := e.count(t, `SELECT COUNT(*) FROM devices`); n != 2 {
		t.Fatalf("devices = %d, want 2", n)
	}
	d, _ := e.st.GetDevice(context.Background(), w3.GetDeviceId())
	if d.Name != "web-1" {
		t.Fatalf("without a name hint the hostname is used, got %q", d.Name)
	}
}

func TestEnrollMaxUses(t *testing.T) {
	e := newEnv(t)
	enr := e.addEnrollToken(t, "", 1, nil)
	e.connect(t, enrollHeader(enr, fingerprint("machine-1")), helloMsg())

	// The handshake already refuses an exhausted token.
	wantClose(t, e.dial(t, enrollHeader(enr, fingerprint("machine-2"))), ovpv1.CloseBadToken)
	if n := e.count(t, `SELECT COUNT(*) FROM devices`); n != 1 {
		t.Fatalf("devices = %d, want 1", n)
	}
}

// A known machine re-binds to its device only with an enroll token that is
// usable (not expired, not exhausted) and of the device's group; otherwise
// it gets the invalid-token close and its device token keeps working.
func TestRebindNeedsUsableTokenOfDeviceGroup(t *testing.T) {
	e := newEnv(t)
	lab := e.addEnrollToken(t, "lab", 2, nil)
	prod := e.addEnrollToken(t, "prod", 0, nil)
	fp := fingerprint("machine-1")
	_, w, _ := e.connect(t, enrollHeader(lab, fp), helloMsg())

	// Another group's token: refused after the Hello, when the device is known.
	c := e.dial(t, enrollHeader(prod, fp))
	send(t, c, helloMsg())
	wantClose(t, c, ovpv1.CloseBadToken)

	// The second use of the lab token re-binds; then it is exhausted, and
	// even the same machine is refused.
	_, w2, _ := e.connect(t, enrollHeader(lab, fp), helloMsg())
	if w2.GetDeviceId() != w.GetDeviceId() || w2.GetIssuedToken() == "" {
		t.Fatalf("re-bind = %+v; want device %d and a new token", w2, w.GetDeviceId())
	}
	wantClose(t, e.dial(t, enrollHeader(lab, fp)), ovpv1.CloseBadToken)

	// The refusals left the device token of the last re-bind working.
	e.connect(t, bearer(w2.GetIssuedToken()), helloMsg())
	if n := e.count(t, `SELECT COUNT(*) FROM devices`); n != 1 {
		t.Fatalf("devices = %d, want 1", n)
	}
	if n := e.count(t, `SELECT COUNT(*) FROM audit_log WHERE action = 'device.rebind'`); n != 1 {
		t.Fatalf("device.rebind entries = %d, want 1 (refusals are not audited)", n)
	}
}

func TestConfigCarriesEnabledProbesAndPushConfig(t *testing.T) {
	e := newEnv(t)
	id, tok := e.addDevice(t, "web-1")
	p1 := e.addProbe(t, id, "p1", "http", true)
	e.addProbe(t, id, "p2", "tcp", false)

	c, _, cfg := e.connect(t, bearer(tok), helloMsg())
	if len(cfg.GetProbes()) != 1 {
		t.Fatalf("config probes = %+v, want only the enabled one", cfg.GetProbes())
	}
	p := cfg.GetProbes()[0]
	if p.GetId() != p1 || p.GetKind() != "http" || p.GetTarget() != "localhost:80" || p.GetIntervalSec() != 30 ||
		p.GetTimeoutSec() != 5 || p.GetExpect() != "ok" || p.GetExpectStatus() != 204 {
		t.Fatalf("probe spec = %+v", p)
	}

	p3 := e.addProbe(t, id, "p3", "process", true)
	e.hub.PushConfig(id)
	cfg = recv(t, c).GetConfig()
	if cfg == nil || len(cfg.GetProbes()) != 2 || cfg.GetProbes()[1].GetId() != p3 {
		t.Fatalf("pushed config = %+v", cfg)
	}
	e.hub.PushConfig(999) // offline device: no-op
}

func TestControlMessages(t *testing.T) {
	e := newEnv(t)
	id, tok := e.addDevice(t, "web-1")
	c, _, _ := e.connect(t, bearer(tok), helloMsg())
	e.waitStatus(t)

	e.hub.Boost(id)
	if r := recv(t, c).GetSetRate(); r == nil || r.GetIntervalSec() != 1 || r.GetTtlSec() != 90 {
		t.Fatalf("Boost sent %+v", r)
	}
	if !e.hub.RefreshHardware(id) {
		t.Fatal("RefreshHardware = false for an online device")
	}
	if recv(t, c).GetRefreshHardware() == nil {
		t.Fatal("RefreshHardware frame missing")
	}
	up := &ovpv1.Upgrade{Version: "0.2.0", Url: "https://hub/dl/ovp-agent_0.2.0_linux_amd64.tar.gz", Sha256: "abc", Size: 5}
	if !e.hub.SendUpgrade(id, up) {
		t.Fatal("SendUpgrade = false for an online device")
	}
	if got := recv(t, c).GetUpgrade(); got == nil || got.GetVersion() != "0.2.0" || got.GetUrl() != up.Url || got.GetSha256() != "abc" || got.GetSize() != 5 {
		t.Fatalf("Upgrade frame = %+v", got)
	}

	e.hub.Boost(999)
	if e.hub.RefreshHardware(999) || e.hub.SendUpgrade(999, up) {
		t.Fatal("control messages to an offline device must report false")
	}

	e.hub.Disconnect(id, ovpv1.CloseBadToken)
	wantClose(t, c, ovpv1.CloseBadToken)
	if s := e.waitStatus(t); s != (statusEvent{id, false}) {
		t.Fatalf("status = %+v", s)
	}
}

func TestHubCloseDisconnectsAgents(t *testing.T) {
	e := newEnv(t)
	_, tok := e.addDevice(t, "web-1")
	c, _, _ := e.connect(t, bearer(tok), helloMsg())

	got := make(chan error, 1)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), ioTimeout)
		defer cancel()
		_, _, err := c.Read(ctx)
		got <- err
	}()
	e.hub.Close()
	if err := <-got; websocket.CloseStatus(err) != websocket.StatusGoingAway {
		t.Fatalf("agent saw %v, want close 1001", err)
	}
	// After Close new connections are turned away.
	c2 := e.dial(t, bearer(tok))
	send(t, c2, helloMsg())
	wantClose(t, c2, int(websocket.StatusGoingAway))
}

func TestConfigExcludesOtherDevicesProbes(t *testing.T) {
	e := newEnv(t)
	id, tok := e.addDevice(t, "web-1")
	other, _ := e.addDevice(t, "web-2")
	mine := e.addProbe(t, id, "mine", "tcp", true)
	e.addProbe(t, other, "theirs", "tcp", true)

	c, _, cfg := e.connect(t, bearer(tok), helloMsg())
	if len(cfg.GetProbes()) != 1 || cfg.GetProbes()[0].GetId() != mine {
		t.Fatalf("config probes = %+v, want only probe %d of this device", cfg.GetProbes(), mine)
	}
	e.hub.PushConfig(id)
	if cfg = recv(t, c).GetConfig(); len(cfg.GetProbes()) != 1 || cfg.GetProbes()[0].GetId() != mine {
		t.Fatalf("pushed config probes = %+v", cfg.GetProbes())
	}
}

func TestHeartbeatPings(t *testing.T) {
	e := newEnv(t)
	id, tok := e.addDevice(t, "web-1")
	pings := make(chan struct{}, 8)
	ctx, cancel := context.WithTimeout(context.Background(), ioTimeout)
	defer cancel()
	c, _, err := websocket.Dial(ctx, e.url, &websocket.DialOptions{
		HTTPHeader:   bearer(tok),
		Subprotocols: []string{ovpv1.Subprotocol},
		OnPingReceived: func(context.Context, []byte) bool {
			pings <- struct{}{}
			return true // answer with a pong
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer c.CloseNow()
	send(t, c, helloMsg())
	recv(t, c) // Welcome
	recv(t, c) // Config
	e.waitStatus(t)

	// Control frames are handled while the client reads.
	go func() {
		for {
			if _, _, err := c.Read(context.Background()); err != nil {
				return
			}
		}
	}()
	e.clk.BlockUntil(2) // the store's flush ticker and the session's ping ticker
	e.clk.Advance(ovpv1.PingInterval)
	select {
	case <-pings:
	case <-time.After(ioTimeout):
		t.Fatal("no ping after PingInterval")
	}
	if !e.hub.Online(id) {
		t.Fatal("a device answering pings must stay online")
	}
}

func TestNewerProtocolClose4001BeforeValidation(t *testing.T) {
	e := newEnv(t)
	_, tok := e.addDevice(t, "web-1")
	c := e.dial(t, bearer(tok))
	h := helloMsg()
	h.GetHello().Protocol = 2
	h.GetHello().InstallType = "flatpak" // not valid in protocol 1
	send(t, c, h)
	wantClose(t, c, ovpv1.CloseProtocol)
}

func TestTokenRevokedMidHandshake(t *testing.T) {
	e := newEnv(t)
	id, tok := e.addDevice(t, "web-1")
	c := e.dial(t, bearer(tok)) // the token is checked during the upgrade
	_, rotated := NewToken(PrefixDevice)
	e.exec(t, `UPDATE devices SET token_hash = ? WHERE id = ?`, rotated, id)
	send(t, c, helloMsg())
	wantClose(t, c, ovpv1.CloseBadToken)
	d, err := e.st.GetDevice(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	if d.Hostname != "" || d.LastIP != "" || d.LastSeen != 0 {
		t.Fatalf("a revoked connection must not record its hello: %+v", d)
	}
	// The session was registered before the re-check, so it went online
	// briefly; wait for it to be removed.
	for s := e.waitStatus(t); s.online; s = e.waitStatus(t) {
	}
	if e.hub.Online(id) {
		t.Fatal("Online = true for a revoked connection")
	}
}

func TestAuthorizationWinsOverEnroll(t *testing.T) {
	e := newEnv(t)
	id, tok := e.addDevice(t, "web-1")
	enr := e.addEnrollToken(t, "", 0, nil)
	hdr := enrollHeader(enr, fingerprint("machine-1"))
	hdr.Set("Authorization", "Bearer "+tok)
	_, w, _ := e.connect(t, hdr, helloMsg())
	if w.GetDeviceId() != id || w.GetIssuedToken() != "" {
		t.Fatalf("welcome = %+v, want device-token auth", w)
	}
	if n := e.count(t, `SELECT COUNT(*) FROM devices`); n != 1 {
		t.Fatalf("devices = %d, want 1", n)
	}
	if n := e.count(t, `SELECT uses FROM enroll_tokens`); n != 0 {
		t.Fatalf("uses = %d, want 0", n)
	}
}

func TestSimultaneousConnectionsOneSurvives(t *testing.T) {
	e := newEnv(t)
	id, tok := e.addDevice(t, "web-1")
	conns := []*websocket.Conn{e.dial(t, bearer(tok)), e.dial(t, bearer(tok))}
	type ended struct {
		i   int
		err error
	}
	done := make(chan ended, 2)
	msgs := []chan *ovpv1.HubMessage{make(chan *ovpv1.HubMessage, 16), make(chan *ovpv1.HubMessage, 16)}
	for i, c := range conns {
		go func() {
			for {
				_, data, err := c.Read(context.Background())
				if err != nil {
					done <- ended{i, err}
					return
				}
				var m ovpv1.HubMessage
				if proto.Unmarshal(data, &m) == nil {
					msgs[i] <- &m
				}
			}
		}()
	}
	// Both Hellos are in flight before either handshake completes.
	send(t, conns[0], helloMsg())
	send(t, conns[1], helloMsg())

	var loser ended
	select {
	case loser = <-done:
	case <-time.After(ioTimeout):
		t.Fatal("neither connection was replaced")
	}
	if got := websocket.CloseStatus(loser.err); got != ovpv1.CloseReplaced {
		t.Fatalf("connection %d ended with %v, want 4008", loser.i, loser.err)
	}
	winner := 1 - loser.i
	e.hub.Boost(id)
	for {
		select {
		case m := <-msgs[winner]:
			if m.GetSetRate() == nil {
				continue // Welcome and Config
			}
		case d := <-done:
			t.Fatalf("connection %d ended too: %v", d.i, d.err)
		case <-time.After(ioTimeout):
			t.Fatal("the surviving connection did not get the Boost")
		}
		break
	}
	if s := e.waitStatus(t); s != (statusEvent{id, true}) {
		t.Fatalf("status = %+v", s)
	}
	select {
	case s := <-e.status:
		t.Fatalf("one device, one online event; got another: %+v", s)
	case d := <-done:
		t.Fatalf("connection %d ended too: %v", d.i, d.err)
	default:
	}
}

func TestHubCloseWaitsForHandlers(t *testing.T) {
	e := newEnv(t)
	id, tok := e.addDevice(t, "web-1")
	c, _, _ := e.connect(t, bearer(tok), helloMsg())
	e.waitStatus(t)
	go func() { // answer the close handshake
		for {
			if _, _, err := c.Read(context.Background()); err != nil {
				return
			}
		}
	}()
	e.hub.Close()
	select {
	case s := <-e.status:
		if s != (statusEvent{id, false}) {
			t.Fatalf("status = %+v", s)
		}
	default:
		t.Fatal("Close returned before the session's offline status was reported")
	}
}

func TestPushConfigFailureCloses1011(t *testing.T) {
	e := newEnv(t)
	e.hub.log = slog.New(slog.DiscardHandler)
	id, tok := e.addDevice(t, "web-1")
	c, _, _ := e.connect(t, bearer(tok), helloMsg())
	e.st.Close() // probes can no longer be loaded
	e.hub.PushConfig(id)
	wantClose(t, c, int(websocket.StatusInternalError))
}
