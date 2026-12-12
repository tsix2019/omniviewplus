package sso

import (
	"errors"
	"net/http"
	"strings"

	"github.com/tsix2019/omniviewplus/hub/api"
	"github.com/tsix2019/omniviewplus/hub/auth"
)

type meView struct {
	Enabled   bool `json:"enabled"`
	Linked    bool `json:"linked"`
	CanUnlink bool `json:"can_unlink"`
}

func principal(r *http.Request) (*auth.Principal, error) {
	p, ok := auth.FromContext(r.Context())
	if !ok {
		return nil, api.Error(http.StatusUnauthorized, "unauthorized", "sign in first")
	}
	return p, nil
}

// asAPIError turns the *httpError of the shared flow code (errDisabled,
// errRateLimited) into the api.Error that routes registered with Handle return.
func asAPIError(err error) error {
	var he *httpError
	if errors.As(err, &he) {
		return api.Error(he.Status, he.Code, he.Message)
	}
	return err
}

// unlinkBlock returns the error code that forbids unlinking, or "".
// Admins always keep password login, so unlinking never locks out an admin
// who has a password; one without (created by OIDC) gets no_password.
func (s *Service) unlinkBlock(r *http.Request, p *auth.Principal, hasPassword bool) (string, error) {
	if !hasPassword {
		return "no_password", nil
	}
	if p.Role == auth.RoleAdmin {
		return "", nil
	}
	restricted, err := s.passwordLoginRestricted(r)
	if err != nil {
		return "", err
	}
	if restricted {
		return "password_login_disabled", nil
	}
	return "", nil
}

// passwordLoginRestricted mirrors the login handler's check: the stored
// flag applies only while public_url is configured (A6-2).
func (s *Service) passwordLoginRestricted(r *http.Request) (bool, error) {
	if s.opt.PublicURL == "" {
		return false, nil
	}
	return s.opt.Store.PasswordLoginRestricted(r.Context())
}

func (s *Service) writeMe(w http.ResponseWriter, r *http.Request, p *auth.Principal) error {
	cfg, err := s.Load(r.Context())
	if err != nil {
		return err
	}
	u, err := s.opt.Store.OIDCUserByID(r.Context(), p.UserID)
	if err != nil {
		return err
	}
	// D21: a subject of an earlier issuer is a dormant link; it no longer
	// signs in, so it is reported as not linked.
	v := meView{
		Enabled: cfg.Enabled && s.opt.PublicURL != "",
		Linked:  cfg.Issuer != "" && strings.HasPrefix(u.Subject, subjectKey(cfg.Issuer, "")),
	}
	if v.Linked {
		block, err := s.unlinkBlock(r, p, u.HasPassword)
		if err != nil {
			return err
		}
		v.CanUnlink = block == ""
	}
	api.WriteJSON(w, http.StatusOK, v)
	return nil
}

// GET /api/v1/me/oidc
func (s *Service) handleMeGet(w http.ResponseWriter, r *http.Request) error {
	p, err := principal(r)
	if err != nil {
		return err
	}
	return s.writeMe(w, r, p)
}

// POST /api/v1/me/oidc/link
//
// D24: linking adds a sign-in path that skips the password and the local
// TOTP (D25), so it needs what a sign-in needs: the current password and,
// when TOTP is on, a code, checked through the sign-in check with its
// lockout. The order keeps cheap refusals first and the password check
// unreachable for requests that could not link anyway: session only, the
// per-client flow limit, OIDC enabled, then the password, then discovery.
// The flow is bound to the caller (LinkUser), and the callback requires
// that user's session, so nobody can put an identity onto another account.
func (s *Service) handleMeLink(w http.ResponseWriter, r *http.Request) error {
	p, err := principal(r)
	if err != nil {
		return err
	}
	if err := api.RequireSession(r); err != nil {
		return err
	}
	if err := s.limit(w, r); err != nil {
		return asAPIError(err)
	}
	var req struct {
		CurrentPassword string `json:"current_password"`
		TOTP            string `json:"totp"`
	}
	if err := api.DecodeJSON(r, &req); err != nil {
		return err
	}
	cfg, err := s.enabledSettings(r.Context())
	if err != nil {
		return asAPIError(err)
	}
	if err := s.srv.Reauthenticate(r, req.CurrentPassword, req.TOTP, "user.oidc_link_fail"); err != nil {
		return err
	}
	authURL, err := s.beginWith(w, r, cfg, flowState{LinkUser: p.UserID})
	if errors.Is(err, errProviderUnreachable) {
		return api.Error(http.StatusBadGateway, "oidc_provider_unreachable", "the identity provider could not be reached")
	}
	if err != nil {
		return err
	}
	s.srv.AuditAs(r, &p.UserID, p.Username, "user.oidc_link_start", userTarget(p.UserID), nil)
	w.Header().Set("Cache-Control", "no-store")
	api.WriteJSON(w, http.StatusOK, map[string]string{"redirect_url": authURL})
	return nil
}

// DELETE /api/v1/me/oidc
//
// Any stored subject is removed, a dormant one (D21) included, unless that
// would leave the user without a way to sign in. Sessions are not ended.
func (s *Service) handleMeUnlink(w http.ResponseWriter, r *http.Request) error {
	p, err := principal(r)
	if err != nil {
		return err
	}
	u, err := s.opt.Store.OIDCUserByID(r.Context(), p.UserID)
	if err != nil {
		return err
	}
	if u.Subject != "" {
		block, err := s.unlinkBlock(r, p, u.HasPassword)
		if err != nil {
			return err
		}
		switch block {
		case "no_password":
			return api.Error(http.StatusConflict, block, "this account has no password; an administrator has to set one before it can be unlinked")
		case "password_login_disabled":
			return api.Error(http.StatusConflict, block, "password sign-in is limited to admins; unlinking would lock this account")
		}
		if err := s.opt.Store.UnlinkOIDCSubject(r.Context(), p.UserID); err != nil {
			return err
		}
		s.srv.AuditAs(r, &p.UserID, p.Username, "user.oidc_unlink", userTarget(p.UserID), nil)
	}
	return s.writeMe(w, r, p)
}
