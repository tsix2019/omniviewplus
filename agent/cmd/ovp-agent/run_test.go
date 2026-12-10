package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"google.golang.org/protobuf/proto"

	"github.com/tsix2019/omniviewplus/agent/config"
	"github.com/tsix2019/omniviewplus/agent/state"
	"github.com/tsix2019/omniviewplus/internal/clock"
	"github.com/tsix2019/omniviewplus/proto/meta"
	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
)

// miniHub accepts one agent, enrolls it and forwards what it receives.
type miniHub struct {
	srv     *httptest.Server
	headers chan http.Header
	hellos  chan *ovpv1.Hello
	reports chan *ovpv1.Report
}

func newMiniHub(t *testing.T) *miniHub {
	h := &miniHub{
		headers: make(chan http.Header, 4),
		hellos:  make(chan *ovpv1.Hello, 4),
		reports: make(chan *ovpv1.Report, 64),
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
					DeviceId: 42, IssuedToken: "ovp_dev_issued", HubVersion: "0.1.0",
				}}})
				ws.Write(context.Background(), websocket.MessageBinary, welcome)
			case *ovpv1.AgentMessage_Report:
				h.reports <- b.Report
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
	_, errOut := capture(t)
	t.Setenv("OVP_INSTALL_TYPE", "") // the default install type is "binary"
	hub := newMiniHub(t)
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

func TestServePrefersTheSavedToken(t *testing.T) {
	capture(t)
	hub := newMiniHub(t)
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
