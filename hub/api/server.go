// Package api is the hub's REST API: routing, authentication, CSRF,
// auditing and the handlers of /api/v1.
package api

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/config"
	"github.com/tsix2019/omniviewplus/hub/ingest"
	"github.com/tsix2019/omniviewplus/hub/secret"
	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/hub/stream"
	"github.com/tsix2019/omniviewplus/internal/clock"
)

// Deps is everything the API needs from the rest of the hub.
type Deps struct {
	Store  *store.Store
	Ingest *ingest.Hub
	Bus    *stream.Bus
	Secret *secret.Box
	Clock  clock.Clock
	Config *config.Config
}

// HandlerFunc is a route handler; a returned error is rendered by Handle.
type HandlerFunc func(w http.ResponseWriter, r *http.Request) error

// Route describes one registered API route.
type Route struct {
	Pattern string    // e.g. "GET /api/v1/devices/{id}"
	Min     auth.Role // lowest role allowed; empty for public routes
	Public  bool
}

// ingestAPI is the part of *ingest.Hub the handlers use; tests replace it.
type ingestAPI interface {
	Online(deviceID int64) bool
	PushConfig(deviceID int64)
	RefreshHardware(deviceID int64) bool
	Disconnect(deviceID int64, code int)
}

// Server is the hub's HTTP API.
type Server struct {
	d    Deps
	mux  *http.ServeMux
	auth *auth.Service
	sse  *stream.SSE
	ing  ingestAPI

	setupDone atomic.Bool
	setupMu   sync.Mutex
	setupCode string // the one-time setup code; "" when none (see PrepareSetup)

	mu         sync.Mutex
	routes     []Route
	fallback   http.Handler
	onSecurity func(title, body string)
}

// registrars lets each handlers_*.go file add its routes from init()
// without editing New.
var registrars []func(*Server)

// New builds the server and registers every route of this package.
func New(d Deps) *Server {
	s := &Server{
		d:    d,
		mux:  http.NewServeMux(),
		auth: auth.NewService(d.Store, d.Secret, d.Clock),
		sse:  stream.NewSSE(d.Bus, d.Clock),
		ing:  d.Ingest,
	}
	// Unknown API paths answer with a JSON 404 instead of the web panel.
	s.mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		writeError(w, r, notFound())
	})
	s.mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		fb := s.fallback
		s.mu.Unlock()
		if fb == nil {
			http.NotFound(w, r)
			return
		}
		fb.ServeHTTP(w, r)
	})
	for _, register := range registrars {
		register(s)
	}
	return s
}

// Handler returns the handler to mount on "/": security headers, then the
// API routes, a JSON 404 for other /api/ paths, and the fallback for the rest.
func (s *Server) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; style-src 'self' 'unsafe-inline'; connect-src 'self'")
		h.Set("X-Frame-Options", "DENY")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		s.mux.ServeHTTP(w, r)
	})
}

// Handle registers a route with role checking, auditing and uniform error
// handling; pattern looks like "GET /api/v1/rules". The caller must hold at
// least role min. State-changing requests that succeed without the handler
// calling Audit are audited automatically as "http.<method>".
func (s *Server) Handle(pattern string, min auth.Role, h HandlerFunc) {
	if !min.Valid() {
		panic("api: Handle " + pattern + ": invalid role " + string(min))
	}
	s.mux.Handle(pattern, s.wrap(min, false, h))
	s.record(Route{Pattern: pattern, Min: min})
}

// handlePublic registers an API route that needs no authentication. The
// setup gate and uniform error handling still apply.
func (s *Server) handlePublic(pattern string, h HandlerFunc) {
	s.mux.Handle(pattern, s.wrap("", true, h))
	s.record(Route{Pattern: pattern, Public: true})
}

// HandlePublic registers a route that needs no authentication: there is no
// principal, no CSRF check and no automatic audit entry. Paths under
// /api/v1/ still answer 409 setup_required until the first user exists.
// The OpenAPI operation of a public route carries "security: []" and no
// x-min-role.
func (s *Server) HandlePublic(pattern string, h http.HandlerFunc) {
	s.handlePublic(pattern, func(w http.ResponseWriter, r *http.Request) error {
		h(w, r)
		return nil
	})
}

// SetFallback sets the handler for every path no route matches (the web panel).
func (s *Server) SetFallback(h http.Handler) {
	s.mu.Lock()
	s.fallback = h
	s.mu.Unlock()
}

// WarmAuth precomputes the password hash that unknown-user logins are
// checked against, so the first such login is not slower than later ones.
// serve calls it once at startup, in the background; calling it again is
// harmless.
func (s *Server) WarmAuth() { s.auth.Warm() }

// CloseStreams ends every open event stream (GET /api/v1/stream), which the
// HTTP server's graceful shutdown would otherwise wait for. serve calls it
// when shutdown begins.
func (s *Server) CloseStreams() { s.sse.Shutdown() }

// OnSecurity registers the receiver of security events: a login lockout and
// an administrator's password being reset. serve wires it to the
// notification dispatcher, which sends a "security" message to every
// enabled channel. Without a receiver the events are only audited.
func (s *Server) OnSecurity(fn func(title, body string)) {
	s.mu.Lock()
	s.onSecurity = fn
	s.mu.Unlock()
}

func (s *Server) fireSecurity(title, body string) {
	s.mu.Lock()
	fn := s.onSecurity
	s.mu.Unlock()
	if fn != nil {
		fn(title, body)
	}
}

// Routes lists the API routes registered so far.
func (s *Server) Routes() []Route {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Route(nil), s.routes...)
}

func (s *Server) record(r Route) {
	s.mu.Lock()
	s.routes = append(s.routes, r)
	s.mu.Unlock()
}

// reqState travels in the request context between wrap, the handler and Audit.
type reqState struct {
	who     *auth.Authenticated // nil on public routes
	audited bool
	clk     clock.Clock // the server's clock, for writeError
}

type reqStateKey struct{}

func stateOf(r *http.Request) *reqState {
	st, _ := r.Context().Value(reqStateKey{}).(*reqState)
	return st
}

// requestNow is the server clock's current time for a request that went
// through wrap, and the wall clock otherwise.
func requestNow(r *http.Request) time.Time {
	if st := stateOf(r); st != nil && st.clk != nil {
		return st.clk.Now()
	}
	return clock.Real().Now()
}

// principal returns the authenticated caller; it panics on public routes.
func principal(r *http.Request) *auth.Principal {
	p, ok := auth.FromContext(r.Context())
	if !ok {
		panic("api: principal() used on a public route")
	}
	return p
}

func isMutating(method string) bool {
	return method != http.MethodGet && method != http.MethodHead && method != http.MethodOptions
}

// isSetUp reports whether at least one user exists. Once true it stays true,
// and the setup code is dropped.
func (s *Server) isSetUp(ctx context.Context) (bool, error) {
	if s.setupDone.Load() {
		return true, nil
	}
	n, err := s.d.Store.CountUsers(ctx)
	if err != nil {
		return false, err
	}
	if n > 0 {
		s.setupDone.Store(true)
		s.dropSetupCode()
	}
	return n > 0, nil
}

const setupPath = "/api/v1/setup"

// allowedBeforePasswordChange lists what a user with must_change_password may still call.
func allowedBeforePasswordChange(r *http.Request) bool {
	switch r.URL.Path {
	case "/api/v1/me":
		return r.Method == http.MethodGet
	case "/api/v1/me/password", "/api/v1/auth/logout":
		return true
	}
	return false
}

func (s *Server) wrap(min auth.Role, public bool, h HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		st := &reqState{clk: s.d.Clock}
		r = r.WithContext(context.WithValue(r.Context(), reqStateKey{}, st))
		if err := s.serve(w, r, min, public, h, st); err != nil {
			writeError(w, r, err)
		}
	})
}

func (s *Server) serve(w http.ResponseWriter, r *http.Request, min auth.Role, public bool, h HandlerFunc, st *reqState) error {
	if strings.HasPrefix(r.URL.Path, "/api/v1/") && r.URL.Path != setupPath {
		ok, err := s.isSetUp(r.Context())
		if err != nil {
			return err
		}
		if !ok {
			return Error(http.StatusConflict, "setup_required", "create the first administrator at /setup")
		}
	}
	if public {
		return h(w, r)
	}

	who, err := s.auth.Authenticate(r)
	if errors.Is(err, auth.ErrUnauthenticated) {
		return Error(http.StatusUnauthorized, "unauthorized", "sign in or send a valid API token")
	}
	if err != nil {
		return err
	}
	if !who.RenewedUntil.IsZero() {
		s.setSessionCookie(w, r, who.SessionID)
	}
	p := &who.Principal
	mutating := isMutating(r.Method)
	switch {
	case !p.Role.AtLeast(min):
		return Error(http.StatusForbidden, "forbidden", "this action needs the "+string(min)+" role")
	case p.ReadOnly && mutating:
		return Error(http.StatusForbidden, "read_only_token", "this API token has the read scope")
	case !p.ViaToken && mutating && !(isJSONContent(r) && s.sameOrigin(r)):
		return Error(http.StatusForbidden, "csrf_failed", "state-changing requests need Content-Type: application/json and a same-origin Origin or Referer header")
	case who.User.MustChangePassword && !allowedBeforePasswordChange(r):
		return Error(http.StatusForbidden, "password_change_required", "change your password first")
	}
	st.who = who
	r = r.WithContext(auth.WithPrincipal(r.Context(), p))

	if err := h(w, r); err != nil {
		return err
	}
	if mutating && !st.audited {
		s.Audit(r, "http."+strings.ToLower(r.Method), r.URL.Path, nil)
	}
	return nil
}

func (s *Server) setSessionCookie(w http.ResponseWriter, r *http.Request, id string) {
	http.SetCookie(w, &http.Cookie{
		Name:     auth.SessionCookie,
		Value:    id,
		Path:     "/",
		MaxAge:   int(auth.SessionTTL.Seconds()),
		HttpOnly: true,
		Secure:   IsHTTPS(r),
		SameSite: http.SameSiteLaxMode,
	})
}

// StartSession signs userID in on this response. It creates a session
// (client address from r.RemoteAddr, User-Agent from the request header),
// sets the ovp_session cookie (Secure when IsHTTPS(r)) and writes the audit
// entry "login.success". The users table has no last-login column; the new
// session row's created_at and the audit entry record the sign-in. The
// caller must already have established that the user may sign in (password,
// second factor, OIDC identity); a disabled user's session would not
// authenticate anyway. An unknown userID returns store.ErrNotFound and sets
// nothing. The setup wizard, the login route and other packages (OIDC
// callback) all start sessions through here.
func (s *Server) StartSession(w http.ResponseWriter, r *http.Request, userID int64) error {
	ctx := r.Context()
	u, err := s.d.Store.UserByID(ctx, userID)
	if err != nil {
		return err
	}
	_ = s.d.Store.DeleteExpiredSessions(ctx, s.d.Clock.Now().UnixMilli())
	sid, _, err := s.auth.CreateSession(ctx, u.ID, clientIP(r), r.UserAgent())
	if err != nil {
		return err
	}
	s.setSessionCookie(w, r, sid)
	s.auditAs(r, &u.ID, u.Username, "login.success", "user:"+strconv.FormatInt(u.ID, 10), nil)
	return nil
}

func (s *Server) clearSessionCookie(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name:     auth.SessionCookie,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   IsHTTPS(r),
		SameSite: http.SameSiteLaxMode,
	})
}

// Audit appends an audit log entry attributed to the caller of r. action
// looks like "device.create", target like "device:12"; detail is marshalled
// to JSON and must not contain secrets (nil becomes {}).
func (s *Server) Audit(r *http.Request, action, target string, detail any) {
	_ = s.AuditErr(r, action, target, detail)
}

// AuditErr is Audit that also returns the error of writing the entry (which
// Audit only logs), for callers that must know whether it was recorded.
func (s *Server) AuditErr(r *http.Request, action, target string, detail any) error {
	var userID *int64
	username := ""
	if p, ok := auth.FromContext(r.Context()); ok {
		userID, username = &p.UserID, p.Username
	}
	return s.auditAs(r, userID, username, action, target, detail)
}

// auditAs is Audit for requests without a principal (login, setup). The
// error is logged here; callers may ignore it.
func (s *Server) auditAs(r *http.Request, userID *int64, username, action, target string, detail any) error {
	if st := stateOf(r); st != nil {
		st.audited = true
	}
	raw := []byte("{}")
	if detail != nil {
		if b, err := json.Marshal(detail); err == nil && len(b) > 0 && b[0] == '{' {
			raw = b
		}
	}
	// The change being recorded has already happened: a client that
	// disconnects now (cancelling r's context) must not drop the entry.
	err := s.d.Store.AppendAudit(context.WithoutCancel(r.Context()), store.AuditEntry{
		At:       s.d.Clock.Now().UnixMilli(),
		UserID:   userID,
		Username: username,
		IP:       clientIP(r),
		Action:   action,
		Target:   target,
		Detail:   string(raw),
	})
	if err != nil {
		slog.Error("api: write audit log", "action", action, "err", err)
	}
	return err
}

// SetHashCost sets the PBKDF2 iteration count for password hashes the server
// creates (and for the unknown-user dummy hash). It is for tests and fixtures,
// must be called before the server handles any request, and production never
// calls it.
func (s *Server) SetHashCost(n int) { s.auth.HashCost = n }
