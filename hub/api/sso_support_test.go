package api

import (
	"net/http"
	"testing"

	"github.com/tsix2019/omniviewplus/hub/auth"
)

// registerReauthRoutes adds a signed-in route and a public route that call
// Reauthenticate with the body's password. A panic in the public route
// answers 599, so a missing guard shows up as a status, not a crash.
func registerReauthRoutes(e *env) {
	type body struct {
		Password string `json:"current_password"`
	}
	e.srv.Handle("POST "+testRoutePrefix+"reauth", auth.RoleViewer, func(w http.ResponseWriter, r *http.Request) error {
		var b body
		if err := DecodeJSON(r, &b); err != nil {
			return err
		}
		if err := e.srv.Reauthenticate(r, b.Password, "", "test.reauth_fail"); err != nil {
			return err
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	})
	e.srv.HandlePublic("POST "+testRoutePrefix+"reauth-public", func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if recover() != nil {
				w.WriteHeader(599)
			}
		}()
		if err := e.srv.Reauthenticate(r, testPassword, "", "test.reauth_fail"); err != nil {
			writeError(w, r, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
}

func TestReauthenticate_Session(t *testing.T) {
	e := newEnv(t)
	registerReauthRoutes(e)
	a := e.actor(t, auth.RoleViewer)
	wantStatus(t, e.do(t, a, http.MethodPost, testRoutePrefix+"reauth", map[string]string{"current_password": testPassword}), http.StatusNoContent)
	wantError(t, e.do(t, a, http.MethodPost, testRoutePrefix+"reauth", map[string]string{"current_password": "wrong password 123"}), http.StatusBadRequest, "invalid_password")
}

// An API token never re-authenticates, and its attempts are neither checked
// nor counted toward the lockout.
func TestReauthenticate_RequiresSession(t *testing.T) {
	e := newEnv(t)
	registerReauthRoutes(e)
	tok := e.tokenActor(t, auth.RoleViewer, "write")
	for range 6 {
		wantError(t, e.do(t, tok, http.MethodPost, testRoutePrefix+"reauth", map[string]string{"current_password": "wrong password 123"}),
			http.StatusForbidden, "session_required")
	}
	// Same client address: not locked.
	a := e.actor(t, auth.RoleViewer)
	wantStatus(t, e.do(t, a, http.MethodPost, testRoutePrefix+"reauth", map[string]string{"current_password": testPassword}), http.StatusNoContent)
}

// Called where nobody is signed in (a public route), it refuses instead of panicking.
func TestReauthenticate_WithoutPrincipal(t *testing.T) {
	e := newEnv(t)
	registerReauthRoutes(e)
	wantError(t, e.do(t, nil, http.MethodPost, testRoutePrefix+"reauth-public", map[string]string{}), http.StatusUnauthorized, "unauthorized")
}
