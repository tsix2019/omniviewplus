package api

import (
	"errors"
	"net/http"

	"github.com/tsix2019/omniviewplus/hub/auth"
)

// AuditAs appends an audit log entry attributed to userID and username
// instead of the caller of r. Public routes that establish who the user
// is themselves use it: the OIDC callback records the user who signed in
// as the actor (target "user:<id>"), as the password login does. userID
// nil records no user. detail must not contain secrets (nil becomes {}).
func (s *Server) AuditAs(r *http.Request, userID *int64, username, action, target string, detail any) {
	s.auditAs(r, userID, username, action, target, detail)
}

// SessionUserID returns the user that r's ovp_session cookie signs in,
// when the session is valid and the user is enabled. An Authorization
// header is ignored: the OIDC account-link callback (decision D24) must be
// completed by the browser that holds the session of the user who started
// the link, and only a browser sends that cookie.
func (s *Server) SessionUserID(r *http.Request) (int64, bool) {
	c, err := r.Cookie(auth.SessionCookie)
	if err != nil {
		return 0, false
	}
	a, err := s.auth.AuthenticateSession(r.Context(), c.Value)
	if err != nil {
		return 0, false
	}
	return a.Principal.UserID, true
}

// RequireSession rejects API tokens on routes that manage sign-in factors
// (403 session_required), with the same wording as the phase-1 routes.
func RequireSession(r *http.Request) error { return requireSession(r) }

// Reauthenticate checks that the signed-in caller of r still knows the
// current password and, when two-step verification is on, a current code
// (accepted once, as at sign-in) or a recovery code. It goes through the
// sign-in check (CheckLogin), so a wrong password or code counts toward the
// lockout of the user name and the client address, and a fresh lockout is
// audited and raised as a security event as at sign-in. A wrong password or
// code is audited as failAction with the reason; the detail never holds
// the password or the code.
//
// Only a cookie session can re-authenticate: for an API token it returns
// RequireSession's 403 session_required before anything is checked or
// counted. Without a signed-in caller (a route registered with
// HandlePublic) it returns 401 unauthorized and checks nothing.
//
// Otherwise it returns nil when both are right, or an error Handle renders:
// 400 invalid_password, 400 invalid_totp (a missing, wrong or reused code)
// or 429 locked with Retry-After. For a signed-in caller a 401 is never
// used: the panel treats 401 as the end of the session.
func (s *Server) Reauthenticate(r *http.Request, password, totp, failAction string) error {
	ctx := r.Context()
	p, ok := auth.FromContext(ctx)
	if !ok {
		return Error(http.StatusUnauthorized, "unauthorized", "sign in or send a valid API token")
	}
	if err := requireSession(r); err != nil {
		return err
	}
	u, err := s.d.Store.UserByID(ctx, p.UserID)
	if err != nil {
		return err
	}
	checked, err := s.auth.CheckLogin(ctx, u.Username, password, totp, clientIP(r))
	var locked *auth.LockedError
	switch {
	case errors.As(err, &locked):
		if locked.JustLocked {
			s.noteFreshLock(r, &u.ID, u.Username)
		}
		return err // writeError answers 429 locked with Retry-After
	case errors.Is(err, auth.ErrInvalidCredentials):
		s.Audit(r, failAction, selfTarget(r), map[string]any{"reason": "credentials"})
		return errInvalidPassword()
	case errors.Is(err, auth.ErrTOTPRequired):
		// Not a counted failure (the password was right), so not audited:
		// it could be repeated without bound.
		return errInvalidTOTP()
	case errors.Is(err, auth.ErrInvalidTOTP):
		s.Audit(r, failAction, selfTarget(r), map[string]any{"reason": "totp"})
		return errInvalidTOTP()
	case err != nil:
		return err
	}
	if checked.ID != u.ID {
		return errInvalidPassword()
	}
	return nil
}
