package sso

import (
	"errors"
	"net/http"
	"strings"

	"github.com/tsix2019/omniviewplus/hub/api"
	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/store"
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

// linkState is what the caller has stored: the user row, whether the
// subject is a link of the current issuer (it signs in), and whether it is
// a dormant link of an earlier issuer (D21: it signs in nobody).
type linkState struct {
	user    *store.OIDCUser
	enabled bool
	linked  bool
	dormant bool
}

func (s *Service) loadLinkState(r *http.Request, p *auth.Principal) (linkState, error) {
	cfg, err := s.Load(r.Context())
	if err != nil {
		return linkState{}, err
	}
	u, err := s.opt.Store.OIDCUserByID(r.Context(), p.UserID)
	if err != nil {
		return linkState{}, err
	}
	linked := cfg.Issuer != "" && strings.HasPrefix(u.Subject, subjectKey(cfg.Issuer, ""))
	return linkState{
		user:    u,
		enabled: cfg.Enabled && s.opt.PublicURL != "",
		linked:  linked,
		dormant: u.Subject != "" && !linked,
	}, nil
}

// unlinkRefusal returns the error code that forbids DELETE, or "". Only a
// live link is protected: removing a dormant one cannot lock anybody out.
func (s *Service) unlinkRefusal(r *http.Request, p *auth.Principal, st linkState) (string, error) {
	if !st.linked {
		return "", nil
	}
	return s.unlinkBlock(r, p, st.user.HasPassword)
}

func (s *Service) writeMe(w http.ResponseWriter, r *http.Request, p *auth.Principal) error {
	st, err := s.loadLinkState(r, p)
	if err != nil {
		return err
	}
	// can_unlink says what DELETE would do: true when there is a subject
	// to remove (live or dormant) and removing it is allowed.
	v := meView{Enabled: st.enabled, Linked: st.linked}
	if st.linked || st.dormant {
		block, err := s.unlinkRefusal(r, p, st)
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
// Any stored subject is removed unless that would leave the user without a
// way to sign in; a dormant one (D21) is always removable. The action is
// audited as user.oidc_unlink even when nothing was linked, as logout is
// without a session. Sessions are not ended.
func (s *Service) handleMeUnlink(w http.ResponseWriter, r *http.Request) error {
	p, err := principal(r)
	if err != nil {
		return err
	}
	st, err := s.loadLinkState(r, p)
	if err != nil {
		return err
	}
	detail := map[string]any{"linked": false}
	if st.linked || st.dormant {
		block, err := s.unlinkRefusal(r, p, st)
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
		detail = map[string]any{"linked": true, "dormant": st.dormant}
	}
	s.srv.AuditAs(r, &p.UserID, p.Username, "user.oidc_unlink", userTarget(p.UserID), detail)
	return s.writeMe(w, r, p)
}
