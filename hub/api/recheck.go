package api

import (
	"net/http"

	"github.com/tsix2019/omniviewplus/hub/auth"
)

// Recheck reports whether the caller of r, a request that went through
// Handle, may still do what it was allowed to do when the request started:
// its credentials (API token or session cookie) still sign in the same user,
// the user is not disabled, and the user's role is still at least min.
// Long-lived responses registered by other packages (event streams) call it
// on every keep-alive, as GET /api/v1/stream does, so that logout, session
// revocation, a disabled user or a lowered role end them. It never extends
// a session. A nil error means the stream may go on.
func (s *Server) Recheck(r *http.Request, min auth.Role) error {
	p, ok := auth.FromContext(r.Context())
	if !ok {
		return auth.ErrUnauthenticated
	}
	if err := s.auth.Recheck(r, p.UserID); err != nil {
		return err
	}
	u, err := s.d.Store.UserByID(r.Context(), p.UserID)
	if err != nil {
		return err
	}
	if !auth.Role(u.Role).AtLeast(min) {
		return Error(http.StatusForbidden, "forbidden", "this action needs the "+string(min)+" role")
	}
	return nil
}
