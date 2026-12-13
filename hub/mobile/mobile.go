// Package mobile serves the phone app: pairing and sign-in, push
// registration, the panel's list of paired phones and the widget summary.
package mobile

import (
	"context"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/tsix2019/omniviewplus/hub/api"
	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/display"
	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/clock"
	"github.com/tsix2019/omniviewplus/proto/meta"
)

const (
	completeLimitPerMinute = 10
	maxNameRunes           = 64
	maxAppVersionRunes     = 32
)

// OnlineChecker reports whether a device's agent is connected; *ingest.Hub
// implements it.
type OnlineChecker interface {
	Online(deviceID int64) bool
}

// Options configures the service.
type Options struct {
	Store     *store.Store
	Ingest    OnlineChecker // nil counts every device as offline
	Clock     clock.Clock
	PublicURL string // config public_url; "" derives the address from the request
	// PushAvailable reports whether an enabled app channel would push to
	// the user (notify.Dispatcher.PushAvailable in ovp-hub). nil: never.
	PushAvailable func(ctx context.Context, userID int64) (bool, error)
}

// Service holds the phone routes and their in-memory state.
type Service struct {
	st        *store.Store
	online    OnlineChecker
	clk       clock.Clock
	publicURL string
	pushAvail func(ctx context.Context, userID int64) (bool, error)

	pair          *pairing
	completeLimit *windowLimiter

	srv  *api.Server
	auth *auth.Service

	cacheMu sync.Mutex
	cache   map[string]cachedSummary
}

// cachedSummary is one rendered summary body (summary.go).
type cachedSummary struct {
	built time.Time
	body  []byte
}

// routeSets lets each routes file add its routes from init().
var routeSets []func(s *Service, srv *api.Server)

// New builds the service. Call RegisterRoutes to serve it.
func New(o Options) *Service {
	return &Service{
		st:            o.Store,
		online:        o.Ingest,
		clk:           o.Clock,
		publicURL:     strings.TrimRight(strings.TrimSpace(o.PublicURL), "/"),
		pushAvail:     o.PushAvailable,
		pair:          newPairing(o.Clock),
		completeLimit: newWindowLimiter(o.Clock, completeLimitPerMinute, time.Minute),
		cache:         map[string]cachedSummary{},
	}
}

// RegisterRoutes adds every phone route to srv. Call it once.
func (s *Service) RegisterRoutes(srv *api.Server) {
	s.srv, s.auth = srv, srv.Auth()
	for _, register := range routeSets {
		register(s, srv)
	}
}

// public adapts a handler that returns errors to HandlePublic; errors are
// rendered as Handle renders them.
func (s *Service) public(h api.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := h(w, r); err != nil {
			api.WriteError(w, r, err)
		}
	}
}

// auditAs writes an audit entry attributed to u, for the public routes
// that establish the user themselves (pairing, phone login).
func (s *Service) auditAs(r *http.Request, u *store.User, action, target string, detail any) {
	s.srv.AuditAs(r, &u.ID, u.Username, action, target, detail)
}

func badRequest(msg string) error { return api.Error(http.StatusBadRequest, "bad_request", msg) }

// cleanText trims s and removes control characters, invalid UTF-8 and bidi
// controls (display.Clean, D2). ok is false when more than max characters
// remain: a phone that sends a longer value gets 400 rather than a
// silently shortened one.
func cleanText(s string, max int) (clean string, ok bool) {
	clean = strings.TrimSpace(display.Clean(strings.TrimSpace(s), utf8.RuneCountInString(s)))
	return clean, utf8.RuneCountInString(clean) <= max
}

type deviceInfo struct{ name, platform, appVersion string }

// checkDevice validates the phone's description, which pairing and login
// both carry, before anything else happens.
func checkDevice(name, platform, appVersion string) (deviceInfo, error) {
	var d deviceInfo
	var ok bool
	if d.name, ok = cleanText(name, maxNameRunes); !ok || d.name == "" {
		return d, badRequest("name must be 1 to 64 characters")
	}
	if platform != "ios" && platform != "android" {
		return d, badRequest(`platform must be "ios" or "android"`)
	}
	d.platform = platform
	if d.appVersion, ok = cleanText(appVersion, maxAppVersionRunes); !ok {
		return d, badRequest("app_version must be at most 32 characters")
	}
	return d, nil
}

// hubURL is the address a phone should use: public_url, or the address the
// browser used to open the panel.
func (s *Service) hubURL(r *http.Request) string {
	if s.publicURL != "" {
		return s.publicURL
	}
	scheme := "http"
	if api.IsHTTPS(r) {
		scheme = "https"
	}
	return scheme + "://" + r.Host
}

// hubName is what the app shows for this hub until the user renames it.
func (s *Service) hubName() string {
	if u, err := url.Parse(s.publicURL); err == nil && u.Hostname() != "" {
		return u.Hostname()
	}
	if h, err := os.Hostname(); err == nil {
		if h = strings.TrimSpace(display.Clean(h, maxNameRunes)); h != "" {
			return h
		}
	}
	return "OmniViewPlus"
}

type hubJSON struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	Version       string `json:"version"`
	PushAvailable bool   `json:"push_available"`
}

// hubInfo describes this hub to the phone of userID. push_available is
// true only when an enabled app channel would push to that user.
func (s *Service) hubInfo(ctx context.Context, userID int64) (hubJSON, error) {
	id, err := s.st.HubInstanceID(ctx)
	if err != nil {
		return hubJSON{}, err
	}
	push := false
	if s.pushAvail != nil {
		if push, err = s.pushAvail(ctx, userID); err != nil {
			return hubJSON{}, err
		}
	}
	return hubJSON{ID: id, Name: s.hubName(), Version: meta.Version, PushAvailable: push}, nil
}
