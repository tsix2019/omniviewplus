// Package sso implements OpenID Connect sign-in for the hub.
//
// It depends on hub/api (route registration, sessions, audit), hub/auth
// (roles), hub/secret (the client secret is sealed with the master key),
// hub/store and hub/display, the same pattern as hub/attention and
// hub/statuspage.
package sso

import (
	"crypto/cipher"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"

	"github.com/tsix2019/omniviewplus/hub/api"
	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/secret"
	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/clock"
)

// SessionStarter creates a login session for userID and sets the session cookie on w.
type SessionStarter func(w http.ResponseWriter, r *http.Request, userID int64) error

// Options configures a Service.
type Options struct {
	Store        *store.Store
	Secret       *secret.Box
	Clock        clock.Clock
	PublicURL    string         // config public_url; "" means not configured
	HTTPClient   *http.Client   // used to reach the identity provider; nil means newHTTPClient (no redirects, 1 MiB bodies, no metadata addresses)
	StartSession SessionStarter // nil means (*api.Server).StartSession of the server passed to RegisterRoutes
}

// Service holds the OIDC settings logic and HTTP handlers.
type Service struct {
	opt Options
	srv *api.Server

	// gen counts successful Saves; the provider cache is dropped when it changes.
	gen atomic.Uint64

	provMu     sync.Mutex
	prov       *oidc.Provider
	provIssuer string
	provGen    uint64
	// provCall is the discovery in flight; provErr* remember the last
	// failure for providerRetryAfter.
	provCall      *provCall
	provErr       error
	provErrIssuer string
	provErrGen    uint64
	provErrUntil  time.Time

	// flowAEAD seals the flow cookie under a key derived for that purpose.
	flowAEAD cipher.AEAD
	// cookiePath is the flow cookie's Path: flowCookiePath under the path
	// of public_url, for hubs served under a sub-path.
	cookiePath string

	limiter *rateLimiter // /start and /callback per client
	used    usedFlows    // consumed flow cookies
	anonLog logThrottle  // log lines about callbacks without a usable cookie
}

// New returns a Service. Call RegisterRoutes before serving requests.
func New(o Options) *Service {
	o.PublicURL = strings.TrimRight(o.PublicURL, "/")
	if o.HTTPClient == nil {
		o.HTTPClient = newHTTPClient()
	}
	s := &Service{opt: o, cookiePath: flowCookiePath}
	if u, err := url.Parse(o.PublicURL); err == nil && o.PublicURL != "" {
		s.cookiePath = strings.TrimRight(u.EscapedPath(), "/") + flowCookiePath
	}
	if o.Clock != nil {
		s.limiter = newRateLimiter(o.Clock, flowRateLimit, flowRateWindow)
	}
	if o.Secret != nil {
		aead, err := newFlowAEAD(o.Secret.DeriveKey(flowKeyPurpose))
		if err != nil {
			panic("sso: flow cipher: " + err.Error()) // a 32-byte key always works
		}
		s.flowAEAD = aead
	}
	return s
}

// RegisterRoutes adds the sso routes to the API server. Unless Options set a
// different starter, login sessions are created by srv.StartSession (spec 19.3).
func (s *Service) RegisterRoutes(srv *api.Server) {
	s.srv = srv
	if s.opt.StartSession == nil {
		s.opt.StartSession = srv.StartSession
	}
	srv.HandlePublic("GET /api/v1/auth/providers", s.public(s.handleProviders))
	srv.HandlePublic("GET /api/v1/auth/oidc/start", s.public(s.handleStart))
	srv.HandlePublic("GET /api/v1/auth/oidc/callback", s.public(s.handleCallback))
	srv.Handle("GET /api/v1/system/oidc", auth.RoleAdmin, s.handleGetSettings)
	srv.Handle("PUT /api/v1/system/oidc", auth.RoleAdmin, s.handlePutSettings)
	srv.Handle("GET /api/v1/me/oidc", auth.RoleViewer, s.handleMeGet)
	srv.Handle("POST /api/v1/me/oidc/link", auth.RoleViewer, s.handleMeLink)
	srv.Handle("DELETE /api/v1/me/oidc", auth.RoleViewer, s.handleMeUnlink)
}

// redirectURL is the callback address registered at the identity provider.
// It is built from public_url only, never from the request's Host header.
func (s *Service) redirectURL() string {
	if s.opt.PublicURL == "" {
		return ""
	}
	return s.opt.PublicURL + "/api/v1/auth/oidc/callback"
}

// httpError is an error with an HTTP status and an API error code. Handlers of
// public routes return it; public turns it into the standard error body.
type httpError struct {
	Status  int
	Code    string
	Message string
}

func (e *httpError) Error() string { return e.Message }

// errDisabled is returned while OIDC is not enabled.
var errDisabled = &httpError{Status: http.StatusNotFound, Code: "oidc_disabled", Message: "single sign-on is not enabled"}

// writeError writes the API error body {"error": {"code": ..., "message": ...}}.
func writeError(w http.ResponseWriter, status int, code, message string) {
	api.WriteJSON(w, status, map[string]any{"error": map[string]string{"code": code, "message": message}})
}

// public adapts an error-returning handler to the http.HandlerFunc that
// api.Server.HandlePublic takes. An *httpError becomes its status and code;
// any other error is logged and answered with 500.
func (s *Service) public(h api.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		err := h(w, r)
		if err == nil {
			return
		}
		var he *httpError
		if errors.As(err, &he) {
			writeError(w, he.Status, he.Code, he.Message)
			return
		}
		slog.Error("sso: request failed", "path", r.URL.Path, "err", err)
		writeError(w, http.StatusInternalServerError, "internal", "internal error")
	}
}
