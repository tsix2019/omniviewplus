package main

import (
	"bytes"
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"google.golang.org/protobuf/proto"

	"github.com/tsix2019/omniviewplus/hub/ingest"
	"github.com/tsix2019/omniviewplus/hub/secret"
	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/clock"
	"github.com/tsix2019/omniviewplus/proto/meta"
	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
)

const waitTimeout = 30 * time.Second // upper bound for waits, not a sleep

// syncBuffer is a bytes.Buffer that may be written from another goroutine.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// isolateEnv makes the commands ignore the OVP_* variables of the machine
// running the tests.
func isolateEnv(t *testing.T) {
	t.Helper()
	old := getenv
	getenv = func(string) string { return "" }
	t.Cleanup(func() { getenv = old })
}

func runCmd(t *testing.T, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	isolateEnv(t)
	var out, errOut bytes.Buffer
	code = run(context.Background(), args, &out, &errOut)
	return code, out.String(), errOut.String()
}

func createDatabase(t *testing.T, dir string) {
	t.Helper()
	st, err := store.Open(context.Background(), filepath.Join(dir, "ovp.db"), clock.Real())
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestVersion(t *testing.T) {
	code, out, _ := runCmd(t, "version")
	if code != 0 {
		t.Fatalf("exit code %d", code)
	}
	if strings.TrimSpace(out) != strings.TrimSpace(meta.VersionText("ovp-hub")) {
		t.Fatalf("version output:\n%s", out)
	}
	for _, want := range []string{"ovp-hub " + meta.Version, meta.RepoURL, "Contact: " + meta.ContactEmail} {
		if !strings.Contains(out, want) {
			t.Fatalf("version output lacks %q:\n%s", want, out)
		}
	}
}

func TestUnknownCommandAndHelp(t *testing.T) {
	code, _, errOut := runCmd(t, "frobnicate")
	if code != 2 || !strings.Contains(errOut, `unknown command "frobnicate"`) {
		t.Fatalf("code %d, stderr %q", code, errOut)
	}
	for _, args := range [][]string{{"help"}, {"--help"}, {"serve", "-h"}} {
		code, out, _ := runCmd(t, args...)
		if code != 0 {
			t.Fatalf("%v: exit code %d", args, code)
		}
		for _, want := range []string{"serve", "version", "backup", "doctor", "--data-dir", "OVP_LISTEN"} {
			if !strings.Contains(out, want) {
				t.Fatalf("%v: usage lacks %q:\n%s", args, want, out)
			}
		}
	}
	if code, _, errOut := runCmd(t, "serve", "--data-dir", t.TempDir(), "--report-interval", "1s"); code != 2 || !strings.Contains(errOut, "report_interval") {
		t.Fatalf("invalid config: code %d, stderr %q", code, errOut)
	}
}

// server is an `ovp-hub serve` running in the background of a test.
type server struct {
	addr   string
	logs   *syncBuffer
	cancel context.CancelFunc
	done   chan int
}

// startServe runs serve with dir as data directory on a free port and waits
// until it listens.
func startServe(t *testing.T, dir string) *server {
	t.Helper()
	return startServeArgs(t, dir)
}

// startServeArgs is startServe with extra command-line flags.
func startServeArgs(t *testing.T, dir string, extra ...string) *server {
	t.Helper()
	isolateEnv(t)
	addrc := make(chan net.Addr, 1)
	testOnListen = func(a net.Addr) { addrc <- a }
	t.Cleanup(func() { testOnListen = nil })

	ctx, cancel := context.WithCancel(context.Background())
	s := &server{logs: &syncBuffer{}, cancel: cancel, done: make(chan int, 1)}
	t.Cleanup(cancel)
	go func() {
		// No explicit "serve": it is the default command.
		args := append([]string{"--data-dir", dir, "--listen", "127.0.0.1:0", "--backup-interval", "0"}, extra...)
		s.done <- run(ctx, args, io.Discard, s.logs)
	}()
	select {
	case a := <-addrc:
		s.addr = a.String()
	case code := <-s.done:
		t.Fatalf("serve exited early with code %d:\n%s", code, s.logs.String())
	case <-time.After(waitTimeout):
		t.Fatal("serve did not start listening")
	}
	return s
}

// stop cancels serve's context and returns its exit code.
func (s *server) stop(t *testing.T) int {
	t.Helper()
	s.cancel()
	select {
	case code := <-s.done:
		return code
	case <-time.After(waitTimeout):
		t.Fatal("serve did not stop after its context was cancelled")
		return -1
	}
}

func TestServe(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data") // serve creates it
	s := startServe(t, dir)
	addr := s.addr

	resp, err := http.Get("http://" + addr + "/healthz")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || strings.TrimSpace(string(body)) != `{"status":"ok"}` {
		t.Fatalf("/healthz = %d %q", resp.StatusCode, body)
	}
	if ct := resp.Header.Get("Content-Type"); ct != "application/json" {
		t.Fatalf("/healthz content type %q", ct)
	}

	resp, err = http.Get("http://" + addr + "/api/v1/devices")
	if err != nil {
		t.Fatal(err)
	}
	body, _ = io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 404 || !strings.Contains(string(body), `"not_found"`) {
		t.Fatalf("an unregistered route returned %d %q, want the API's JSON 404", resp.StatusCode, body)
	}

	// /ws/agent is wired to ingest: an unknown device token is closed with 4003.
	hdr := http.Header{}
	hdr.Set("Authorization", "Bearer ovp_dev_"+strings.Repeat("A", 43))
	dctx, dcancel := context.WithTimeout(context.Background(), waitTimeout)
	defer dcancel()
	c, _, err := websocket.Dial(dctx, "ws://"+addr+"/ws/agent", &websocket.DialOptions{
		HTTPHeader: hdr, Subprotocols: []string{ovpv1.Subprotocol}})
	if err != nil {
		t.Fatalf("dial /ws/agent: %v", err)
	}
	defer c.CloseNow()
	if _, _, err := c.Read(dctx); websocket.CloseStatus(err) != ovpv1.CloseBadToken {
		t.Fatalf("/ws/agent answered %v, want close code 4003", err)
	}

	for _, name := range []string{"ovp.db", "master.key"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Fatalf("serve did not create %s: %v", name, err)
		}
	}

	if code := s.stop(t); code != 0 {
		t.Fatalf("serve exited with code %d:\n%s", code, s.logs.String())
	}
	if _, err := http.Get("http://" + addr + "/healthz"); err == nil {
		t.Fatal("the listener is still open after shutdown")
	}
}

func TestServeShutdownClosesAgents(t *testing.T) {
	dir := t.TempDir()
	plain, hash := ingest.NewToken(ingest.PrefixDevice)
	st, err := store.Open(context.Background(), filepath.Join(dir, "ovp.db"), clock.Real())
	if err != nil {
		t.Fatal(err)
	}
	id, err := st.CreateDevice(context.Background(), "web-1", "", hash, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}

	s := startServe(t, dir)
	ctx, cancel := context.WithTimeout(context.Background(), waitTimeout)
	defer cancel()
	hdr := http.Header{}
	hdr.Set("Authorization", "Bearer "+plain)
	c, _, err := websocket.Dial(ctx, "ws://"+s.addr+"/ws/agent", &websocket.DialOptions{
		HTTPHeader: hdr, Subprotocols: []string{ovpv1.Subprotocol}})
	if err != nil {
		t.Fatalf("dial /ws/agent: %v", err)
	}
	defer c.CloseNow()
	hello, err := proto.Marshal(&ovpv1.AgentMessage{Body: &ovpv1.AgentMessage_Hello{Hello: &ovpv1.Hello{
		Protocol: ovpv1.ProtocolVersion, AgentVersion: "0.1.0", InstallType: "binary", Hostname: "web-1",
		Os: "linux", Arch: "amd64", Platform: "ubuntu 24.04", Kernel: "6.8.0",
	}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Write(ctx, websocket.MessageBinary, hello); err != nil {
		t.Fatal(err)
	}
	_, data, err := c.Read(ctx)
	if err != nil {
		t.Fatalf("no welcome: %v", err)
	}
	var welcome ovpv1.HubMessage
	if err := proto.Unmarshal(data, &welcome); err != nil {
		t.Fatal(err)
	}
	if welcome.GetWelcome().GetDeviceId() != id {
		t.Fatalf("first frame = %v, want a welcome for device %d", &welcome, id)
	}

	// Shut down while the agent is connected: it is told to go away and
	// serve still exits cleanly.
	s.cancel()
	for {
		if _, _, err = c.Read(ctx); err != nil {
			break
		}
	}
	if websocket.CloseStatus(err) != websocket.StatusGoingAway {
		t.Fatalf("agent connection ended with %v, want close code 1001", err)
	}
	if code := s.stop(t); code != 0 {
		t.Fatalf("serve exited with code %d:\n%s", code, s.logs.String())
	}
}

func TestRealIP(t *testing.T) {
	var got string
	inner := http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { got = r.RemoteAddr })
	serve := func(h http.Handler, remote, xff string) string {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = remote
		if xff != "" {
			r.Header.Set("X-Forwarded-For", xff)
		}
		got = ""
		h.ServeHTTP(httptest.NewRecorder(), r)
		return got
	}

	h := realIP(inner, []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")})
	for _, tc := range []struct{ name, remote, xff, want string }{
		{"trusted proxy chain", "10.1.2.3:5555", "203.0.113.7, 10.0.0.9", "203.0.113.7:5555"},
		{"spoofed left entries are ignored", "10.1.2.3:5555", "1.2.3.4, 203.0.113.7", "203.0.113.7:5555"},
		{"IPv6 client", "10.1.2.3:5555", "2001:db8::1", "[2001:db8::1]:5555"},
		{"trusted peer without header", "10.1.2.3:5555", "", "10.1.2.3:5555"},
		{"untrusted peer", "198.51.100.1:4444", "203.0.113.7", "198.51.100.1:4444"},
	} {
		if got := serve(h, tc.remote, tc.xff); got != tc.want {
			t.Errorf("%s: RemoteAddr = %q, want %q", tc.name, got, tc.want)
		}
	}

	// Without trusted proxies the header is never honoured.
	if got := serve(realIP(inner, nil), "10.1.2.3:5555", "203.0.113.7"); got != "10.1.2.3:5555" {
		t.Errorf("no trusted proxies: RemoteAddr = %q", got)
	}
}

func TestServeFailsWhenPortIsTaken(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	code, _, errOut := runCmd(t, "serve", "--data-dir", t.TempDir(), "--listen", ln.Addr().String(), "--backup-interval", "0")
	if code != 1 {
		t.Fatalf("exit code %d, want 1; stderr:\n%s", code, errOut)
	}
}

func TestBackupCommand(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(t.TempDir(), "snapshot.db")

	if code, _, errOut := runCmd(t, "backup", "--data-dir", dir, out); code != 1 || !strings.Contains(errOut, "no database") {
		t.Fatalf("backup without a database: code %d, stderr %q", code, errOut)
	}
	createDatabase(t, dir)
	if code, _, _ := runCmd(t, "backup", "--data-dir", dir); code != 2 {
		t.Fatalf("backup without a file argument: code %d, want 2", code)
	}

	code, stdout, errOut := runCmd(t, "backup", "--data-dir", dir, out)
	if code != 0 {
		t.Fatalf("backup: code %d, stderr %q", code, errOut)
	}
	if !strings.Contains(stdout, out) || !strings.Contains(stdout, "master.key") {
		t.Fatalf("backup output:\n%s", stdout)
	}
	// The snapshot is a complete database of its own.
	st, err := store.Open(context.Background(), out, clock.Real())
	if err != nil {
		t.Fatalf("the backup cannot be opened: %v", err)
	}
	st.Close()

	if code, _, _ := runCmd(t, "backup", "--data-dir", dir, out); code != 1 {
		t.Fatalf("backup onto an existing file: code %d, want 1 (never overwrite)", code)
	}
}

func TestDoctor(t *testing.T) {
	// A data directory that does not exist is a failure.
	missing := filepath.Join(t.TempDir(), "nope")
	code, out, _ := runCmd(t, "doctor", "--data-dir", missing)
	if code != 1 || !strings.Contains(out, "[fail] data directory") {
		t.Fatalf("missing data dir: code %d\n%s", code, out)
	}

	// An empty data directory is fine: nothing has been started yet.
	dir := t.TempDir()
	code, out, _ = runCmd(t, "doctor", "--data-dir", dir, "--min-free-mb", "0")
	if code != 0 || !strings.Contains(out, "[ok]   data directory") || !strings.Contains(out, "[warn] database") {
		t.Fatalf("empty data dir: code %d\n%s", code, out)
	}
	if _, err := os.Stat(filepath.Join(dir, "master.key")); !os.IsNotExist(err) {
		t.Fatal("doctor must not create master.key")
	}

	createDatabase(t, dir)
	if _, err := secret.Open(dir, ""); err != nil {
		t.Fatal(err)
	}
	code, out, _ = runCmd(t, "doctor", "--data-dir", dir, "--min-free-mb", "0")
	if code != 0 {
		t.Fatalf("healthy data dir: code %d\n%s", code, out)
	}
	for _, want := range []string{"[ok]   master key", "[ok]   database", "integrity ok", "[ok]   disk space", "[warn] backups"} {
		if !strings.Contains(out, want) {
			t.Fatalf("doctor output lacks %q:\n%s", want, out)
		}
	}

	// A damaged key file and an impossible free-space requirement both fail.
	if err := os.WriteFile(filepath.Join(dir, "master.key"), []byte("not a key\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	code, out, _ = runCmd(t, "doctor", "--data-dir", dir, "--min-free-mb", "2000000000")
	if code != 1 || !strings.Contains(out, "[fail] master key") || !strings.Contains(out, "[fail] disk space") {
		t.Fatalf("damaged data dir: code %d\n%s", code, out)
	}
}
