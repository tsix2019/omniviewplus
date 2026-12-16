// Package mcpserver is the read-only Model Context Protocol endpoint (/mcp)
// and its on/off setting.
package mcpserver

import (
	"context"
	"net/http"
	"strings"

	"github.com/tsix2019/omniviewplus/hub/api"
	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/store"
)

// SettingEnabled is the settings key; "true" turns the endpoint on. A missing
// row means off.
const SettingEnabled = "mcp.enabled"

// SettingsReader is the part of *store.Store the gate needs.
type SettingsReader interface {
	GetSetting(ctx context.Context, key string) (string, bool, error)
}

// Enabled reports whether an admin turned the endpoint on.
func Enabled(ctx context.Context, st SettingsReader) (bool, error) {
	v, ok, err := st.GetSetting(ctx, SettingEnabled)
	if err != nil {
		return false, err
	}
	return ok && v == "true", nil
}

// EndpointURL is the URL clients connect to, or "" without a public URL.
func EndpointURL(publicURL string) string {
	if publicURL == "" {
		return ""
	}
	return strings.TrimRight(publicURL, "/") + "/mcp"
}

// Settings serves GET/PUT /api/v1/system/mcp.
type Settings struct {
	st        *store.Store
	publicURL string
	srv       *api.Server
}

func NewSettings(st *store.Store, publicURL string) *Settings {
	return &Settings{st: st, publicURL: publicURL}
}

func (s *Settings) RegisterRoutes(srv *api.Server) {
	s.srv = srv
	srv.Handle("GET /api/v1/system/mcp", auth.RoleAdmin, s.get)
	srv.Handle("PUT /api/v1/system/mcp", auth.RoleAdmin, s.put)
}

type settingsBody struct {
	Enabled  bool   `json:"enabled"`
	Endpoint string `json:"endpoint"`
}

func (s *Settings) current(ctx context.Context) (settingsBody, error) {
	on, err := Enabled(ctx, s.st)
	if err != nil {
		return settingsBody{}, err
	}
	return settingsBody{Enabled: on, Endpoint: EndpointURL(s.publicURL)}, nil
}

func (s *Settings) get(w http.ResponseWriter, r *http.Request) error {
	body, err := s.current(r.Context())
	if err != nil {
		return err
	}
	api.WriteJSON(w, http.StatusOK, body)
	return nil
}

func (s *Settings) put(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Enabled *bool `json:"enabled"`
	}
	if err := api.DecodeJSON(r, &in); err != nil {
		return err
	}
	if in.Enabled == nil {
		return api.Error(http.StatusBadRequest, "bad_request", "enabled (true or false) is required")
	}
	value := "false"
	if *in.Enabled {
		value = "true"
	}
	if err := s.st.SetSetting(r.Context(), SettingEnabled, value); err != nil {
		return err
	}
	s.srv.Audit(r, "mcp.settings", "setting:"+SettingEnabled, map[string]bool{"enabled": *in.Enabled})
	body, err := s.current(r.Context())
	if err != nil {
		return err
	}
	api.WriteJSON(w, http.StatusOK, body)
	return nil
}
