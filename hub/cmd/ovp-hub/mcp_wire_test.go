package main

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/getkin/kin-openapi/openapi3"

	"github.com/tsix2019/omniviewplus/hub/api"
	"github.com/tsix2019/omniviewplus/hub/attention"
	"github.com/tsix2019/omniviewplus/hub/hubtest"
	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/clock"
	"github.com/tsix2019/omniviewplus/proto/meta"
)

// mcpPost sends one JSON-RPC message to /mcp as an MCP client does.
func mcpPost(t *testing.T, base, token, body string, hdr map[string]string) (int, string) {
	t.Helper()
	req, err := http.NewRequest("POST", base+"/mcp", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	resp, err := (&http.Client{Timeout: waitTimeout}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, strings.TrimSpace(string(b))
}

// setUpMCP creates the administrator, turns MCP on through the admin route
// and returns a read-scope personal API token.
func setUpMCP(t *testing.T, dir, base string) string {
	t.Helper()
	jar, _ := cookiejar.New(nil)
	c := &http.Client{Jar: jar, Timeout: waitTimeout}
	if code, body := send(t, c, base, "POST", "/api/v1/setup", setupJSON(t, dir)); code != 201 {
		t.Fatalf("POST /api/v1/setup = %d %s", code, body)
	}
	if code, body := send(t, c, base, "GET", "/api/v1/system/mcp", ""); code != 200 || !strings.Contains(body, `"enabled":false`) {
		t.Fatalf("GET /api/v1/system/mcp = %d %s; want enabled false", code, body)
	}
	if code, body := send(t, c, base, "PUT", "/api/v1/system/mcp", `{"enabled":true}`); code != 200 || !strings.Contains(body, `"enabled":true`) {
		t.Fatalf("PUT /api/v1/system/mcp = %d %s", code, body)
	}
	code, body := send(t, c, base, "POST", "/api/v1/me/tokens", `{"name":"claude","scope":"read"}`)
	if code != 201 {
		t.Fatalf("POST /api/v1/me/tokens = %d %s", code, body)
	}
	var created struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal([]byte(body), &created); err != nil || !strings.HasPrefix(created.Token, "ovp_pat_") {
		t.Fatalf("token response %s: %v", body, err)
	}
	return created.Token
}

// Off by default: /mcp reaches hub/mcpserver, which answers 404
// mcp_disabled, for every method.
func TestServeMountsMCPDisabled(t *testing.T) {
	s := startServe(t, filepath.Join(t.TempDir(), "data"))
	for _, method := range []string{"POST", "GET", "DELETE"} {
		req, err := http.NewRequest(method, "http://"+s.addr+"/mcp", strings.NewReader(`{}`))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		// mcp_disabled (not the panel's page or the API's plain 404) proves
		// that /mcp reaches hub/mcpserver and that it is off by default.
		if resp.StatusCode != 404 || !strings.Contains(string(body), `"mcp_disabled"`) {
			t.Fatalf("%s /mcp = %d %s", method, resp.StatusCode, body)
		}
	}
	if code := s.stop(t); code != 0 {
		t.Fatalf("serve exited with code %d:\n%s", code, s.logs.String())
	}
}

// Enabled by an admin through the real serve wiring, /mcp takes a read-scope
// personal API token (which a.api would refuse on a POST) and offers the
// seven tools; requests without a token, or from another site, are refused.
func TestServeMCPEndToEnd(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	s := startServe(t, dir)
	base := "http://" + s.addr
	token := setUpMCP(t, dir, base)

	initialize := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"test","version":"1"}}}`
	if code, body := mcpPost(t, base, "", initialize, nil); code != 401 {
		t.Fatalf("POST /mcp without a token = %d %s; want 401", code, body)
	}
	if code, body := mcpPost(t, base, token, initialize, map[string]string{"Origin": "https://evil.example"}); code != 403 || !strings.Contains(body, `"forbidden_origin"`) {
		t.Fatalf("POST /mcp from another site = %d %s; want 403 forbidden_origin", code, body)
	}
	code, body := mcpPost(t, base, token, initialize, nil)
	if code != 200 || !strings.Contains(body, `"name":"omniviewplus"`) || !strings.Contains(body, `"protocolVersion":"2025-06-18"`) {
		t.Fatalf("initialize = %d %s", code, body)
	}

	code, body = mcpPost(t, base, token, `{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{}}`,
		map[string]string{"Mcp-Protocol-Version": "2025-06-18"})
	if code != 200 {
		t.Fatalf("tools/list = %d %s", code, body)
	}
	var list struct {
		Result struct {
			Tools []struct {
				Name string `json:"name"`
			} `json:"tools"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(body), &list); err != nil {
		t.Fatalf("tools/list body %s: %v", body, err)
	}
	var names []string
	for _, tool := range list.Result.Tools {
		names = append(names, tool.Name)
	}
	sort.Strings(names)
	want := "get_attention get_device list_alerts list_devices list_metrics list_probes query_metric"
	if got := strings.Join(names, " "); got != want {
		t.Fatalf("tools = %s\nwant    %s", got, want)
	}

	// get_attention reads the needs-attention list of the running hub.
	code, body = mcpPost(t, base, token, `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"get_attention","arguments":{}}}`,
		map[string]string{"Mcp-Protocol-Version": "2025-06-18"})
	if code != 200 || !strings.Contains(body, `"result"`) || strings.Contains(body, `"isError":true`) {
		t.Fatalf("get_attention = %d %s", code, body)
	}

	if code := s.stop(t); code != 0 {
		t.Fatalf("serve exited with code %d:\n%s", code, s.logs.String())
	}
}

// A subscriptions/listen request (protocol 2026-07-28) holds its response
// open as an event stream; shutdown ends it instead of waiting out the
// grace period for it.
func TestServeShutdownEndsMCPStreams(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	s := startServe(t, dir)
	base := "http://" + s.addr
	token := setUpMCP(t, dir, base)

	const version = "2026-07-28"
	listen := `{"jsonrpc":"2.0","id":7,"method":"subscriptions/listen","params":{"_meta":{` +
		`"io.modelcontextprotocol/protocolVersion":"` + version + `",` +
		`"io.modelcontextprotocol/clientInfo":{"name":"test","version":"1"},` +
		`"io.modelcontextprotocol/clientCapabilities":{}},` +
		`"notifications":{"toolsListChanged":true}}}`
	req, err := http.NewRequest("POST", base+"/mcp", strings.NewReader(listen))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Mcp-Protocol-Version", version)
	req.Header.Set("Mcp-Method", "subscriptions/listen")
	resp, err := (&http.Client{}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 || !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") {
		b, _ := io.ReadAll(resp.Body)
		t.Fatalf("subscriptions/listen = %d %q %s", resp.StatusCode, resp.Header.Get("Content-Type"), b)
	}
	// The acknowledgement shows the stream is open and subscribed.
	rd := bufio.NewReader(resp.Body)
	for {
		line, err := rd.ReadString('\n')
		if err != nil {
			t.Fatalf("listen stream ended before its acknowledgement: %v", err)
		}
		if strings.Contains(line, "notifications/subscriptions/acknowledged") {
			if !strings.Contains(line, `"toolsListChanged":true`) {
				t.Fatalf("acknowledgement %s; want toolsListChanged (else the stream would not stay open)", line)
			}
			break
		}
	}

	start := time.Now()
	if code := s.stop(t); code != 0 {
		t.Fatalf("serve exited with code %d:\n%s", code, s.logs.String())
	}
	if took := time.Since(start); took >= shutdownGrace {
		t.Fatalf("shutdown took %v; the listen stream held it for the grace period\n%s", took, s.logs.String())
	}
	if strings.Contains(s.logs.String(), "did not finish in time") {
		t.Fatalf("shutdown waited for the listen stream:\n%s", s.logs.String())
	}
	if _, err := io.Copy(io.Discard, rd); err != nil {
		t.Logf("listen stream after shutdown: %v", err)
	}
}

// The MCP settings routes are registered through serve, admin only, as
// openapi.yaml describes them; /mcp itself is not an api.Server route.
func TestServeRegistersMCPSettingsAsDescribed(t *testing.T) {
	routes := make(chan []api.Route, 1)
	testOnAPI = func(s *api.Server) { routes <- s.Routes() }
	t.Cleanup(func() { testOnAPI = nil })
	s := startServe(t, filepath.Join(t.TempDir(), "data"))
	registered := <-routes
	if code := s.stop(t); code != 0 {
		t.Fatalf("serve exited with code %d:\n%s", code, s.logs.String())
	}

	doc, err := openapi3.NewLoader().LoadFromFile(hubtest.SpecPath())
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]bool{}
	for _, rt := range registered {
		method, path, _ := strings.Cut(rt.Pattern, " ")
		if path == "/mcp" {
			t.Errorf("%s is registered on api.Server, which refuses POSTs with read-scope tokens", rt.Pattern)
		}
		if path != "/api/v1/system/mcp" {
			continue
		}
		found[rt.Pattern] = true
		item := doc.Paths.Value(path)
		if item == nil || item.GetOperation(method) == nil {
			t.Errorf("%s is not described in proto/openapi.yaml", rt.Pattern)
			continue
		}
		op := item.GetOperation(method)
		public := op.Security != nil && len(*op.Security) == 0
		role, _ := op.Extensions["x-min-role"].(string)
		if rt.Public || public || string(rt.Min) != "admin" || role != "admin" {
			t.Errorf("%s: code says public=%v min=%q, openapi.yaml says public=%v x-min-role=%q; want admin only",
				rt.Pattern, rt.Public, rt.Min, public, role)
		}
	}
	for _, p := range []string{"GET /api/v1/system/mcp", "PUT /api/v1/system/mcp"} {
		if !found[p] {
			t.Errorf("%s is not registered", p)
		}
	}
}

func TestMCPAttentionAdapter(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "ovp.db"), clock.Real())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	clk := clock.NewFake(time.UnixMilli(1_790_000_000_000))
	fn := mcpAttention(attention.New(st, clk, meta.Version, nil))
	items, at, err := fn(ctx)
	if err != nil || items == nil || at != 1_790_000_000_000 {
		t.Fatalf("items = %#v, at = %d, err = %v", items, at, err)
	}
}

// Shutdown cancels only requests whose response became an event stream,
// including one that becomes a stream after shutdown began; plain JSON
// responses are left for srv.Shutdown to wait for.
func TestMCPStreamsEndOnlyEventStreams(t *testing.T) {
	s := newMCPStreams()
	started := make(chan struct{}, 3)
	release := make(chan struct{})
	h := s.Wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", r.URL.Query().Get("ct"))
		w.WriteHeader(200)
		started <- struct{}{}
		select {
		case <-r.Context().Done():
			io.WriteString(w, "cancelled")
		case <-release:
			if r.Context().Err() != nil {
				io.WriteString(w, "cancelled")
			} else {
				io.WriteString(w, "finished")
			}
		}
	}))
	serve := func(ct string) <-chan string {
		out := make(chan string, 1)
		go func() {
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest("POST", "/mcp?ct="+url.QueryEscape(ct), nil))
			out <- rec.Body.String()
		}()
		return out
	}
	wait := func(c <-chan string) string {
		t.Helper()
		select {
		case v := <-c:
			return v
		case <-time.After(waitTimeout):
			t.Fatal("the request did not end")
			return ""
		}
	}

	plain := serve("application/json")
	stream := serve("text/event-stream")
	<-started
	<-started
	s.Shutdown()
	if got := wait(stream); got != "cancelled" {
		t.Fatalf("event stream at shutdown: %q; want it cancelled", got)
	}
	if got := wait(serve("text/event-stream")); got != "cancelled" {
		t.Fatalf("event stream started after shutdown: %q; want it cancelled", got)
	}
	<-started
	close(release)
	if got := wait(plain); got != "finished" {
		t.Fatalf("JSON response at shutdown: %q; want it left to finish", got)
	}
	if len(s.open) != 0 {
		t.Fatalf("%d streams still tracked after their requests ended", len(s.open))
	}
}
