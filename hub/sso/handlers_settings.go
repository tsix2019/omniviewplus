package sso

import (
	"errors"
	"net/http"
	"strings"

	"github.com/tsix2019/omniviewplus/hub/api"
	"github.com/tsix2019/omniviewplus/hub/display"
)

type settingsView struct {
	Settings
	RedirectURL string `json:"redirect_url"`
}

type providersView struct {
	Password          bool         `json:"password"`
	PasswordAdminOnly bool         `json:"password_admin_only"`
	OIDC              providerView `json:"oidc"`
}

type providerView struct {
	Enabled bool   `json:"enabled"`
	Label   string `json:"label"`
}

// writeSettings answers with cfg; the client secret is never sent, only
// the mask when one is stored (hasSecret).
func (s *Service) writeSettings(w http.ResponseWriter, cfg Settings, hasSecret bool) {
	cfg.ClientSecret = ""
	if hasSecret {
		cfg.ClientSecret = Mask
	}
	if cfg.RoleMap == nil {
		cfg.RoleMap = map[string]string{}
	}
	api.WriteJSON(w, http.StatusOK, settingsView{Settings: cfg, RedirectURL: s.redirectURL()})
}

// GET /api/v1/system/oidc
func (s *Service) handleGetSettings(w http.ResponseWriter, r *http.Request) error {
	cfg, sealed, err := s.loadStored(r.Context())
	if err != nil {
		return err
	}
	s.writeSettings(w, cfg, sealed != "")
	return nil
}

// PUT /api/v1/system/oidc
func (s *Service) handlePutSettings(w http.ResponseWriter, r *http.Request) error {
	var in Settings
	if err := api.DecodeJSON(r, &in); err != nil {
		return err
	}
	_, curSealed, err := s.loadStored(r.Context())
	if err != nil {
		return err
	}
	// The mask keeps the stored secret as it is, without decrypting it. With
	// nothing stored the mask means "no secret".
	keep := ""
	secretChanged := false
	switch {
	case in.ClientSecret == Mask && curSealed != "":
		keep = curSealed
	case in.ClientSecret == Mask:
		in.ClientSecret = ""
	default:
		secretChanged = in.ClientSecret != "" || curSealed != ""
	}
	if err := s.save(r.Context(), in, keep); err != nil {
		var ve *ValidationError
		if errors.As(err, &ve) {
			return api.Error(http.StatusBadRequest, ve.Code, ve.Message)
		}
		return err
	}
	saved, sealed, err := s.loadStored(r.Context())
	if err != nil {
		return err
	}
	// The audit detail never contains the secret.
	s.srv.Audit(r, "oidc.update", "oidc", map[string]any{
		"enabled":                saved.Enabled,
		"issuer":                 saved.Issuer,
		"client_id":              saved.ClientID,
		"auto_create":            saved.AutoCreate,
		"default_role":           saved.DefaultRole,
		"role_claim":             saved.RoleClaim,
		"role_map":               saved.RoleMap,
		"disable_password_login": saved.DisablePasswordLogin,
		"secret_changed":         secretChanged,
	})
	s.writeSettings(w, saved, sealed != "")
	return nil
}

// GET /api/v1/auth/providers (public). It exposes whether OIDC is offered and
// the button label, never the issuer, the client id or the secret, and it
// does not decrypt the secret.
func (s *Service) handleProviders(w http.ResponseWriter, r *http.Request) error {
	cfg, _, err := s.loadStored(r.Context())
	if err != nil {
		return err
	}
	enabled := cfg.Enabled && s.opt.PublicURL != ""
	api.WriteJSON(w, http.StatusOK, providersView{
		Password:          true,
		PasswordAdminOnly: enabled && cfg.DisablePasswordLogin,
		OIDC: providerView{
			Enabled: enabled,
			Label:   strings.TrimSpace(display.Clean(cfg.ButtonLabel, maxButtonLabel)),
		},
	})
	return nil
}
