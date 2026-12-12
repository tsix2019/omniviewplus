package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tsix2019/omniviewplus/hub/api"
)

// setupJSON is a POST /api/v1/setup body with the setup code the hub
// serving from dir wrote to <dir>/setup-code.
func setupJSON(t *testing.T, dir string) string {
	t.Helper()
	code, err := os.ReadFile(filepath.Join(dir, api.SetupCodeFile))
	if err != nil {
		t.Fatalf("read the setup code: %v", err)
	}
	return `{"username":"root","password":"correct horse battery","setup_code":"` + strings.TrimSpace(string(code)) + `"}`
}

// While no administrator exists, serve logs the one-time setup code at WARN
// level, next to the file that holds it, before it listens; the code only
// works until setup is done, and a hub that is set up generates none.
func TestServeLogsSetupCode(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	s := startServe(t, dir)
	raw, err := os.ReadFile(filepath.Join(dir, api.SetupCodeFile))
	if err != nil {
		t.Fatalf("no setup-code file: %v", err)
	}
	code := strings.TrimSpace(string(raw))
	var warn string
	for _, line := range strings.Split(s.logs.String(), "\n") {
		if strings.Contains(line, code) {
			warn = line
		}
	}
	if !strings.Contains(warn, "level=WARN") || !strings.Contains(warn, api.SetupCodeFile) {
		t.Fatalf("setup code not logged at WARN with the file name; logs:\n%s", s.logs.String())
	}

	jar, _ := cookiejar.New(nil)
	c := &http.Client{Jar: jar}
	resp, err := c.Post("http://"+s.addr+"/api/v1/setup", "application/json", strings.NewReader(setupJSON(t, dir)))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 201 {
		t.Fatalf("POST /api/v1/setup = %d", resp.StatusCode)
	}
	if _, err := os.Stat(filepath.Join(dir, api.SetupCodeFile)); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("setup-code file after setup: %v; want it deleted", err)
	}
	if code := s.stop(t); code != 0 {
		t.Fatalf("serve exited with code %d:\n%s", code, s.logs.String())
	}

	// Restarted after setup: no code, no file, nothing logged about it.
	s = startServe(t, dir)
	if _, err := os.Stat(filepath.Join(dir, api.SetupCodeFile)); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("setup-code file after a restart past setup: %v", err)
	}
	if strings.Contains(s.logs.String(), "setup code") {
		t.Fatalf("a set-up hub logged a setup code:\n%s", s.logs.String())
	}
	if code := s.stop(t); code != 0 {
		t.Fatalf("serve exited with code %d:\n%s", code, s.logs.String())
	}
}

func httpGet(t *testing.T, c *http.Client, url string) (int, http.Header, string) {
	t.Helper()
	resp, err := c.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, resp.Header, string(body)
}

// TestServeMountsAPIStreamAndPanel checks the wiring added at "wire:bus" and
// "wire:api": the REST API, the event stream and the web panel are reachable
// through the hub's root mux, next to /healthz and /ws/agent.
func TestServeMountsAPIStreamAndPanel(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	s := startServe(t, dir)
	base := "http://" + s.addr
	jar, _ := cookiejar.New(nil)
	c := &http.Client{Jar: jar}

	if code, _, body := httpGet(t, c, base+"/healthz"); code != 200 || strings.TrimSpace(body) != `{"status":"ok"}` {
		t.Fatalf("/healthz = %d %q", code, body)
	}
	if code, _, body := httpGet(t, c, base+"/api/v1/setup"); code != 200 || !strings.Contains(body, `"required":true`) {
		t.Fatalf("GET /api/v1/setup = %d %q", code, body)
	}
	if code, _, body := httpGet(t, c, base+"/api/v1/overview"); code != 409 || !strings.Contains(body, "setup_required") {
		t.Fatalf("GET /api/v1/overview before setup = %d %q; want 409 setup_required", code, body)
	}
	if code, _, body := httpGet(t, c, base+"/api/v1/nope"); code != 404 || !strings.Contains(body, `"not_found"`) {
		t.Fatalf("unknown API path = %d %q; want a JSON 404", code, body)
	}

	// Panel routes are answered with HTML and the security headers.
	for _, path := range []string{"/", "/devices/12"} {
		code, hdr, _ := httpGet(t, c, base+path)
		if code != 200 || !strings.Contains(hdr.Get("Content-Type"), "text/html") {
			t.Fatalf("GET %s = %d %q; want the panel", path, code, hdr.Get("Content-Type"))
		}
		if hdr.Get("X-Frame-Options") != "DENY" || hdr.Get("Content-Security-Policy") == "" {
			t.Fatalf("GET %s: security headers missing", path)
		}
	}

	// Create the administrator; the response sets the session cookie.
	resp, err := c.Post(base+"/api/v1/setup", "application/json", strings.NewReader(setupJSON(t, dir)))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 201 {
		t.Fatalf("POST /api/v1/setup = %d", resp.StatusCode)
	}
	if code, _, body := httpGet(t, c, base+"/api/v1/overview"); code != 200 || !strings.Contains(body, `"devices"`) {
		t.Fatalf("GET /api/v1/overview after setup = %d %q", code, body)
	}

	// The event stream is connected to the bus created at "wire:bus".
	sctx, stopStream := context.WithTimeout(context.Background(), waitTimeout)
	defer stopStream()
	req, _ := http.NewRequestWithContext(sctx, "GET", base+"/api/v1/stream?topics=overview", nil)
	stream, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if stream.StatusCode != 200 || !strings.HasPrefix(stream.Header.Get("Content-Type"), "text/event-stream") {
		t.Fatalf("GET /api/v1/stream = %d %q", stream.StatusCode, stream.Header.Get("Content-Type"))
	}
	line, err := bufio.NewReader(stream.Body).ReadString('\n')
	if err != nil || line != ": ok\n" {
		t.Fatalf("first stream line = %q, %v", line, err)
	}
	// Close the stream before the hub stops, so shutdown need not wait for it.
	stopStream()
	stream.Body.Close()

	if code := s.stop(t); code != 0 {
		t.Fatalf("serve exited with code %d:\n%s", code, s.logs.String())
	}
}

// The v0.2 snapshot and container-log routes of hub/deep are registered on
// the API server: they answer with their own validation errors, not with the
// JSON 404 of an unknown API path.
func TestServeMountsDeepRoutes(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	s := startServe(t, dir)
	base := "http://" + s.addr
	jar, _ := cookiejar.New(nil)
	c := &http.Client{Jar: jar}
	resp, err := c.Post(base+"/api/v1/setup", "application/json", strings.NewReader(setupJSON(t, dir)))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 201 {
		t.Fatalf("POST /api/v1/setup = %d", resp.StatusCode)
	}
	// A session request that is not an EventSource is refused by the log
	// route before anything else.
	for path, want := range map[string]string{
		"/api/v1/devices/1/snapshots/bogus":     "400 bad_request",
		"/api/v1/devices/1/containers/web/logs": "403 event_stream_required",
	} {
		code, _, body := httpGet(t, c, base+path)
		var e struct {
			Error struct{ Code string } `json:"error"`
		}
		_ = json.Unmarshal([]byte(body), &e)
		if got := fmt.Sprintf("%d %s", code, e.Error.Code); got != want {
			t.Errorf("GET %s = %s (%q); want %s", path, got, body, want)
		}
	}
	if code := s.stop(t); code != 0 {
		t.Fatalf("serve exited with code %d:\n%s", code, s.logs.String())
	}
}

// An event stream left open does not hold up a graceful shutdown: the hub
// ends it when shutdown begins instead of waiting out shutdownGrace.
func TestServeShutdownEndsEventStreams(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	s := startServe(t, dir)
	base := "http://" + s.addr
	jar, _ := cookiejar.New(nil)
	c := &http.Client{Jar: jar}
	resp, err := c.Post(base+"/api/v1/setup", "application/json", strings.NewReader(setupJSON(t, dir)))
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 201 {
		t.Fatalf("POST /api/v1/setup = %d", resp.StatusCode)
	}

	sctx, stopStream := context.WithTimeout(context.Background(), waitTimeout)
	defer stopStream()
	req, _ := http.NewRequestWithContext(sctx, "GET", base+"/api/v1/stream?topics=overview", nil)
	stream, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Body.Close()
	rd := bufio.NewReader(stream.Body)
	if line, err := rd.ReadString('\n'); err != nil || line != ": ok\n" {
		t.Fatalf("first stream line = %q, %v", line, err)
	}

	// The stream stays open (neither cancelled nor closed) while the hub stops.
	if code := s.stop(t); code != 0 {
		t.Fatalf("serve exited with code %d:\n%s", code, s.logs.String())
	}
	if logs := s.logs.String(); strings.Contains(logs, "did not finish in time") {
		t.Fatalf("shutdown waited for the event stream:\n%s", logs)
	}
	if _, err := io.ReadAll(rd); err != nil {
		t.Fatalf("the stream did not end cleanly: %v", err)
	}
}

// The root middleware rewrites RemoteAddr and, in the same step, records
// whether a trusted proxy forwarded an HTTPS request.
func TestRealIPRecordsForwardedHTTPS(t *testing.T) {
	trusted := []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}
	var gotAddr string
	var gotHTTPS bool
	h := realIP(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAddr, gotHTTPS = r.RemoteAddr, api.IsHTTPS(r)
	}), trusted)

	cases := []struct {
		name, peer, xff, proto string
		wantAddr               string
		wantHTTPS              bool
	}{
		{"trusted proxy, https", "10.0.0.2:5555", "203.0.113.9", "https", "203.0.113.9:5555", true},
		{"trusted proxy, http", "10.0.0.2:5555", "203.0.113.9", "http", "203.0.113.9:5555", false},
		{"untrusted peer forging the headers", "198.51.100.7:5555", "203.0.113.9", "https", "198.51.100.7:5555", false},
		{"trusted proxy, no headers", "10.0.0.2:5555", "", "", "10.0.0.2:5555", false},
	}
	for _, c := range cases {
		req := httptest.NewRequest("GET", "http://hub.test/", nil)
		req.RemoteAddr = c.peer
		if c.xff != "" {
			req.Header.Set("X-Forwarded-For", c.xff)
		}
		if c.proto != "" {
			req.Header.Set("X-Forwarded-Proto", c.proto)
		}
		h.ServeHTTP(httptest.NewRecorder(), req)
		if gotAddr != c.wantAddr || gotHTTPS != c.wantHTTPS {
			t.Errorf("%s: RemoteAddr %q, IsHTTPS %v; want %q, %v", c.name, gotAddr, gotHTTPS, c.wantAddr, c.wantHTTPS)
		}
	}
}

// D41: a hub with an https public_url, no certificate and no trusted proxy
// warns once at startup, and once more for the first request that carries
// X-Forwarded-* headers; with OVP_TRUSTED_PROXIES set it says neither.
func TestServeWarnsAboutMissingTrustedProxies(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	s := startServeArgs(t, dir, "--public-url", "https://mon.example.com")
	base := "http://" + s.addr
	for i := 0; i < 2; i++ {
		req, _ := http.NewRequest("GET", base+"/healthz", nil)
		req.Header.Set("X-Forwarded-For", "203.0.113.9")
		req.Header.Set("X-Forwarded-Proto", "https")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != 200 {
			t.Fatalf("GET /healthz through a proxy = %d", resp.StatusCode)
		}
	}
	if code := s.stop(t); code != 0 {
		t.Fatalf("serve exited with code %d:\n%s", code, s.logs.String())
	}
	logs := s.logs.String()
	if got := warnLines(logs, "public_url is https"); len(got) != 1 || !strings.Contains(got[0], "OVP_TRUSTED_PROXIES") {
		t.Fatalf("startup warnings %q; want one naming OVP_TRUSTED_PROXIES:\n%s", got, logs)
	}
	if got := warnLines(logs, "X-Forwarded-"); len(got) != 1 || !strings.Contains(got[0], "peer=127.0.0.1:") {
		t.Fatalf("forwarded-header warnings %q; want one with the peer:\n%s", got, logs)
	}

	s = startServeArgs(t, dir, "--public-url", "https://mon.example.com", "--trusted-proxies", "127.0.0.1")
	req, _ := http.NewRequest("GET", "http://"+s.addr+"/healthz", nil)
	req.Header.Set("X-Forwarded-For", "203.0.113.9")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if code := s.stop(t); code != 0 {
		t.Fatalf("serve exited with code %d:\n%s", code, s.logs.String())
	}
	if strings.Contains(s.logs.String(), "OVP_TRUSTED_PROXIES") {
		t.Fatalf("a hub with trusted proxies warned:\n%s", s.logs.String())
	}
}
