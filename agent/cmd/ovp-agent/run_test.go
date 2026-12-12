package main

import (
	"context"
	"crypto/ed25519"
	"encoding/pem"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"google.golang.org/protobuf/proto"

	"github.com/tsix2019/omniviewplus/agent/config"
	"github.com/tsix2019/omniviewplus/agent/state"
	"github.com/tsix2019/omniviewplus/internal/clock"
	"github.com/tsix2019/omniviewplus/internal/ghrelease/ghreleasetest"
	"github.com/tsix2019/omniviewplus/internal/selfupdate"
	"github.com/tsix2019/omniviewplus/proto/capability"
	"github.com/tsix2019/omniviewplus/proto/meta"
	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
)

// miniHub accepts one agent, welcomes it with device 42 and the given issued
// token, and forwards what it receives.
type miniHub struct {
	srv     *httptest.Server
	headers chan http.Header
	hellos  chan *ovpv1.Hello
	reports chan *ovpv1.Report
	results chan *ovpv1.UpgradeResult
	chunks  chan *ovpv1.LogChunk
	toAgent chan *ovpv1.HubMessage // written to the agent after Welcome
}

func newMiniHub(t *testing.T, issued string) *miniHub {
	h := &miniHub{
		headers: make(chan http.Header, 4),
		hellos:  make(chan *ovpv1.Hello, 4),
		reports: make(chan *ovpv1.Report, 64),
		results: make(chan *ovpv1.UpgradeResult, 4),
		chunks:  make(chan *ovpv1.LogChunk, 16),
		toAgent: make(chan *ovpv1.HubMessage, 4),
	}
	h.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ws, err := websocket.Accept(w, r, &websocket.AcceptOptions{Subprotocols: []string{"ovp.v1"}})
		if err != nil {
			return
		}
		defer ws.CloseNow()
		h.headers <- r.Header.Clone()
		for {
			_, data, err := ws.Read(context.Background())
			if err != nil {
				return
			}
			m := &ovpv1.AgentMessage{}
			if err := proto.Unmarshal(data, m); err != nil {
				t.Errorf("hub: undecodable frame: %v", err)
				return
			}
			switch b := m.GetBody().(type) {
			case *ovpv1.AgentMessage_Hello:
				h.hellos <- b.Hello
				welcome, _ := proto.Marshal(&ovpv1.HubMessage{Body: &ovpv1.HubMessage_Welcome{Welcome: &ovpv1.Welcome{
					DeviceId: 42, IssuedToken: issued, HubVersion: "0.1.0",
				}}})
				ws.Write(context.Background(), websocket.MessageBinary, welcome)
				go func() {
					for m := range h.toAgent {
						b, _ := proto.Marshal(m)
						if ws.Write(context.Background(), websocket.MessageBinary, b) != nil {
							return
						}
					}
				}()
			case *ovpv1.AgentMessage_Report:
				h.reports <- b.Report
			case *ovpv1.AgentMessage_UpgradeResult:
				h.results <- b.UpgradeResult
			case *ovpv1.AgentMessage_LogChunk:
				h.chunks <- b.LogChunk
			}
		}
	}))
	t.Cleanup(h.srv.Close)
	return h
}

func wait[T any](t *testing.T, ch <-chan T, what string) T {
	t.Helper()
	select {
	case v := <-ch:
		return v
	case <-time.After(30 * time.Second):
		t.Fatalf("timed out waiting for %s", what)
	}
	var zero T
	return zero
}

func TestServeEnrollsReportsAndSavesState(t *testing.T) {
	resetDeep(t)
	_, errOut := capture(t)
	t.Setenv("OVP_INSTALL_TYPE", "") // the default install type is "binary"
	hub := newMiniHub(t, "ovp_dev_issued")
	dir := t.TempDir()
	cfg := &config.Config{
		Hub: hub.srv.URL, EnrollToken: "ovp_enr_test", Name: "test box",
		StateDir: dir, Collectors: "all", ProbeAllow: "local",
		UpdateCheck: true, LogLevel: "warn",
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan int, 1)
	go func() {
		done <- serve(ctx, cfg, clock.Real(), func(code int) { t.Errorf("unexpected exit(%d)", code) })
	}()

	hdr := wait(t, hub.headers, "the agent connection")
	if hdr.Get("X-OVP-Enroll") != "ovp_enr_test" || len(hdr.Get("X-OVP-Fingerprint")) != 64 {
		t.Errorf("enrollment headers = %v", hdr)
	}
	hello := wait(t, hub.hellos, "Hello")
	if hello.Protocol != 1 || hello.AgentVersion != meta.Version || hello.InstallType != "binary" ||
		hello.Os != runtime.GOOS || hello.Arch != runtime.GOARCH || hello.NameHint != "test box" || hello.Hostname == "" {
		t.Errorf("Hello = %v", hello)
	}
	// The probe kinds every agent can run are declared (Task 8, S2).
	for _, c := range []string{capability.ProbeDNS, capability.ProbeTLS, capability.ProbeMultistep, capability.ProbeHTTPJSON} {
		if !capability.Has(hello.GetCapabilities(), c) {
			t.Errorf("Hello.Capabilities = %v, missing %s", hello.GetCapabilities(), c)
		}
	}
	report := wait(t, hub.reports, "the first Report")
	found := false
	for _, s := range report.Samples {
		found = found || s.Metric == "mem.total"
	}
	if !found {
		t.Errorf("the first report has no mem.total sample: %v", report.Samples)
	}

	// The issued token was persisted before the first report went out.
	st, err := state.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if st.DeviceID != 42 || st.TokenFor(hub.srv.URL) != "ovp_dev_issued" {
		t.Errorf("state = %+v", st)
	}

	cancel()
	if code := wait(t, done, "serve to return"); code != 0 {
		t.Errorf("exit code %d, stderr:\n%s", code, errOut)
	}
}

// The v0.2 extension is wired into the connection loop: a LogRequest is
// consumed and answered with a LogChunk (an EOF here: the stream either is
// refused or names a container that does not exist).
func TestServeAnswersLogRequests(t *testing.T) {
	resetDeep(t)
	_, errOut := capture(t)
	hub := newMiniHub(t, "ovp_dev_issued")
	cfg := &config.Config{
		Hub: hub.srv.URL, EnrollToken: "ovp_enr_test", StateDir: t.TempDir(), Collectors: "all",
		ProbeAllow: "local", LogLevel: "warn", ContainerLogs: true,
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan int, 1)
	go func() { done <- serve(ctx, cfg, clock.Real(), func(int) {}) }()

	wait(t, hub.hellos, "Hello")
	wait(t, hub.reports, "the first Report") // the agent has been welcomed
	hub.toAgent <- &ovpv1.HubMessage{Body: &ovpv1.HubMessage_LogRequest{
		LogRequest: &ovpv1.LogRequest{StreamId: 7, Source: "container", Name: "ovp-test-no-such-container", Tail: 10},
	}}
	for {
		c := wait(t, hub.chunks, "a LogChunk for stream 7")
		if c.GetStreamId() == 7 && c.GetEof() {
			break
		}
	}
	cancel()
	if code := wait(t, done, "serve to return"); code != 0 {
		t.Errorf("exit code %d, stderr:\n%s", code, errOut)
	}
}

func TestServePrefersTheSavedToken(t *testing.T) {
	resetDeep(t)
	capture(t)
	hub := newMiniHub(t, "ovp_dev_issued")
	dir := t.TempDir()
	if err := state.Save(dir, &state.State{DeviceID: 42, Token: "ovp_dev_saved", Hub: hub.srv.URL}); err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{
		Hub: hub.srv.URL, EnrollToken: "ovp_enr_test",
		StateDir: dir, Collectors: "all", ProbeAllow: "local", LogLevel: "warn",
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan int, 1)
	go func() { done <- serve(ctx, cfg, clock.Real(), func(int) {}) }()

	hdr := wait(t, hub.headers, "the agent connection")
	if hdr.Get("Authorization") != "Bearer ovp_dev_saved" || hdr.Get("X-OVP-Enroll") != "" {
		t.Errorf("headers = %v, want the token from the state file", hdr)
	}
	cancel()
	wait(t, done, "serve to return")
}

func TestServeNeedsATokenSource(t *testing.T) {
	resetDeep(t)
	_, errOut := capture(t)
	cfg := &config.Config{
		Hub: "https://mon.example.com", StateDir: t.TempDir(),
		Collectors: "all", ProbeAllow: "local", LogLevel: "warn",
	}
	if code := serve(context.Background(), cfg, clock.Real(), func(int) {}); code != 2 {
		t.Errorf("exit code %d, want 2", code)
	}
	for _, want := range []string{"OVP_TOKEN", "OVP_TOKEN_FILE", "OVP_ENROLL_TOKEN"} {
		if !strings.Contains(errOut.String(), want) {
			t.Errorf("the error should mention %s: %q", want, errOut)
		}
	}
}

func TestServeRejectsBadProbeAllowlist(t *testing.T) {
	resetDeep(t)
	_, errOut := capture(t)
	cfg := &config.Config{
		Hub: "https://mon.example.com", Token: "ovp_dev_x", StateDir: t.TempDir(),
		Collectors: "all", ProbeAllow: "10.0.0.0/99", LogLevel: "warn",
	}
	if code := serve(context.Background(), cfg, clock.Real(), func(int) {}); code != 2 {
		t.Errorf("exit code %d, want 2; stderr: %s", code, errOut)
	}
}

func TestRunIsTheDefaultCommand(t *testing.T) {
	_, errOut := capture(t)
	// No hub configured: both spellings must reach "run" and fail validation the same way.
	t.Setenv("OVP_HUB", "")
	missing := t.TempDir() + "/none.yaml"
	a := dispatch([]string{"--config", missing})
	first := errOut.String()
	errOut.Reset()
	b := dispatch([]string{"run", "--config", missing})
	if a != 2 || b != 2 || first == "" || first != errOut.String() {
		t.Errorf("codes %d/%d, outputs %q / %q", a, b, first, errOut)
	}
}

// fakeRollBack makes rollBackFailedStart report rolled; it records the
// helper spools it was asked with.
func fakeRollBack(t *testing.T, rolled bool) *[]string {
	t.Helper()
	var spools []string
	orig := rollBackFailedStart
	rollBackFailedStart = func(_ context.Context, helper string, _ *slog.Logger) bool {
		spools = append(spools, helper)
		return rolled
	}
	t.Cleanup(func() { rollBackFailedStart = orig })
	return &spools
}

// R5: an agent pushed to a version that refuses its configuration (a hub
// address with user info since 0.5.0) puts the previous binary back and
// exits with ExitRolledBack instead of exiting 2 for the service manager
// to restart it in a loop.
func TestRunRollsBackAFreshUpgradeThatRefusesTheConfiguration(t *testing.T) {
	_, errOut := capture(t)
	t.Setenv("OVP_HUB", "")
	if runtime.GOOS == "linux" {
		t.Setenv("OVP_UPGRADE_HELPER", "/var/lib/ovp-agent/upgrade")
	}
	cfgFile := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(cfgFile, []byte("hub: https://user:s3cret@mon.example.com\nenroll_token: ovp_enr_x\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	spools := fakeRollBack(t, false)
	if code := dispatch([]string{"run", "--config", cfgFile}); code != 2 || len(*spools) != 1 {
		t.Errorf("no pending upgrade: exit code %d with %d rollback checks, want 2 and 1", code, len(*spools))
	}
	spools = fakeRollBack(t, true)
	if code := dispatch([]string{"run", "--config", cfgFile}); code != selfupdate.ExitRolledBack {
		t.Errorf("pending upgrade: exit code %d, want %d", code, selfupdate.ExitRolledBack)
	}
	if len(*spools) != 1 || (*spools)[0] != upgradeHelperSpool() {
		t.Errorf("rollBackFailedStart spools = %q, want [%q]", *spools, upgradeHelperSpool())
	}
	if strings.Contains(errOut.String(), "s3cret") {
		t.Errorf("stderr shows the password: %s", errOut)
	}
}

// A configuration file this version cannot read rolls back too.
func TestRunRollsBackAFreshUpgradeThatCannotLoadTheConfiguration(t *testing.T) {
	capture(t)
	missing := filepath.Join(t.TempDir(), "none.yaml")
	spools := fakeRollBack(t, true)
	if code := dispatch([]string{"run", "--config", missing}); code != selfupdate.ExitRolledBack || len(*spools) != 1 {
		t.Errorf("exit code %d with %d rollback checks, want %d and 1", code, len(*spools), selfupdate.ExitRolledBack)
	}
}

// A metrics_listen port that is still taken is retried by the service
// manager, not answered with a rollback.
func TestServeDoesNotRollBackWhenTheMetricsPortIsTaken(t *testing.T) {
	resetDeep(t)
	_, errOut := capture(t)
	spools := fakeRollBack(t, true)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	cfg := &config.Config{
		Hub: "https://mon.example.com", Token: "ovp_dev_x", StateDir: t.TempDir(),
		Collectors: "all", ProbeAllow: "local", LogLevel: "warn", MetricsListen: ln.Addr().String(),
	}
	if code := serve(context.Background(), cfg, clock.Real(), func(int) {}); code != 2 || len(*spools) != 0 {
		t.Errorf("exit code %d with %d rollback checks, want 2 and 0; stderr: %s", code, len(*spools), errOut)
	}
	if !strings.Contains(errOut.String(), "metrics_listen") {
		t.Errorf("stderr does not name metrics_listen: %s", errOut)
	}
}

func TestServeRollsBackAFreshUpgradeThatCannotStart(t *testing.T) {
	resetDeep(t)
	capture(t)
	fakeRollBack(t, true)
	cfg := &config.Config{
		Hub: "https://mon.example.com", Token: "ovp_dev_x", StateDir: t.TempDir(),
		Collectors: "all", ProbeAllow: "10.0.0.0/99", LogLevel: "warn",
	}
	if code := serve(context.Background(), cfg, clock.Real(), func(int) {}); code != selfupdate.ExitRolledBack {
		t.Errorf("exit code %d, want %d", code, selfupdate.ExitRolledBack)
	}
}

// countSaves counts state file writes for the rest of the test.
func countSaves(t *testing.T) *atomic.Int32 {
	t.Helper()
	var n atomic.Int32
	orig := saveState
	saveState = func(dir string, s *state.State) error {
		n.Add(1)
		return orig(dir, s)
	}
	t.Cleanup(func() { saveState = orig })
	return &n
}

func TestServeIgnoresTheStateOfAnotherHub(t *testing.T) {
	resetDeep(t)
	capture(t)
	hub := newMiniHub(t, "ovp_dev_issued")
	dir := t.TempDir()
	if err := state.Save(dir, &state.State{DeviceID: 7, Token: "ovp_dev_other", Hub: "https://other.example.com"}); err != nil {
		t.Fatal(err)
	}
	saves := countSaves(t)
	cfg := &config.Config{
		Hub: hub.srv.URL, EnrollToken: "ovp_enr_test",
		StateDir: dir, Collectors: "all", ProbeAllow: "local", LogLevel: "warn",
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan int, 1)
	go func() { done <- serve(ctx, cfg, clock.Real(), func(int) {}) }()

	hdr := wait(t, hub.headers, "the agent connection")
	if hdr.Get("Authorization") != "" || hdr.Get("X-OVP-Enroll") != "ovp_enr_test" {
		t.Errorf("headers = %v, want enrollment (the saved token belongs to another hub)", hdr)
	}
	wait(t, hub.reports, "the first Report") // Welcome is handled before any Report goes out
	st, err := state.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if n := saves.Load(); n != 1 || st.TokenFor(hub.srv.URL) != "ovp_dev_issued" {
		t.Errorf("%d state writes, state = %+v; want one write with the new hub's token", n, st)
	}
	cancel()
	wait(t, done, "serve to return")
}

func TestServeKeepsTheStateFileWhenTheTokenIsUnchanged(t *testing.T) {
	resetDeep(t)
	capture(t)
	hub := newMiniHub(t, "ovp_dev_saved") // the hub re-issues the token the agent already has
	dir := t.TempDir()
	if err := state.Save(dir, &state.State{DeviceID: 42, Token: "ovp_dev_saved", Hub: hub.srv.URL}); err != nil {
		t.Fatal(err)
	}
	saves := countSaves(t)
	cfg := &config.Config{
		Hub: hub.srv.URL, StateDir: dir, Collectors: "all", ProbeAllow: "local", LogLevel: "warn",
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan int, 1)
	go func() { done <- serve(ctx, cfg, clock.Real(), func(int) {}) }()

	wait(t, hub.reports, "the first Report") // Welcome is handled before any Report goes out
	if n := saves.Load(); n != 0 {
		t.Errorf("the state file was written %d times; the token did not change", n)
	}
	cancel()
	wait(t, done, "serve to return")
}

func TestServeConfirmsAPendingUpgrade(t *testing.T) {
	resetDeep(t)
	capture(t)
	// A backup next to the running binary marks an upgrade awaiting
	// confirmation (selfupdate.Pending); confirming removes it.
	exe, err := selfupdate.Executable()
	if err != nil {
		t.Fatal(err)
	}
	bak := exe + ".bak"
	if _, err := os.Stat(bak); err == nil {
		t.Fatalf("%s already exists", bak)
	}
	if err := os.WriteFile(bak, []byte("previous binary"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Remove(bak) })

	hub := newMiniHub(t, "")
	cfg := &config.Config{
		Hub: hub.srv.URL, Token: "ovp_dev_x", StateDir: t.TempDir(),
		Collectors: "all", ProbeAllow: "local", UpdateCheck: true, LogLevel: "warn",
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan int, 1)
	go func() {
		done <- serve(ctx, cfg, clock.Real(), func(code int) { t.Errorf("unexpected exit(%d)", code) })
	}()

	res := wait(t, hub.results, "the UpgradeResult")
	if !res.Ok || res.Version != meta.Version || res.Error != "" {
		t.Errorf("UpgradeResult = %v, want ok for %s", res, meta.Version)
	}
	if _, err := os.Stat(bak); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the backup should be gone after confirmation: %v", err)
	}
	cancel()
	wait(t, done, "serve to return")
}

func TestCAPoolFromFile(t *testing.T) {
	if pool, err := caPool(""); pool != nil || err != nil {
		t.Errorf("caPool(\"\") = %v, %v; want the system roots (nil)", pool, err)
	}
	srv := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer srv.Close()
	file := filepath.Join(t.TempDir(), "ca.pem")
	if err := os.WriteFile(file, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw}), 0o600); err != nil {
		t.Fatal(err)
	}
	pool, err := caPool(file)
	if err != nil || pool == nil {
		t.Fatalf("caPool = %v, %v", pool, err)
	}
	// The same pool serves the hub client and the probe scheduler.
	client := hubHTTPClient(pool)
	resp, err := client.Get(srv.URL)
	if err != nil {
		t.Fatalf("hub client does not trust the CA file: %v", err)
	}
	resp.Body.Close()

	bad := filepath.Join(t.TempDir(), "bad.pem")
	os.WriteFile(bad, []byte("not a certificate"), 0o600)
	if _, err := caPool(bad); err == nil {
		t.Error("a file without PEM certificates must be an error")
	}
}

// upgrade.signed is declared only by a build with a real release key: such an
// agent refuses pushed upgrades without a valid signature, and the hub must
// know that before it pushes one (plan p2-07, D33).
func TestHelloAnnouncesUpgradeSignedOnlyWithKey(t *testing.T) {
	for _, withKey := range []bool{false, true} {
		t.Run(map[bool]string{false: "placeholder key", true: "release key"}[withKey], func(t *testing.T) {
			pub, _, err := ed25519.GenerateKey(nil)
			if err != nil {
				t.Fatal(err)
			}
			if !withKey {
				pub = make(ed25519.PublicKey, ed25519.PublicKeySize)
			}
			ghreleasetest.SetPublicKey(t, pub)
			resetDeep(t)
			_, errOut := capture(t)
			hub := newMiniHub(t, "ovp_dev_issued")
			cfg := &config.Config{
				Hub: hub.srv.URL, EnrollToken: "ovp_enr_test", StateDir: t.TempDir(), Collectors: "all",
				ProbeAllow: "local", UpdateCheck: true, LogLevel: "warn",
			}
			ctx, cancel := context.WithCancel(context.Background())
			done := make(chan int, 1)
			go func() { done <- serve(ctx, cfg, clock.Real(), func(int) {}) }()
			hello := wait(t, hub.hellos, "Hello")
			if got := capability.Has(hello.GetCapabilities(), capability.UpgradeSigned); got != withKey {
				t.Errorf("Hello.Capabilities = %v; upgrade.signed declared = %v, want %v", hello.GetCapabilities(), got, withKey)
			}
			cancel()
			if code := wait(t, done, "serve to return"); code != 0 {
				t.Errorf("exit code %d, stderr:\n%s", code, errOut)
			}
		})
	}
}
