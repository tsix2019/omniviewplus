package deep_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/deep"
	"github.com/tsix2019/omniviewplus/hub/hubtest"
	"github.com/tsix2019/omniviewplus/hub/ingest"
	"github.com/tsix2019/omniviewplus/hub/store"
)

func journalPath(e *env, query string) string {
	return fmt.Sprintf("/api/v1/devices/%d/logs/journal%s", e.device, query)
}

func journalAuditCount(t *testing.T, e *env) int {
	t.Helper()
	var n int
	if err := e.Store.Reader().QueryRow(`SELECT count(*) FROM audit_log WHERE action = 'journal.logs'`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// readEntry reads the next event, which must be a journal "log" event.
func readEntry(t *testing.T, events <-chan sse) deep.JournalEntry {
	t.Helper()
	ev, ok := next(t, events)
	if !ok || ev.Event != "log" {
		t.Fatalf("event = %+v ok=%v, want a log event", ev, ok)
	}
	var je deep.JournalEntry
	if err := json.Unmarshal([]byte(ev.Data), &je); err != nil {
		t.Fatalf("log data %q: %v", ev.Data, err)
	}
	return je
}

func TestJournalRequiresOperator(t *testing.T) {
	e := newEnv(t)
	path := journalPath(e, "")
	if resp := e.Do(auth.RoleViewer, "GET", path, nil); resp.Status != 403 {
		t.Fatalf("viewer: status %d (%s), want 403", resp.Status, resp.Body)
	}
	if resp := e.Do(hubtest.Anonymous, "GET", path, nil); resp.Status != 401 {
		t.Fatalf("anonymous: status %d, want 401", resp.Status)
	}
	if opened, _ := e.logs.state(); len(opened) != 0 {
		t.Fatalf("opened without permission: %v", opened)
	}
}

func TestJournalRequestErrors(t *testing.T) {
	e := newEnv(t)
	base := journalPath(e, "")
	cases := []struct {
		path   string
		open   error
		status int
		code   string
	}{
		{base + "?unit=-f", nil, 400, "bad_request"},
		{base + "?unit=a%3Brm%20-rf", nil, 400, "bad_request"},
		{base + "?unit=nginx*", nil, 400, "bad_request"},
		{base + "?unit=a%2Fb", nil, 400, "bad_request"},
		{base + "?unit=" + strings.Repeat("a", 256), nil, 400, "bad_request"},
		{base + "?priority=loud", nil, 400, "bad_request"},
		{base + "?priority=3", nil, 400, "bad_request"},
		{base + "?priority=-p", nil, 400, "bad_request"},
		{base + "?tail=1001", nil, 400, "bad_request"},
		{base + "?tail=-1", nil, 400, "bad_request"},
		{base + "?follow=maybe", nil, 400, "bad_request"},
		{"/api/v1/devices/99999/logs/journal", nil, 404, "not_found"},
		{"/api/v1/devices/01/logs/journal", nil, 404, "not_found"},
		{"/api/v1/devices/+1/logs/journal", nil, 404, "not_found"},
		{base, ingest.ErrNoCapability, 409, "capability_missing"},
		{base, ingest.ErrAgentOffline, 409, "agent_offline"},
		{base, ingest.ErrTooManyStreams, 429, "too_many_streams"},
		{base, ingest.ErrInvalidLogRequest, 400, "bad_request"},
		{base, store.ErrNotFound, 404, "not_found"},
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
	if n := journalAuditCount(t, e); n != 0 {
		t.Fatalf("audit rows = %d, want 0", n)
	}
	// The hint for a missing capability names the switch.
	e.logs.mu.Lock()
	e.logs.err = ingest.ErrNoCapability
	e.logs.mu.Unlock()
	if resp := e.Do(auth.RoleOperator, "GET", base, nil); !strings.Contains(string(resp.Body), "OVP_SYSTEM_LOGS") {
		t.Fatalf("capability_missing message does not mention OVP_SYSTEM_LOGS: %s", resp.Body)
	}
}

// System logs are as sensitive as container logs: a read-scope token never
// opens them (D3).
func TestJournalRefusesReadOnlyToken(t *testing.T) {
	e := newEnv(t)
	resp := e.Do(hubtest.ReadOnly, "GET", journalPath(e, ""), nil)
	if resp.Status != 403 || resp.ErrorCode() != "read_only_token" || !strings.Contains(string(resp.Body), "system logs") {
		t.Fatalf("read-only token: %d %s, want 403 read_only_token about system logs", resp.Status, resp.Body)
	}
	if opened, _ := e.logs.state(); len(opened) != 0 {
		t.Fatalf("opened = %v", opened)
	}
}

// With a session cookie only the panel's EventSource opens the stream.
func TestJournalCookieNeedsEventSource(t *testing.T) {
	e := newEnv(t)
	cookie, _ := e.session(t, auth.RoleOperator)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	for _, h := range []http.Header{
		{"Accept": {"text/html"}, "Sec-Fetch-Site": {"cross-site"}, "Sec-Fetch-Mode": {"navigate"}},
		{"Accept": {"text/event-stream"}, "Sec-Fetch-Site": {"same-site"}},
	} {
		h.Set("Cookie", cookie)
		// openRaw, not openSSEWith: the body is read here, by one reader only.
		resp := e.openRaw(t, ctx, journalPath(e, ""), h)
		var body struct {
			Error struct{ Code string } `json:"error"`
		}
		err := json.NewDecoder(resp.Body).Decode(&body)
		resp.Body.Close()
		if resp.StatusCode != 403 || err != nil || body.Error.Code != "event_stream_required" {
			t.Errorf("headers %v: status %d code %q (%v), want 403 event_stream_required", h, resp.StatusCode, body.Error.Code, err)
		}
	}
	if opened, _ := e.logs.state(); len(opened) != 0 {
		t.Fatalf("streams opened by refused requests: %v", opened)
	}
	resp, _ := e.openSSEWith(t, ctx, journalPath(e, ""), http.Header{
		"Cookie": {cookie}, "Accept": {"text/event-stream"}, "Sec-Fetch-Site": {"same-origin"},
	})
	if resp.StatusCode != 200 {
		t.Fatalf("EventSource request: status %d, want 200", resp.StatusCode)
	}
}

func TestJournalStream(t *testing.T) {
	e := newEnv(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	resp, events := e.openSSE(t, ctx, auth.RoleOperator, journalPath(e, "?unit=nginx.service&priority=err&tail=50"))
	if resp.StatusCode != 200 || !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") {
		t.Fatalf("status %d, Content-Type %q", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	ch := e.logs.stream(t)
	if opened, _ := e.logs.state(); len(opened) != 1 || opened[0] != fmt.Sprintf("%d/journal/nginx.service/err/50/true", e.device) {
		t.Fatalf("OpenJournalLog args = %v", opened)
	}

	// Two entries in one chunk: two events.
	ch <- ingest.LogEvent{Data: []byte(
		`{"ts":1790000000123,"unit":"nginx.service","priority":"err","text":"a"}` + "\n" +
			`{"ts":1790000000124,"unit":"nginx.service","priority":"crit","text":"b"}` + "\n")}
	if je := readEntry(t, events); je != (deep.JournalEntry{TS: 1790000000123, Unit: "nginx.service", Priority: "err", Text: "a"}) {
		t.Fatalf("entry = %+v", je)
	}
	if je := readEntry(t, events); je.Text != "b" || je.Priority != "crit" {
		t.Fatalf("entry = %+v", je)
	}

	// An entry split across chunks, preceded by a damaged line that is skipped.
	ch <- ingest.LogEvent{Data: []byte("{broken\n" + `{"ts":1790000000200,"unit":"ngi`)}
	ch <- ingest.LogEvent{Data: []byte(`nx.service","priority":"err","text":"joined"}` + "\n")}
	if je := readEntry(t, events); je.Text != "joined" || je.Unit != "nginx.service" {
		t.Fatalf("entry = %+v", je)
	}

	// Fields are cleaned again on the hub: unknown priority, missing time,
	// control and bidi characters; CRLF becomes LF, tabs stay.
	ch <- ingest.LogEvent{Data: []byte(`{"ts":0,"unit":"x\ny\u202e","priority":"LOUD","text":"a\u001bb\u0007c\td\u2066\r\ne"}` + "\n")}
	if je := readEntry(t, events); je != (deep.JournalEntry{TS: hubtest.StartMS, Unit: "x y", Priority: "info", Text: "abc\td\ne"}) {
		t.Fatalf("entry = %+v", je)
	}

	// A text over 8 KiB is cut and marked.
	long := strings.Repeat("é", 5000) // 10000 bytes
	ch <- ingest.LogEvent{Data: []byte(`{"ts":1,"unit":"u","priority":"info","text":"` + long + `"}` + "\n")}
	if je := readEntry(t, events); len(je.Text) != 8192+len("…") || !strings.HasSuffix(je.Text, "é…") {
		t.Fatalf("long text: %d bytes, ends %q", len(je.Text), je.Text[len(je.Text)-8:])
	}

	// The last entry may arrive without a newline together with EOF.
	ch <- ingest.LogEvent{Data: []byte(`{"ts":1790000000300,"unit":"","priority":"err","text":"last"}`), EOF: true, Err: "time limit reached"}
	if je := readEntry(t, events); je.Text != "last" {
		t.Fatalf("entry = %+v", je)
	}
	ev, ok := next(t, events)
	if !ok || ev.Event != "eof" || ev.Data != `{"error":"time limit reached"}` {
		t.Fatalf("event = %+v", ev)
	}
	if _, ok := next(t, events); ok {
		t.Fatal("the response must end after eof")
	}
	eventually(t, func() bool { _, closed := e.logs.state(); return closed == 1 })

	var target, detail string
	eventually(t, func() bool {
		return e.Store.Reader().QueryRow(
			`SELECT target, detail FROM audit_log WHERE action = 'journal.logs'`).Scan(&target, &detail) == nil
	})
	var d struct {
		Unit     string `json:"unit"`
		Priority string `json:"priority"`
		Tail     int    `json:"tail"`
		Follow   bool   `json:"follow"`
	}
	if err := json.Unmarshal([]byte(detail), &d); err != nil || target != fmt.Sprintf("device:%d", e.device) ||
		d.Unit != "nginx.service" || d.Priority != "err" || d.Tail != 50 || !d.Follow {
		t.Fatalf("audit target %q detail %s", target, detail)
	}
	if n := journalAuditCount(t, e); n != 1 {
		t.Fatalf("audit rows = %d, want 1", n)
	}
}

func TestJournalDefaultsAndOversizedLine(t *testing.T) {
	e := newEnv(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	_, events := e.openSSE(t, ctx, auth.RoleOperator, journalPath(e, ""))
	ch := e.logs.stream(t)
	if opened, _ := e.logs.state(); opened[0] != fmt.Sprintf("%d/journal///100/true", e.device) {
		t.Fatalf("OpenJournalLog args = %v, want defaults", opened)
	}
	// A line over 64 KiB is dropped as a whole, the next one still arrives.
	huge := `{"ts":1,"unit":"u","priority":"info","text":"` + strings.Repeat("x", 70<<10) + `"}` + "\n"
	ch <- ingest.LogEvent{Data: []byte(huge[:40<<10])}
	ch <- ingest.LogEvent{Data: []byte(huge[40<<10:] + `{"ts":2,"unit":"u","priority":"info","text":"small"}` + "\n")}
	if je := readEntry(t, events); je.Text != "small" {
		t.Fatalf("entry = %+v", je)
	}
}

// The agent's refusal (system logs off, a build without journalctl, no
// read access) ends the stream with its text as the eof reason, which the
// panel shows as it is.
func TestJournalAgentRefusalReachesViewer(t *testing.T) {
	for _, reason := range []string{
		"system logs are disabled",
		"system logs are not available in this build (needs the full Linux agent)",
		"system logs are unavailable: the agent user may not read the system journal (it needs the systemd-journal group: re-run the install script with --enable-journal)",
	} {
		e := newEnv(t)
		ctx, cancel := context.WithCancel(context.Background())
		_, events := e.openSSE(t, ctx, auth.RoleOperator, journalPath(e, "?follow=false&tail=0"))
		ch := e.logs.stream(t)
		ch <- ingest.LogEvent{EOF: true, Err: reason}
		ev, ok := next(t, events)
		var d struct {
			Error string `json:"error"`
		}
		if !ok || ev.Event != "eof" || json.Unmarshal([]byte(ev.Data), &d) != nil || d.Error != reason {
			t.Fatalf("event = %+v ok=%v, want eof with %q", ev, ok, reason)
		}
		if _, ok := next(t, events); ok {
			t.Fatal("the response must end after eof")
		}
		cancel()
	}
}

func TestJournalClientDisconnectClosesStream(t *testing.T) {
	e := newEnv(t)
	ctx, cancel := context.WithCancel(context.Background())
	_, events := e.openSSE(t, ctx, auth.RoleOperator, journalPath(e, "?follow=1"))
	ch := e.logs.stream(t)
	ch <- ingest.LogEvent{Data: []byte(`{"ts":1,"unit":"u","priority":"info","text":"x"}` + "\n")}
	if ev, _ := next(t, events); ev.Event != "log" {
		t.Fatalf("event = %+v", ev)
	}
	cancel()
	eventually(t, func() bool { _, closed := e.logs.state(); return closed == 1 })
}

// The keep-alive re-checks the credentials, as for container logs.
func TestJournalRecheckEndsStream(t *testing.T) {
	e := newEnv(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	_, events := e.openSSE(t, ctx, auth.RoleOperator, journalPath(e, ""))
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

	toks, err := e.Store.ListAPITokens(ctx, e.UserID(auth.RoleOperator))
	if err != nil || len(toks) != 1 {
		t.Fatalf("tokens = %v, %v", toks, err)
	}
	if err := e.Store.DeleteAPIToken(ctx, e.UserID(auth.RoleOperator), toks[0].ID); err != nil {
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
	eventually(t, func() bool { _, closed := e.logs.state(); return closed == 1 })
}

// Shutdown ends an open journal stream, and one requested afterwards ends at
// once without reaching the agent.
func TestJournalShutdown(t *testing.T) {
	e := newEnv(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	_, events := e.openSSE(t, ctx, auth.RoleOperator, journalPath(e, ""))
	e.logs.stream(t)
	e.svc.Shutdown()
	if ev, ok := next(t, events); !ok || ev.Event != "eof" || ev.Data != `{"error":"hub shutting down"}` {
		t.Fatalf("event = %+v ok=%v", ev, ok)
	}
	eventually(t, func() bool { _, closed := e.logs.state(); return closed == 1 })

	_, events = e.openSSE(t, ctx, auth.RoleOperator, journalPath(e, ""))
	if ev, ok := next(t, events); !ok || ev.Event != "eof" || ev.Data != `{"error":"hub shutting down"}` {
		t.Fatalf("after shutdown: event = %+v ok=%v", ev, ok)
	}
	if opened, _ := e.logs.state(); len(opened) != 1 {
		t.Fatalf("opened = %v: the agent was asked after shutdown", opened)
	}
}
