package api

import (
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
