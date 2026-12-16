package main

import (
	"context"
	"net/http"
	"strings"
	"sync"

	"github.com/tsix2019/omniviewplus/hub/attention"
	"github.com/tsix2019/omniviewplus/hub/mcpserver"
)

// mcpAttention adapts the needs-attention list to the MCP tool get_attention.
// It reads the instance behind GET /api/v1/attention, so the panel and MCP
// share one cache (p5-01 preflight A14).
func mcpAttention(att *attention.Service) mcpserver.AttentionFunc {
	return func(ctx context.Context) ([]mcpserver.AttentionItem, int64, error) {
		items, at, err := att.Items(ctx)
		if err != nil {
			return nil, 0, err
		}
		// Items returns the cached slice: copy, never modify it.
		out := make([]mcpserver.AttentionItem, 0, len(items))
		for _, it := range items {
			out = append(out, mcpserver.AttentionItem{
				Kind: it.Kind, Severity: it.Severity, DeviceID: it.DeviceID,
				Title: it.Title, Detail: it.Detail, Value: it.Value, Link: it.Link,
			})
		}
		return out, at, nil
	}
}

// wireMCP registers the on/off setting (an ordinary admin route on a.api)
// and mounts the read-only MCP endpoint on the root mux. /mcp does not go
// through a.api: every MCP request is a POST, often made with a read-scope
// token, which a.api refuses (403 read_only_token); hub/mcpserver checks the
// setting, the Origin and the token and writes the audit log itself. realIP,
// outside the root mux, has already put the real client address into
// r.RemoteAddr. On a status-page custom domain statusPublic.Wrap keeps /mcp
// out of reach.
func (a *app) wireMCP(att *attention.Service) {
	mcpserver.NewSettings(a.st, a.cfg.PublicURL).RegisterRoutes(a.api)
	srv := mcpserver.New(mcpserver.Deps{
		Store:     a.st,
		Auth:      a.api.Auth(), // the REST login lockout and token-use throttle apply too
		Online:    a.ing.Online,
		Attention: mcpAttention(att),
		Clock:     a.clk,
		PublicURL: a.cfg.PublicURL,
		Logger:    a.log,
	})
	a.mountMCP(srv.Handler())
}

// mountMCP mounts h at /mcp on the root mux, behind mcpStreams, whose
// Shutdown runs when the HTTP server's shutdown begins. "/mcp" is more
// specific than the "/" of a.api and the web panel.
func (a *app) mountMCP(h http.Handler) {
	streams := newMCPStreams()
	a.onShutdown = append(a.onShutdown, streams.Shutdown)
	a.mux.Handle("/mcp", streams.Wrap(h))
}

// mcpStreams ends the event streams open on /mcp when shutdown begins, like
// a.api.CloseStreams does for /api/v1/stream. MCP requests get one JSON
// response, which srv.Shutdown lets finish. The SDK answers some requests
// with an event stream all the same: subscriptions/listen (protocol
// 2026-07-28 and later) does, and it would stay open until the client goes
// away if the server advertised list changes. hub/mcpserver advertises none,
// so today such a stream ends at once; this guard keeps any event stream a
// later SDK may hold open from keeping srv.Shutdown for the whole grace
// period.
type mcpStreams struct {
	mu     sync.Mutex
	closed bool
	open   map[*mcpWatch]struct{}
}

func newMCPStreams() *mcpStreams { return &mcpStreams{open: map[*mcpWatch]struct{}{}} }

// Wrap gives every request a context that Shutdown cancels once its response
// has turned into an event stream.
func (s *mcpStreams) Wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithCancel(r.Context())
		defer cancel()
		mw := &mcpWatch{ResponseWriter: w, streams: s, cancel: cancel}
		defer s.forget(mw)
		next.ServeHTTP(mw, r.WithContext(ctx))
	})
}

// Shutdown ends the open event streams, and any that start from now on.
func (s *mcpStreams) Shutdown() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
	for mw := range s.open {
		mw.cancel()
	}
	clear(s.open)
}

func (s *mcpStreams) track(mw *mcpWatch) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		mw.cancel()
		return
	}
	s.open[mw] = struct{}{}
}

// openCount is the number of event streams being tracked.
func (s *mcpStreams) openCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.open)
}

func (s *mcpStreams) forget(mw *mcpWatch) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.open, mw)
}

// mcpWatch notices when the handler starts an event-stream response: the
// Content-Type is set before the first WriteHeader, Write or Flush.
type mcpWatch struct {
	http.ResponseWriter
	streams *mcpStreams
	cancel  context.CancelFunc
	once    sync.Once
}

func (w *mcpWatch) check() {
	w.once.Do(func() {
		if strings.HasPrefix(w.Header().Get("Content-Type"), "text/event-stream") {
			w.streams.track(w)
		}
	})
}

func (w *mcpWatch) WriteHeader(code int) {
	if code >= 200 { // 1xx informational responses come before the real header
		w.check()
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *mcpWatch) Write(p []byte) (int, error) {
	w.check()
	return w.ResponseWriter.Write(p)
}

func (w *mcpWatch) Flush() { _ = w.FlushError() }

func (w *mcpWatch) FlushError() error {
	w.check()
	return http.NewResponseController(w.ResponseWriter).Flush()
}

// Unwrap lets http.ResponseController reach the connection's other controls
// (deadlines).
func (w *mcpWatch) Unwrap() http.ResponseWriter { return w.ResponseWriter }
