package api

import (
	"net/http"

	"github.com/tsix2019/omniviewplus/hub/auth"
)

// Auth returns the server's authentication service. Packages that register
// their own sign-in routes (the phone app) use it so that every sign-in path
// shares one failure counter and lockout.
func (s *Server) Auth() *auth.Service { return s.auth }

// FireSecurity hands a security event to the receiver registered with
// OnSecurity (the notification dispatcher in ovp-hub serve).
func (s *Server) FireSecurity(title, body string) { s.fireSecurity(title, body) }

// WriteError renders err exactly like Handle does: values built with Error
// as given, *auth.LockedError as 429 "locked" with Retry-After,
// store.ErrNotFound, store.ErrConflict and store.ErrLastAdmin as 404, 409
// and 409, anything else as 500 "internal" with the details in the log
// only. Handlers registered with HandlePublic use it.
func WriteError(w http.ResponseWriter, r *http.Request, err error) { writeError(w, r, err) }
