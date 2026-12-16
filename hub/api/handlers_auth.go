package api

import (
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/display"
	"github.com/tsix2019/omniviewplus/hub/store"
)

func init() { registrars = append(registrars, (*Server).registerAuthRoutes) }

func (s *Server) registerAuthRoutes() {
	s.handlePublic("GET /api/v1/setup", s.handleGetSetup)
	s.handlePublic("POST /api/v1/setup", s.handlePostSetup)
	s.handlePublic("POST /api/v1/auth/login", s.handleLogin)
	s.Handle("POST /api/v1/auth/logout", auth.RoleViewer, s.handleLogout)
}

var usernameRe = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,64}$`)

// checkUsername validates the name of a new user: the character set, and
// none of the names the audit log uses for actors that are not users
// ("agent" for enrolments, "system" for the hub itself, "cli" for the
// ovp-hub rescue commands), in any case, so no user can pass for them.
// Existing users keep their names.
func checkUsername(name string) error {
	if !usernameRe.MatchString(name) {
		return badRequest("username must be 1 to 64 characters of A-Z a-z 0-9 _ . -")
	}
	switch strings.ToLower(name) {
	case "agent", "system", "cli":
		return badRequest(fmt.Sprintf("username %q is reserved", strings.ToLower(name)))
	}
	return nil
}

// cleanLoginName is the user name a visitor typed, as the audit log and the
// lockout notification may show it: trimmed, without control or bidi
// characters (which could disguise it there), at most 64 characters. Real
// user names are plain ASCII (usernameRe), so the cleaning never changes
// which account a sign-in attempt is for.
func cleanLoginName(name string) string {
	return strings.TrimSpace(display.Clean(strings.TrimSpace(name), 64))
}

// validLocale reports whether l is a locale the panel ships ("" follows the browser).
func validLocale(l string) bool {
	switch l {
	case "", "en", "zh-CN", "zh-TW", "ja":
		return true
	}
	return false
}

// userJSON is the User schema.
type userJSON struct {
	ID                 int64  `json:"id"`
	Username           string `json:"username"`
	Role               string `json:"role"`
	Locale             string `json:"locale"`
	TOTPEnabled        bool   `json:"totp_enabled"`
	MustChangePassword bool   `json:"must_change_password"`
	Disabled           bool   `json:"disabled"`
	CreatedAt          int64  `json:"created_at"`
}

func toUserJSON(u *store.User) userJSON {
	return userJSON{
		ID: u.ID, Username: u.Username, Role: u.Role, Locale: u.Locale,
		TOTPEnabled: u.TOTPSecretEnc != nil, MustChangePassword: u.MustChangePassword,
		Disabled: u.Disabled, CreatedAt: u.CreatedAt,
	}
}

// passwordError turns the auth package's policy errors into 400s.
func passwordError(err error) error {
	if errors.Is(err, auth.ErrPasswordTooShort) || errors.Is(err, auth.ErrPasswordTooLong) {
		return badRequest("password must be 10 to 256 characters long")
	}
	return err
}

// noteFreshLock records a lockout that the current request has just
// triggered: the audit entry "login.locked" and the security event. Callers
// invoke it only for a *auth.LockedError with JustLocked set, so it runs once
// per lockout. userID may be nil when the caller is not signed in.
func (s *Server) noteFreshLock(r *http.Request, userID *int64, name string) {
	name = display.StripBidi(name)
	s.auditAs(r, userID, name, "login.locked", "user:"+name, map[string]any{"minutes": int(auth.LoginLockout.Minutes())})
	s.fireSecurity("Login locked after repeated failures",
		"User name: "+name+"\nAddress: "+clientIP(r)+"\nLocked for 15 minutes after 5 failed sign-in attempts.")
}

// noteSetupLock is noteFreshLock for the first-start setup: the wrong setup
// code that has just locked the address is audited as "setup.locked" and
// raises the security event. The address's limiter key is shared with
// sign-ins, so the failures that locked it may include sign-ins. name is the cleaned user name the request
// asked for.
func (s *Server) noteSetupLock(r *http.Request, name string) {
	s.auditAs(r, nil, name, "setup.locked", "setup", map[string]any{"minutes": int(auth.LoginLockout.Minutes())})
	s.fireSecurity("Setup locked after repeated failures",
		"Address: "+clientIP(r)+"\nLocked for 15 minutes after 5 failed attempts (setup codes or sign-ins) from this address.")
}

func (s *Server) handleGetSetup(w http.ResponseWriter, r *http.Request) error {
	done, err := s.isSetUp(r.Context())
	if err != nil {
		return err
	}
	WriteJSON(w, http.StatusOK, map[string]bool{"required": !done})
	return nil
}

func (s *Server) handlePostSetup(w http.ResponseWriter, r *http.Request) error {
	alreadyDone := Error(http.StatusConflict, "already_initialized", "an administrator already exists")
	done, err := s.isSetUp(r.Context())
	if err != nil {
		return err
	}
	if done {
		return alreadyDone
	}
	var req struct {
		Username  string `json:"username"`
		Password  string `json:"password"`
		Locale    string `json:"locale"`
		SetupCode string `json:"setup_code"`
	}
	if err := DecodeJSON(r, &req); err != nil {
		return err
	}
	// The one-time code from the hub's log or <data_dir>/setup-code proves
	// access to the hub's host, so the first visitor of a freshly started
	// hub cannot claim it. It is checked before anything else is validated.
	err = s.auth.CheckSetupCode(r.Context(), req.SetupCode, s.currentSetupCode(), clientIP(r))
	if errors.Is(err, auth.ErrInvalidSetupCode) {
		s.auditAs(r, nil, cleanLoginName(req.Username), "setup.fail", "setup", map[string]any{"reason": "setup_code"})
		return Error(http.StatusBadRequest, "invalid_setup_code", "wrong setup code; it is in the hub's log and in <data_dir>/setup-code")
	}
	var locked *auth.LockedError
	if errors.As(err, &locked) && locked.JustLocked {
		s.noteSetupLock(r, cleanLoginName(req.Username))
	}
	if err != nil {
		return err // *auth.LockedError: 429 locked with Retry-After
	}
	if err := checkUsername(req.Username); err != nil {
		return err
	}
	if !validLocale(req.Locale) {
		return badRequest(`locale must be "", "en", "zh-CN", "zh-TW" or "ja"`)
	}
	hash, err := s.auth.Hash(req.Password)
	if err != nil {
		return passwordError(err)
	}
	id, err := s.d.Store.CreateFirstAdmin(r.Context(), req.Username, hash, req.Locale, s.d.Clock.Now().UnixMilli())
	if errors.Is(err, store.ErrConflict) {
		return alreadyDone
	}
	if err != nil {
		return err
	}
	s.setupDone.Store(true)
	s.dropSetupCode()
	if err := s.StartSession(w, r, id); err != nil {
		return err
	}
	s.auditAs(r, &id, req.Username, "setup.create_admin", "user:"+strconv.FormatInt(id, 10), nil)
	u, err := s.d.Store.UserByID(r.Context(), id)
	if err != nil {
		return err
	}
	WriteJSON(w, http.StatusCreated, toUserJSON(u))
	return nil
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) error {
	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
		TOTP     string `json:"totp"`
	}
	if err := DecodeJSON(r, &req); err != nil {
		return err
	}
	u, err := s.CheckPasswordSignIn(r, req.Username, req.Password, req.TOTP)
	if err != nil {
		return err
	}
	if err := s.StartSession(w, r, u.ID); err != nil {
		return err
	}
	WriteJSON(w, http.StatusOK, toUserJSON(u))
	return nil
}

// CheckPasswordSignIn is the password check of every sign-in route: the web
// login, and the phone app's login (hub/mobile). It cleans the user name
// (cleanLoginName) and runs CheckLogin with the client address of r, so all
// routes share one failure counter and lockout. A lockout that this attempt
// has just triggered is audited ("login.locked") and raised as a security
// event once; a wrong password or code is audited as "login.fail" with the
// reason. Then the OIDC policy applies: while password sign-in is limited
// to administrators (only with public_url set, A6-2), anyone else is
// refused with 403 password_login_disabled and the refusal is audited.
//
// It returns the user on success and records nothing: the caller starts
// whatever the sign-in grants (a session, a phone token) and audits it.
// Errors are ready for Handle or WriteError: 401 invalid_credentials,
// totp_required or invalid_totp, *auth.LockedError (429 locked with
// Retry-After), 403 password_login_disabled. No detail ever holds the
// password or the code.
func (s *Server) CheckPasswordSignIn(r *http.Request, username, password, totp string) (*store.User, error) {
	name := cleanLoginName(username)
	u, err := s.auth.CheckLogin(r.Context(), name, password, totp, clientIP(r))

	var locked *auth.LockedError
	switch {
	case errors.As(err, &locked):
		if locked.JustLocked {
			s.noteFreshLock(r, nil, name)
		}
		return nil, err // writeError answers 429 locked with Retry-After
	case errors.Is(err, auth.ErrInvalidCredentials):
		s.auditAs(r, nil, name, "login.fail", "user:"+name, map[string]any{"reason": "credentials"})
		return nil, Error(http.StatusUnauthorized, "invalid_credentials", "wrong user name or password")
	case errors.Is(err, auth.ErrTOTPRequired):
		return nil, Error(http.StatusUnauthorized, "totp_required", "enter the code from your authenticator app")
	case errors.Is(err, auth.ErrInvalidTOTP):
		s.auditAs(r, nil, name, "login.fail", "user:"+name, map[string]any{"reason": "totp"})
		return nil, Error(http.StatusUnauthorized, "invalid_totp", "wrong verification code")
	case err != nil:
		return nil, err
	}

	// OIDC policy (phase-2 spec 8.4): when password login is disabled, only admins
	// may still sign in with a password. Checked after the credentials are verified
	// so that a failed attempt learns nothing about the account. The refusal is not
	// a failed attempt for the lockout (the password was right). Without public_url
	// OIDC is off (A6-2), so the stored flag does not apply then.
	if u.Role != string(auth.RoleAdmin) && s.publicURL() != "" {
		restricted, err := s.d.Store.PasswordLoginRestricted(r.Context())
		if err != nil {
			return nil, err
		}
		if restricted {
			s.auditAs(r, &u.ID, u.Username, "login.fail", "user:"+name, map[string]any{"reason": "password_login_disabled"})
			return nil, Error(http.StatusForbidden, "password_login_disabled",
				"password sign-in is limited to administrators; use single sign-on")
		}
	}
	return u, nil
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) error {
	if st := stateOf(r); st.who.SessionID != "" {
		if err := s.auth.Logout(r.Context(), st.who.SessionID); err != nil {
			return err
		}
		s.clearSessionCookie(w, r)
	}
	s.Audit(r, "logout", "user:"+strconv.FormatInt(principal(r).UserID, 10), nil)
	w.WriteHeader(http.StatusNoContent)
	return nil
}
