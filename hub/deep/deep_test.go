package deep_test

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/deep"
	"github.com/tsix2019/omniviewplus/hub/hubtest"
	"github.com/tsix2019/omniviewplus/hub/ingest"
	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/hub/stream"
)

// fakeLogs stands in for *ingest.Hub.
type fakeLogs struct {
	mu     sync.Mutex
	err    error
	ch     chan ingest.LogEvent
	opened []string // "<device>/<name>/<tail>/<follow>"
	closed int
}

func (f *fakeLogs) OpenLog(_ context.Context, deviceID int64, name string, tail uint32, follow bool) (*ingest.LogStream, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return nil, f.err
	}
	f.opened = append(f.opened, fmt.Sprintf("%d/%s/%d/%t", deviceID, name, tail, follow))
	f.ch = make(chan ingest.LogEvent, 16)
	return &ingest.LogStream{ID: 1, DeviceID: deviceID, C: f.ch}, nil
}

// OpenJournalLog records "<device>/journal/<unit>/<priority>/<tail>/<follow>"
// in opened and shares err, ch and closed with OpenLog.
func (f *fakeLogs) OpenJournalLog(_ context.Context, deviceID int64, unit, priority string, tail uint32, follow bool) (*ingest.LogStream, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return nil, f.err
	}
	f.opened = append(f.opened, fmt.Sprintf("%d/journal/%s/%s/%d/%t", deviceID, unit, priority, tail, follow))
	f.ch = make(chan ingest.LogEvent, 16)
	return &ingest.LogStream{ID: 1, DeviceID: deviceID, C: f.ch}, nil
}

func (f *fakeLogs) CloseLog(*ingest.LogStream) {
	f.mu.Lock()
	f.closed++
	f.mu.Unlock()
}

func (f *fakeLogs) state() (opened []string, closed int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.opened...), f.closed
}

func (f *fakeLogs) stream(t *testing.T) chan ingest.LogEvent {
	t.Helper()
	var ch chan ingest.LogEvent
	eventually(t, func() bool {
		f.mu.Lock()
		defer f.mu.Unlock()
		ch = f.ch
		return ch != nil
	})
	return ch
}

// env is a hubtest hub with the deep routes registered on it, one device and
// a fake log source. Ordinary requests go through Do, which authenticates
// with the role's API token and checks the response against openapi.yaml.
// Streaming requests go through srv, a real HTTP server on the same handler:
// Do and DoRaw record a response to its end and cannot read an event stream
// while it is still open.
type env struct {
	*hubtest.Env
	svc    *deep.Service
	logs   *fakeLogs
	srv    *httptest.Server
	device int64
}

func eventually(t *testing.T, step func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !step() {
		if time.Now().After(deadline) {
			t.Fatal("condition not reached within 5s")
		}
		runtime.Gosched()
	}
}

func newEnv(t *testing.T) *env {
	t.Helper()
	h := hubtest.New(t)
	logs := &fakeLogs{}
	svc := deep.New(h.Store, logs, h.Clock)
	svc.RegisterRoutes(h.Server)
	srv := httptest.NewServer(h.Handler)
	t.Cleanup(srv.Close)
	t.Cleanup(svc.Shutdown) // runs first: srv.Close waits for open streams

	_, devHash := ingest.NewToken(ingest.PrefixDevice)
	id, err := h.Store.CreateDevice(context.Background(), "nas", "", devHash, "")
	if err != nil {
		t.Fatal(err)
	}
	return &env{Env: h, svc: svc, logs: logs, srv: srv, device: id}
}

func TestSnapshotEndpoint(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	base := fmt.Sprintf("/api/v1/devices/%d/snapshots/", e.device)
	docs := map[string]string{
		"containers": `{"total":1,"truncated":false,"containers":[{"id":"8dfafdbc3a40","name":"web","image":"nginx:1.27","state":"running","health":"healthy","created_at":1789000000000,"ports":[{"ip":"0.0.0.0","private":80,"public":8080,"proto":"tcp"}],"restarts":2}]}`,
		"smart":      `{"disks":[{"name":"sda","model":"WDC WD40EFRX","capacity":4000787030016,"interface":"sata","rpm":5400,"supported":true,"passed":true,"attributes":[{"id":5,"name":"Reallocated_Sector_Ct","value":200,"worst":200,"thresh":140,"raw":"8"}]}]}`,
		"pools":      `{"pools":[{"type":"zfs","name":"tank","health":"ok","state":"ONLINE","used":1,"total":2,"members":[{"name":"sda","state":"ONLINE"}]}]}`,
		"services":   `{"failed_units":[{"unit":"nginx.service","description":"web server"}],"pkg_manager":"apt","pkg_updates":3}`,
	}
	for kind, doc := range docs {
		if err := e.Store.SaveInventory(ctx, e.device, kind, []byte(doc)); err != nil {
			t.Fatal(err)
		}
		resp := e.Do(auth.RoleViewer, "GET", base+kind, nil) // also checked against openapi.yaml
		if resp.Status != 200 {
			t.Fatalf("%s: status %d: %s", kind, resp.Status, resp.Body)
		}
		var got struct {
			Kind      string          `json:"kind"`
			UpdatedAt int64           `json:"updated_at"`
			Data      json.RawMessage `json:"data"`
		}
		resp.JSON(&got)
		if got.Kind != kind || got.UpdatedAt <= 0 || string(got.Data) != doc {
			t.Fatalf("%s: response = %s", kind, resp.Body)
		}
	}
}

func TestSnapshotEndpointErrors(t *testing.T) {
	e := newEnv(t)
	base := fmt.Sprintf("/api/v1/devices/%d/snapshots/", e.device)
	cases := []struct {
		path   string
		status int
		code   string
	}{
		{base + "containers", 404, "snapshot_not_found"},
		{base + "hardware", 400, "bad_request"},
		{base + "bogus", 400, "bad_request"},
		{"/api/v1/devices/99999/snapshots/smart", 404, "not_found"},
		{"/api/v1/devices/abc/snapshots/smart", 404, "not_found"},
	}
	for _, c := range cases {
		resp := e.Do(auth.RoleViewer, "GET", c.path, nil)
		if resp.Status != c.status || resp.ErrorCode() != c.code {
			t.Errorf("GET %s -> %d %s, want %d %s", c.path, resp.Status, resp.Body, c.status, c.code)
		}
	}
	if resp := e.Do(hubtest.Anonymous, "GET", base+"containers", nil); resp.Status != 401 {
		t.Errorf("unauthenticated: status %d, want 401", resp.Status)
	}
}

func TestLogsRequiresOperator(t *testing.T) {
	e := newEnv(t)
	path := fmt.Sprintf("/api/v1/devices/%d/containers/web/logs", e.device)
	if resp := e.Do(auth.RoleViewer, "GET", path, nil); resp.Status != 403 {
		t.Fatalf("viewer: status %d (%s), want 403", resp.Status, resp.Body)
	}
	if resp := e.Do(hubtest.Anonymous, "GET", path, nil); resp.Status != 401 {
		t.Fatalf("unauthenticated: status %d, want 401", resp.Status)
	}
	if opened, _ := e.logs.state(); len(opened) != 0 {
		t.Fatalf("a stream was opened without permission: %v", opened)
	}
}

func TestLogsRequestErrors(t *testing.T) {
	e := newEnv(t)
	base := fmt.Sprintf("/api/v1/devices/%d/containers/", e.device)
	cases := []struct {
		path   string
		open   error
		status int
		code   string
	}{
		{base + "-bad/logs", nil, 400, "bad_request"},
		{base + "a%20b/logs", nil, 400, "bad_request"},
		{base + "web/logs?tail=1001", nil, 400, "bad_request"},
		{base + "web/logs?tail=-1", nil, 400, "bad_request"},
		{base + "web/logs?tail=ten", nil, 400, "bad_request"},
		{base + "web/logs?follow=maybe", nil, 400, "bad_request"},
		{"/api/v1/devices/99999/containers/web/logs", nil, 404, "not_found"},
		{base + "web/logs", ingest.ErrNoCapability, 409, "capability_missing"},
		{base + "web/logs", ingest.ErrAgentOffline, 409, "agent_offline"},
		{base + "web/logs", ingest.ErrTooManyStreams, 429, "too_many_streams"},
		{base + "web/logs", store.ErrNotFound, 404, "not_found"},
	}
	for _, c := range cases {
		e.logs.mu.Lock()
		e.logs.err = c.open
		e.logs.mu.Unlock()
		resp := e.Do(auth.RoleOperator, "GET", c.path, nil)
		if resp.Status != c.status || resp.ErrorCode() != c.code {
			t.Errorf("GET %s -> %d %s, want %d %s", c.path, resp.Status, resp.Body, c.status, c.code)
		}
	}
	if opened, _ := e.logs.state(); len(opened) != 0 {
		t.Fatalf("streams opened by failing requests: %v", opened)
	}
	// Nothing is audited when no stream was opened.
	var n int
	if err := e.Store.Reader().QueryRow(`SELECT count(*) FROM audit_log WHERE action = 'container.logs'`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("audit rows = %d, want 0", n)
	}
}

// sse is one parsed server-sent event; a comment line has Event == ":".
type sse struct{ Event, Data string }

// openSSE starts a streaming request as the given role and returns the
// response plus a channel of parsed events. The channel is closed when the
// body ends. Event streams are outside what hubtest's Do validates, so the
// tests assert the headers and events themselves.
func (e *env) openSSE(t *testing.T, ctx context.Context, role auth.Role, path string) (*http.Response, <-chan sse) {
	t.Helper()
	return e.openSSEWith(t, ctx, path, http.Header{"Authorization": {"Bearer " + e.Token(role)}})
}

// openRaw sends a GET with the request headers given in full and returns
// the response with its body unread; the caller reads and closes it. Use it
// to read a refused request's error body: openSSEWith hands the body to its
// own reader goroutine, and a second reader would race with it.
func (e *env) openRaw(t *testing.T, ctx context.Context, path string, h http.Header) *http.Response {
	t.Helper()
	req, err := http.NewRequestWithContext(ctx, "GET", e.srv.URL+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header = h
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

// openSSEWith is openSSE with the request headers given in full. The body
// belongs to the returned channel's reader: do not read it yourself.
func (e *env) openSSEWith(t *testing.T, ctx context.Context, path string, h http.Header) (*http.Response, <-chan sse) {
	t.Helper()
	resp := e.openRaw(t, ctx, path, h)
	out := make(chan sse, 64)
	go func() {
		defer close(out)
		defer resp.Body.Close()
		sc := bufio.NewScanner(resp.Body)
		sc.Buffer(make([]byte, 0, 64<<10), 1<<20)
		var cur sse
		for sc.Scan() {
			line := sc.Text()
			switch {
			case strings.HasPrefix(line, ":"):
				out <- sse{Event: ":", Data: strings.TrimSpace(line[1:])}
			case strings.HasPrefix(line, "event: "):
				cur.Event = line[len("event: "):]
			case strings.HasPrefix(line, "data: "):
				cur.Data = line[len("data: "):]
			case line == "" && cur.Event != "":
				out <- cur
				cur = sse{}
			}
		}
	}()
	return resp, out
}

func next(t *testing.T, ch <-chan sse) (sse, bool) {
	t.Helper()
	select {
	case ev, ok := <-ch:
		return ev, ok
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for an SSE event")
		return sse{}, false
	}
}

func TestLogsStream(t *testing.T) {
	e := newEnv(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	path := fmt.Sprintf("/api/v1/devices/%d/containers/web/logs", e.device)
	resp, events := e.openSSE(t, ctx, auth.RoleOperator, path)
	if resp.StatusCode != 200 {
		t.Fatalf("status %d", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/event-stream") {
		t.Fatalf("Content-Type = %q", ct)
	}
	if cc := resp.Header.Get("Cache-Control"); cc != "no-cache" {
		t.Fatalf("Cache-Control = %q", cc)
	}

	ch := e.logs.stream(t)
	if opened, _ := e.logs.state(); len(opened) != 1 || opened[0] != fmt.Sprintf("%d/web/100/true", e.device) {
		t.Fatalf("OpenLog args = %v, want defaults tail=100 follow=true", opened)
	}

	type logData struct {
		TS   int64  `json:"ts"`
		Text string `json:"text"`
	}
	readLog := func() logData {
		ev, ok := next(t, events)
		if !ok || ev.Event != "log" {
			t.Fatalf("event = %+v ok=%v, want a log event", ev, ok)
		}
		var d logData
		if err := json.Unmarshal([]byte(ev.Data), &d); err != nil {
			t.Fatalf("log data %q: %v", ev.Data, err)
		}
		return d
	}

	ch <- ingest.LogEvent{Data: []byte("hello\nworld\n")}
	if d := readLog(); d.Text != "hello\nworld\n" || d.TS != hubtest.StartMS {
		t.Fatalf("log = %+v", d)
	}

	// A multi-byte character split across two chunks is reassembled.
	zhong := "中" // 3 bytes in UTF-8
	ch <- ingest.LogEvent{Data: []byte("a" + zhong[:2])}
	if d := readLog(); d.Text != "a" {
		t.Fatalf("log = %+v, want the incomplete character held back", d)
	}
	ch <- ingest.LogEvent{Data: []byte(zhong[2:] + "\n")}
	if d := readLog(); d.Text != zhong+"\n" {
		t.Fatalf("log = %+v", d)
	}

	// Invalid bytes never break the JSON.
	ch <- ingest.LogEvent{Data: []byte("bad\xff\xfe\n")}
	if d := readLog(); d.Text != "bad"+string(rune(0xFFFD))+"\n" { // one replacement character for the invalid run
		t.Fatalf("log = %q", d.Text)
	}

	// The final chunk may carry data and the reason.
	ch <- ingest.LogEvent{Data: []byte("bye\n"), EOF: true, Err: "time limit reached"}
	if d := readLog(); d.Text != "bye\n" {
		t.Fatalf("log = %+v", d)
	}
	ev, ok := next(t, events)
	if !ok || ev.Event != "eof" || ev.Data != `{"error":"time limit reached"}` {
		t.Fatalf("event = %+v", ev)
	}
	if _, ok := next(t, events); ok {
		t.Fatal("the response must end after eof")
	}
	eventually(t, func() bool { _, closed := e.logs.state(); return closed == 1 })

	// One audit entry per opened stream.
	var action, target, detail string
	eventually(t, func() bool {
		err := e.Store.Reader().QueryRow(
			`SELECT action, target, detail FROM audit_log WHERE action = 'container.logs'`).Scan(&action, &target, &detail)
		return err == nil
	})
	if target != fmt.Sprintf("device:%d", e.device) {
		t.Fatalf("audit target = %q", target)
	}
	var d struct {
		Container string `json:"container"`
		Tail      int    `json:"tail"`
		Follow    bool   `json:"follow"`
	}
	if err := json.Unmarshal([]byte(detail), &d); err != nil || d.Container != "web" || d.Tail != 100 || !d.Follow {
		t.Fatalf("audit detail = %s", detail)
	}
}

func TestLogsQueryParameters(t *testing.T) {
	e := newEnv(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	path := fmt.Sprintf("/api/v1/devices/%d/containers/my-app_1.web/logs?tail=0&follow=false", e.device)
	_, events := e.openSSE(t, ctx, auth.RoleOperator, path)
	ch := e.logs.stream(t)
	if opened, _ := e.logs.state(); opened[0] != fmt.Sprintf("%d/my-app_1.web/0/false", e.device) {
		t.Fatalf("OpenLog args = %v", opened)
	}
	close(ch) // the stream was ended without a final event
	if ev, ok := next(t, events); ok {
		t.Fatalf("unexpected event %+v", ev)
	}
}

func TestLogsClientDisconnectClosesStream(t *testing.T) {
	e := newEnv(t)
	ctx, cancel := context.WithCancel(context.Background())
	path := fmt.Sprintf("/api/v1/devices/%d/containers/web/logs", e.device)
	_, events := e.openSSE(t, ctx, auth.RoleOperator, path)
	ch := e.logs.stream(t)
	ch <- ingest.LogEvent{Data: []byte("x\n")}
	if ev, _ := next(t, events); ev.Event != "log" {
		t.Fatalf("event = %+v", ev)
	}
	cancel() // the browser goes away
	eventually(t, func() bool { _, closed := e.logs.state(); return closed == 1 })
}

func TestLogsKeepAlive(t *testing.T) {
	e := newEnv(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	path := fmt.Sprintf("/api/v1/devices/%d/containers/web/logs", e.device)
	_, events := e.openSSE(t, ctx, auth.RoleOperator, path)
	e.logs.stream(t)
	var got sse
	eventually(t, func() bool {
		e.Clock.Advance(20 * time.Second)
		select {
		case got = <-events:
			return true
		default:
			return false
		}
	})
	if got.Event != ":" || got.Data != "ping" {
		t.Fatalf("event = %+v, want a ': ping' comment", got)
	}
}

func TestSnapshotPublisher(t *testing.T) {
	bus := stream.NewBus()
	events, cancel := bus.Subscribe([]string{"device:7"})
	defer cancel()
	deep.SnapshotPublisher(bus)(7, "smart", 1790000000123)
	select {
	case ev := <-events:
		if ev.Topic != "device:7" || ev.Name != "snapshot" || string(ev.Data) != `{"kind":"smart","updated_at":1790000000123}` {
			t.Fatalf("event = %+v data=%s", ev, ev.Data)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no event published")
	}
}

func TestDeviceDetailHasCapabilities(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	path := fmt.Sprintf("/api/v1/devices/%d", e.device)

	// Do checks both responses against the device schema in openapi.yaml,
	// where capabilities is now a required array of strings.
	resp := e.Do(auth.RoleViewer, "GET", path, nil)
	if resp.Status != 200 {
		t.Fatalf("status %d: %s", resp.Status, resp.Body)
	}
	if !strings.Contains(string(resp.Body), `"capabilities":[]`) {
		t.Fatalf("a device that never connected must have \"capabilities\":[] — got %s", resp.Body)
	}

	if err := e.Store.SetDeviceCapabilities(ctx, e.device, []string{"snapshot.containers", "logs.container"}); err != nil {
		t.Fatal(err)
	}
	resp = e.Do(auth.RoleViewer, "GET", path, nil)
	if !strings.Contains(string(resp.Body), `"capabilities":["snapshot.containers","logs.container"]`) {
		t.Fatalf("capabilities missing: %s", resp.Body)
	}
}

// A read-scope API token never opens a log stream, even though its user is
// an administrator (user decision D3).
func TestLogsRefuseReadOnlyToken(t *testing.T) {
	e := newEnv(t)
	path := fmt.Sprintf("/api/v1/devices/%d/containers/web/logs", e.device)
	resp := e.Do(hubtest.ReadOnly, "GET", path, nil)
	if resp.Status != 403 || resp.ErrorCode() != "read_only_token" {
		t.Fatalf("read-only token: %d %s, want 403 read_only_token", resp.Status, resp.Body)
	}
	// The same user's write token may.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if resp, _ := e.openSSE(t, ctx, auth.RoleAdmin, path); resp.StatusCode != 200 {
		t.Fatalf("write token: status %d, want 200", resp.StatusCode)
	}
	if opened, _ := e.logs.state(); len(opened) != 1 {
		t.Fatalf("opened = %v, want only the write token's stream", opened)
	}
}

// The credentials are checked again at every keep-alive: once they no
// longer allow the stream it ends with an eof instead of a ping, and the
// agent stream is closed.
func TestLogsRecheckEndsStream(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		name   string
		revoke func(e *env)
	}{
		{"user disabled", func(e *env) {
			disabled := true
			if err := e.Store.UpdateUserAdmin(ctx, e.UserID(auth.RoleOperator), nil, &disabled); err != nil {
				t.Fatal(err)
			}
		}},
		{"role lowered to viewer", func(e *env) {
			viewer := string(auth.RoleViewer)
			if err := e.Store.UpdateUserAdmin(ctx, e.UserID(auth.RoleOperator), &viewer, nil); err != nil {
				t.Fatal(err)
			}
		}},
		{"token deleted", func(e *env) {
			toks, err := e.Store.ListAPITokens(ctx, e.UserID(auth.RoleOperator))
			if err != nil || len(toks) != 1 {
				t.Fatalf("tokens = %v, %v", toks, err)
			}
			if err := e.Store.DeleteAPIToken(ctx, e.UserID(auth.RoleOperator), toks[0].ID); err != nil {
				t.Fatal(err)
			}
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t)
			sctx, cancel := context.WithCancel(ctx)
			defer cancel()
			path := fmt.Sprintf("/api/v1/devices/%d/containers/web/logs", e.device)
			_, events := e.openSSE(t, sctx, auth.RoleOperator, path)
			e.logs.stream(t)
			c.revoke(e)
			eventually(t, func() bool {
				e.Clock.Advance(20 * time.Second)
				select {
				case ev, ok := <-events:
					if !ok || ev.Event != "eof" || ev.Data != `{"error":"credentials no longer valid"}` {
						t.Fatalf("event %+v ok=%v after the credentials were revoked, want the eof", ev, ok)
					}
					if _, ok := next(t, events); ok {
						t.Fatal("the response must end after eof")
					}
					return true
				default:
					return false
				}
			})
			eventually(t, func() bool { _, closed := e.logs.state(); return closed == 1 })
		})
	}
}

// Shutdown ends open streams with an eof, and a stream requested afterwards
// ends at once without reaching the agent.
func TestLogsShutdown(t *testing.T) {
	e := newEnv(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	path := fmt.Sprintf("/api/v1/devices/%d/containers/web/logs", e.device)
	_, events := e.openSSE(t, ctx, auth.RoleOperator, path)
	e.logs.stream(t)
	e.svc.Shutdown()
	ev, ok := next(t, events)
	if !ok || ev.Event != "eof" || ev.Data != `{"error":"hub shutting down"}` {
		t.Fatalf("event = %+v ok=%v", ev, ok)
	}
	if _, ok := next(t, events); ok {
		t.Fatal("the response must end after eof")
	}
	eventually(t, func() bool { _, closed := e.logs.state(); return closed == 1 })

	resp, events := e.openSSE(t, ctx, auth.RoleOperator, path)
	if resp.StatusCode != 200 {
		t.Fatalf("after shutdown: status %d", resp.StatusCode)
	}
	if ev, ok := next(t, events); !ok || ev.Event != "eof" || ev.Data != `{"error":"hub shutting down"}` {
		t.Fatalf("after shutdown: event = %+v ok=%v", ev, ok)
	}
	if opened, _ := e.logs.state(); len(opened) != 1 {
		t.Fatalf("opened = %v: the agent was asked after shutdown", opened)
	}
	e.svc.Shutdown() // a second call is harmless
}

// Snapshot routes never serve the inventory rows that share the table.
func TestSnapshotEndpointHidesInventory(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	for _, kind := range []string{"hardware", "netinfo"} {
		if err := e.Store.SaveInventory(ctx, e.device, kind, []byte(`{"x":1}`)); err != nil {
			t.Fatal(err)
		}
		path := fmt.Sprintf("/api/v1/devices/%d/snapshots/%s", e.device, kind)
		if resp := e.Do(auth.RoleViewer, "GET", path, nil); resp.Status != 400 || resp.ErrorCode() != "bad_request" {
			t.Errorf("GET %s -> %d %s, want 400 bad_request", path, resp.Status, resp.Body)
		}
	}
}

// PATCH answers with the device including its capabilities.
func TestPatchDeviceHasCapabilities(t *testing.T) {
	e := newEnv(t)
	if err := e.Store.SetDeviceCapabilities(context.Background(), e.device, []string{"logs.container"}); err != nil {
		t.Fatal(err)
	}
	resp := e.Do(auth.RoleOperator, "PATCH", fmt.Sprintf("/api/v1/devices/%d", e.device), map[string]any{"note": "x"})
	if resp.Status != 200 || !strings.Contains(string(resp.Body), `"capabilities":["logs.container"]`) {
		t.Fatalf("PATCH: %d %s", resp.Status, resp.Body)
	}
}

// session signs the user of role in and returns the session cookie header.
func (e *env) session(t *testing.T, role auth.Role) (cookie, hash string) {
	t.Helper()
	id, _, err := auth.NewService(e.Store, e.Secret, e.Clock).CreateSession(context.Background(), e.UserID(role), "", "")
	if err != nil {
		t.Fatal(err)
	}
	return auth.SessionCookie + "=" + id, auth.HashSessionID(id)
}

// With a session cookie the stream opens only for the panel's own
// EventSource. A link opened from another site is a top-level navigation:
// it must not ask the agent for logs, audit in the operator's name or take
// an agent slot.
func TestLogsCookieNeedsEventSource(t *testing.T) {
	e := newEnv(t)
	cookie, _ := e.session(t, auth.RoleOperator)
	path := fmt.Sprintf("/api/v1/devices/%d/containers/web/logs", e.device)
	refused := []http.Header{
		{"Accept": {"text/html,application/xhtml+xml,*/*;q=0.8"}, "Sec-Fetch-Site": {"cross-site"}, "Sec-Fetch-Mode": {"navigate"}},
		{"Accept": {"text/html"}},
		{},
		{"Accept": {"*/*"}, "Sec-Fetch-Site": {"same-origin"}},
		{"Accept": {"text/event-stream"}, "Sec-Fetch-Site": {"cross-site"}},
		{"Accept": {"text/event-stream"}, "Sec-Fetch-Site": {"same-site"}},
		{"Accept": {"text/event-stream"}, "Sec-Fetch-Site": {"none"}},
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	for _, h := range refused {
		h.Set("Cookie", cookie)
		resp, _ := e.openSSEWith(t, ctx, path, h)
		if resp.StatusCode != 403 || !strings.HasPrefix(resp.Header.Get("Content-Type"), "application/json") {
			t.Errorf("headers %v: status %d %q, want a JSON 403", h, resp.StatusCode, resp.Header.Get("Content-Type"))
		}
	}
	if opened, _ := e.logs.state(); len(opened) != 0 {
		t.Fatalf("streams opened by refused requests: %v", opened)
	}
	var n int
	if err := e.Store.Reader().QueryRow(`SELECT count(*) FROM audit_log WHERE action = 'container.logs'`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("audit rows = %d (%v), want 0", n, err)
	}

	// The error body names the reason.
	req, _ := http.NewRequest("GET", e.srv.URL+path, nil)
	req.Header.Set("Cookie", cookie)
	req.Header.Set("Accept", "text/html")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	var body struct {
		Error struct{ Code string } `json:"error"`
	}
	err = json.NewDecoder(resp.Body).Decode(&body)
	resp.Body.Close()
	if err != nil || body.Error.Code != "event_stream_required" {
		t.Fatalf("error code = %q (%v), want event_stream_required", body.Error.Code, err)
	}

	// What EventSource sends is accepted, with or without Sec-Fetch-Site.
	for _, h := range []http.Header{
		{"Accept": {"text/event-stream"}, "Sec-Fetch-Site": {"same-origin"}},
		{"Accept": {"text/event-stream"}},
	} {
		h.Set("Cookie", cookie)
		sctx, stop := context.WithCancel(ctx)
		resp, _ := e.openSSEWith(t, sctx, path, h)
		if resp.StatusCode != 200 {
			t.Errorf("headers %v: status %d, want 200", h, resp.StatusCode)
		}
		stop()
	}
}

// A stream opened with a session cookie is rechecked through the cookie:
// it keeps going while the session is valid and ends with an eof once the
// session is gone (logout, revocation).
func TestLogsOverSessionCookie(t *testing.T) {
	e := newEnv(t)
	cookie, hash := e.session(t, auth.RoleOperator)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	path := fmt.Sprintf("/api/v1/devices/%d/containers/web/logs", e.device)
	resp, events := e.openSSEWith(t, ctx, path, http.Header{
		"Cookie": {cookie}, "Accept": {"text/event-stream"}, "Sec-Fetch-Site": {"same-origin"},
	})
	if resp.StatusCode != 200 {
		t.Fatalf("status %d", resp.StatusCode)
	}
	ch := e.logs.stream(t)
	ch <- ingest.LogEvent{Data: []byte("x\n")}
	if ev, _ := next(t, events); ev.Event != "log" {
		t.Fatalf("event = %+v", ev)
	}

	// The session is still valid: the keep-alive goes out.
	var got sse
	eventually(t, func() bool {
		e.Clock.Advance(20 * time.Second)
		select {
		case got = <-events:
			return true
		default:
			return false
		}
	})
	if got.Event != ":" || got.Data != "ping" {
		t.Fatalf("event = %+v, want a ': ping' comment", got)
	}

	// Signed out: the next keep-alive ends the stream. A ping from a tick
	// handled before the sign-out may still be on its way; skip it.
	if err := e.Store.DeleteSession(context.Background(), hash); err != nil {
		t.Fatal(err)
	}
	eventually(t, func() bool {
		e.Clock.Advance(20 * time.Second)
		select {
		case got = <-events:
			return got.Event != ":"
		default:
			return false
		}
	})
	if got.Event != "eof" || got.Data != `{"error":"credentials no longer valid"}` {
		t.Fatalf("event = %+v, want the eof", got)
	}
	if _, ok := next(t, events); ok {
		t.Fatal("the response must end after eof")
	}
	eventually(t, func() bool { _, closed := e.logs.state(); return closed == 1 })
}
