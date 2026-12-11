package api

import (
	"errors"
	"fmt"
	"net/http"

	"github.com/tsix2019/omniviewplus/hub/auth"
)

// ErrAccessRevoked is wrapped by the errors Recheck returns when the
// caller's credentials or role no longer allow the request. Any other error
// from Recheck means the check itself failed (for example, the database).
var ErrAccessRevoked = errors.New("api: access revoked")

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
		return fmt.Errorf("%w: %w", ErrAccessRevoked, auth.ErrUnauthenticated)
	}
	err := s.auth.Recheck(r, p.UserID)
	if errors.Is(err, auth.ErrUnauthenticated) {
		return fmt.Errorf("%w: %w", ErrAccessRevoked, err)
	}
	if err != nil {
		return err
	}
	// auth.Recheck has just loaded the user but does not return it, so the
	// role is read once more here.
	u, err := s.d.Store.UserByID(r.Context(), p.UserID)
	if err != nil {
		return err
	}
	if !auth.Role(u.Role).AtLeast(min) {
		return fmt.Errorf("%w: the role is below %s", ErrAccessRevoked, min)
	}
	return nil
}
