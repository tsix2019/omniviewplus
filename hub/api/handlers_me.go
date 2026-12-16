package api

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/display"
	"github.com/tsix2019/omniviewplus/hub/store"
)

func init() { registrars = append(registrars, (*Server).registerMeRoutes) }

func (s *Server) registerMeRoutes() {
	s.Handle("GET /api/v1/me", auth.RoleViewer, s.handleGetMe)
	s.Handle("PATCH /api/v1/me", auth.RoleViewer, s.handlePatchMe)
	s.Handle("POST /api/v1/me/password", auth.RoleViewer, s.handleMyPassword)
	s.Handle("POST /api/v1/me/totp/begin", auth.RoleViewer, s.handleTOTPBegin)
	s.Handle("POST /api/v1/me/totp/confirm", auth.RoleViewer, s.handleTOTPConfirm)
	s.Handle("POST /api/v1/me/totp/disable", auth.RoleViewer, s.handleTOTPDisable)
	s.Handle("GET /api/v1/me/tokens", auth.RoleViewer, s.handleListMyTokens)
	s.Handle("POST /api/v1/me/tokens", auth.RoleViewer, s.handleCreateMyToken)
	s.Handle("DELETE /api/v1/me/tokens/{id}", auth.RoleViewer, s.handleDeleteMyToken)
}

// requireSession rejects API tokens on routes that manage credentials.
func requireSession(r *http.Request) error {
	if principal(r).ViaToken {
		return Error(http.StatusForbidden, "session_required", "this action needs a signed-in session, not an API token")
	}
	return nil
}

func selfTarget(r *http.Request) string {
	return "user:" + strconv.FormatInt(principal(r).UserID, 10)
}

func errInvalidPassword() error {
	return Error(http.StatusBadRequest, "invalid_password", "the current password is wrong")
}

func errInvalidTOTP() error {
	return Error(http.StatusBadRequest, "invalid_totp", "wrong verification code")
}

// apiTokenJSON is the ApiToken schema.
type apiTokenJSON struct {
	ID         int64  `json:"id"`
	Name       string `json:"name"`
	Scope      string `json:"scope"`
	ExpiresAt  *int64 `json:"expires_at"`
	LastUsedAt *int64 `json:"last_used_at"`
	CreatedAt  int64  `json:"created_at"`
}

func toAPITokenJSON(t *store.APIToken) apiTokenJSON {
	return apiTokenJSON{ID: t.ID, Name: t.Name, Scope: t.Scope, ExpiresAt: t.ExpiresAt, LastUsedAt: t.LastUsedAt, CreatedAt: t.CreatedAt}
}

func (s *Server) handleGetMe(w http.ResponseWriter, r *http.Request) error {
	p := principal(r)
	WriteJSON(w, http.StatusOK, map[string]any{
		"user":      toUserJSON(stateOf(r).who.User),
		"via_token": p.ViaToken,
		"read_only": p.ReadOnly,
	})
	return nil
}

func (s *Server) handlePatchMe(w http.ResponseWriter, r *http.Request) error {
	var req struct {
		Locale *string `json:"locale"`
	}
	if err := DecodeJSON(r, &req); err != nil {
		return err
	}
	if req.Locale == nil || !validLocale(*req.Locale) {
		return badRequest(`locale must be "", "en", "zh-CN", "zh-TW" or "ja"`)
	}
	p := principal(r)
	if err := s.d.Store.SetUserLocale(r.Context(), p.UserID, *req.Locale); err != nil {
		return err
	}
	s.Audit(r, "me.locale", selfTarget(r), map[string]any{"locale": *req.Locale})
	u, err := s.d.Store.UserByID(r.Context(), p.UserID)
	if err != nil {
		return err
	}
	WriteJSON(w, http.StatusOK, toUserJSON(u))
	return nil
}

func (s *Server) handleMyPassword(w http.ResponseWriter, r *http.Request) error {
	if err := requireSession(r); err != nil {
		return err
	}
	var req struct {
		Current string `json:"current_password"`
		New     string `json:"new_password"`
	}
	if err := DecodeJSON(r, &req); err != nil {
		return err
	}
	p := principal(r)
	// ChangePassword shares the login lockout, so a hijacked session cannot
	// brute-force the current password.
	err := s.auth.ChangePassword(r.Context(), p.UserID, req.Current, req.New, stateOf(r).who.SessionID, clientIP(r))
	var locked *auth.LockedError
	switch {
	case errors.As(err, &locked):
		if locked.JustLocked {
			s.noteFreshLock(r, &p.UserID, p.Username)
		}
		return err // writeError answers 429 locked with Retry-After
	case errors.Is(err, auth.ErrInvalidCredentials):
		return errInvalidPassword()
	case err != nil:
		return passwordError(err)
	}
	s.Audit(r, "me.password", selfTarget(r), nil)
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Server) handleTOTPBegin(w http.ResponseWriter, r *http.Request) error {
	if err := requireSession(r); err != nil {
		return err
	}
	secretB32, uri, err := s.auth.BeginTOTP(r.Context(), principal(r).UserID)
	if errors.Is(err, auth.ErrTOTPAlreadyEnabled) {
		return Error(http.StatusConflict, "totp_already_enabled", "two-step verification is already on")
	}
	if err != nil {
		return err
	}
	s.Audit(r, "me.totp.begin", selfTarget(r), nil)
	WriteJSON(w, http.StatusOK, map[string]string{"secret": secretB32, "otpauth_uri": uri})
	return nil
}

func (s *Server) handleTOTPConfirm(w http.ResponseWriter, r *http.Request) error {
	if err := requireSession(r); err != nil {
		return err
	}
	var req struct {
		Code string `json:"code"`
	}
	if err := DecodeJSON(r, &req); err != nil {
		return err
	}
	codes, err := s.auth.ConfirmTOTP(r.Context(), principal(r).UserID, req.Code)
	switch {
	case errors.Is(err, auth.ErrTOTPNotStarted):
		return Error(http.StatusConflict, "totp_not_started", "start the setup again")
	case errors.Is(err, auth.ErrInvalidTOTP):
		return errInvalidTOTP()
	case err != nil:
		return err
	}
	s.Audit(r, "me.totp.enable", selfTarget(r), nil)
	WriteJSON(w, http.StatusOK, map[string][]string{"recovery_codes": codes})
	return nil
}

// handleTOTPDisable turns two-step verification off. Like a sign-in it needs
// the password and a current code (or a recovery code), and it shares the
// login lockout; a stolen session alone cannot remove the second factor.
func (s *Server) handleTOTPDisable(w http.ResponseWriter, r *http.Request) error {
	if err := requireSession(r); err != nil {
		return err
	}
	var req struct {
		CurrentPassword string `json:"current_password"`
		TOTP            string `json:"totp"`
	}
	if err := DecodeJSON(r, &req); err != nil {
		return err
	}
	ctx := r.Context()
	uid := principal(r).UserID
	u, err := s.d.Store.UserByID(ctx, uid)
	if err != nil {
		return err
	}
	if u.TOTPSecretEnc == nil {
		return Error(http.StatusConflict, "totp_not_enabled", "two-step verification is not on")
	}
	checked, err := s.auth.CheckLogin(ctx, u.Username, req.CurrentPassword, req.TOTP, clientIP(r))
	var locked *auth.LockedError
	switch {
	case errors.As(err, &locked):
		if locked.JustLocked {
			s.noteFreshLock(r, &uid, u.Username)
		}
		return err // writeError answers 429 locked with Retry-After
	case errors.Is(err, auth.ErrInvalidCredentials):
		return errInvalidPassword()
	case errors.Is(err, auth.ErrTOTPRequired), errors.Is(err, auth.ErrInvalidTOTP):
		return errInvalidTOTP()
	case err != nil:
		return err
	}
	if checked.ID != uid {
		return errInvalidPassword()
	}
	if err := s.auth.DisableTOTP(ctx, uid); err != nil {
		return err
	}
	// Record the change before anything else can fail.
	s.Audit(r, "me.totp.disable", selfTarget(r), nil)
	if err := s.d.Store.DeleteUserSessions(ctx, uid, auth.HashSessionID(stateOf(r).who.SessionID)); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Server) handleListMyTokens(w http.ResponseWriter, r *http.Request) error {
	toks, err := s.d.Store.ListAPITokens(r.Context(), principal(r).UserID)
	if err != nil {
		return err
	}
	items := make([]apiTokenJSON, 0, len(toks))
	for i := range toks {
		items = append(items, toAPITokenJSON(&toks[i]))
	}
	WriteJSON(w, http.StatusOK, newList(items))
	return nil
}

func (s *Server) handleCreateMyToken(w http.ResponseWriter, r *http.Request) error {
	if err := requireSession(r); err != nil {
		return err
	}
	var req struct {
		Name      string `json:"name"`
		Scope     string `json:"scope"`
		ExpiresAt *int64 `json:"expires_at"`
	}
	if err := DecodeJSON(r, &req); err != nil {
		return err
	}
	req.Name = display.Clean(req.Name, 64)
	plain, tok, err := s.auth.CreateAPIToken(r.Context(), principal(r).UserID, req.Name, req.Scope, req.ExpiresAt)
	if errors.Is(err, auth.ErrInvalidTokenRequest) {
		return badRequest(`name must be 1 to 64 characters, scope "read" or "write", expires_at in the future or null`)
	}
	if err != nil {
		return err
	}
	s.Audit(r, "token.create", "token:"+strconv.FormatInt(tok.ID, 10), map[string]any{"name": tok.Name, "scope": tok.Scope})
	WriteJSON(w, http.StatusCreated, map[string]any{"api_token": toAPITokenJSON(tok), "token": plain})
	return nil
}

func (s *Server) handleDeleteMyToken(w http.ResponseWriter, r *http.Request) error {
	if err := requireSession(r); err != nil {
		return err
	}
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	if err := s.d.Store.DeleteAPIToken(r.Context(), principal(r).UserID, id); err != nil {
		return err
	}
	s.Audit(r, "token.delete", "token:"+strconv.FormatInt(id, 10), nil)
	w.WriteHeader(http.StatusNoContent)
	return nil
}
