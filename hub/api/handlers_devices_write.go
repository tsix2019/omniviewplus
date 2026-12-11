package api

import (
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/display"
	"github.com/tsix2019/omniviewplus/hub/ingest"
	"github.com/tsix2019/omniviewplus/hub/store"
	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
)

func init() { registrars = append(registrars, (*Server).registerDeviceWriteRoutes) }

func (s *Server) registerDeviceWriteRoutes() {
	s.Handle("POST /api/v1/devices", auth.RoleOperator, s.handleCreateDevice)
	s.Handle("PATCH /api/v1/devices/{id}", auth.RoleOperator, s.handlePatchDevice)
	s.Handle("DELETE /api/v1/devices/{id}", auth.RoleOperator, s.handleDeleteDevice)
	s.Handle("POST /api/v1/devices/{id}/rotate-token", auth.RoleOperator, s.handleRotateDeviceToken)
	s.Handle("POST /api/v1/devices/{id}/inventory/refresh", auth.RoleOperator, s.handleRefreshInventory)
	s.Handle("GET /api/v1/enroll-tokens", auth.RoleOperator, s.handleListEnrollTokens)
	s.Handle("POST /api/v1/enroll-tokens", auth.RoleOperator, s.handleCreateEnrollToken)
	s.Handle("DELETE /api/v1/enroll-tokens/{id}", auth.RoleOperator, s.handleDeleteEnrollToken)
}

const (
	maxNameLen  = 64
	maxGroupLen = 64
	maxNoteLen  = 512
)

// cleanText strips control characters, bidi controls (display.Clean) and
// surrounding spaces and enforces a length in characters. min is 0 or 1.
func cleanText(field, v string, min, max int) (string, error) {
	v = strings.TrimSpace(display.Clean(v, 4*max))
	if n := utf8.RuneCountInString(v); n < min || n > max {
		return "", badRequest(fmt.Sprintf("%s must be %d to %d characters long", field, min, max))
	}
	return v, nil
}

// installJSON is the InstallCommands schema.
type installJSON struct {
	Sh  string `json:"sh"`
	Ps1 string `json:"ps1"`
}

// safeBaseRe is the character whitelist for a hub address that is written
// into install commands and install scripts.
var safeBaseRe = regexp.MustCompile(`^https?://[A-Za-z0-9.\-:\[\]]+(/[A-Za-z0-9._~\-/%]*)?$`)

// SafeBaseURL reports whether s may be written into an install command or
// install script: http(s), then only host, port and path characters.
func SafeBaseURL(s string) bool { return safeBaseRe.MatchString(s) }

// BaseURL is the address agents should use: publicURL (the public_url
// setting) without trailing slashes when set, otherwise the scheme from
// IsHTTPS and the request's Host. X-Forwarded-Host is never consulted. It
// returns "" when the result fails SafeBaseURL. The panel's install commands
// and the served install scripts both use it, so they always agree.
func BaseURL(r *http.Request, publicURL string) string {
	base := strings.TrimRight(publicURL, "/")
	if base == "" {
		scheme := "http://"
		if IsHTTPS(r) {
			scheme = "https://"
		}
		base = scheme + r.Host
	}
	// The base ends up inside a shell command, whatever its source.
	if !SafeBaseURL(base) {
		return ""
	}
	return base
}

func (s *Server) baseURL(r *http.Request) (string, error) {
	base := BaseURL(r, s.publicURL())
	if base == "" {
		return "", badRequest("cannot derive a safe hub address; set public_url")
	}
	return base, nil
}

// installCommands renders the one-line installers. flag is "token" or "enroll-token".
func installCommands(base, flag, token string) installJSON {
	psFlag := "Token"
	if flag == "enroll-token" {
		psFlag = "EnrollToken"
	}
	return installJSON{
		Sh:  fmt.Sprintf("curl -fsSL %s/install.sh | sh -s -- --hub %s --%s %s", base, base, flag, token),
		Ps1: fmt.Sprintf("& ([scriptblock]::Create((irm %s/install.ps1))) -Hub %s -%s %s", base, base, psFlag, token),
	}
}

func deviceTarget(id int64) string { return "device:" + strconv.FormatInt(id, 10) }

func (s *Server) handleCreateDevice(w http.ResponseWriter, r *http.Request) error {
	var req struct {
		Name  string `json:"name"`
		Group string `json:"group"`
		Note  string `json:"note"`
	}
	if err := DecodeJSON(r, &req); err != nil {
		return err
	}
	name, err := cleanText("name", req.Name, 1, maxNameLen)
	if err != nil {
		return err
	}
	group, err := cleanText("group", req.Group, 0, maxGroupLen)
	if err != nil {
		return err
	}
	note, err := cleanText("note", req.Note, 0, maxNoteLen)
	if err != nil {
		return err
	}
	base, err := s.baseURL(r)
	if err != nil {
		return err
	}
	plain, hash := ingest.NewToken(ingest.PrefixDevice)
	id, err := s.d.Store.CreateDevice(r.Context(), name, group, hash, "")
	if err != nil {
		return err
	}
	if note != "" {
		if err := s.d.Store.UpdateDeviceMeta(r.Context(), id, nil, nil, &note); err != nil {
			return err
		}
	}
	d, err := s.d.Store.GetDevice(r.Context(), id)
	if err != nil {
		return err
	}
	s.Audit(r, "device.create", deviceTarget(id), map[string]any{"name": name, "group": group})
	w.Header().Set("Cache-Control", "no-store")
	WriteJSON(w, http.StatusCreated, map[string]any{
		"device":  s.toDeviceJSON(d),
		"token":   plain,
		"install": installCommands(base, "token", plain),
	})
	return nil
}

func (s *Server) handlePatchDevice(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	var req struct {
		Name  *string `json:"name"`
		Group *string `json:"group"`
		Note  *string `json:"note"`
	}
	if err := DecodeJSON(r, &req); err != nil {
		return err
	}
	changed := map[string]any{}
	for _, f := range []struct {
		field    string
		ptr      *string
		min, max int
	}{{"name", req.Name, 1, maxNameLen}, {"group", req.Group, 0, maxGroupLen}, {"note", req.Note, 0, maxNoteLen}} {
		if f.ptr == nil {
			continue
		}
		v, err := cleanText(f.field, *f.ptr, f.min, f.max)
		if err != nil {
			return err
		}
		*f.ptr = v
		changed[f.field] = v
	}
	if len(changed) == 0 {
		return badRequest("nothing to change: send name, group or note")
	}
	if err := s.d.Store.UpdateDeviceMeta(r.Context(), id, req.Name, req.Group, req.Note); err != nil {
		return err
	}
	d, err := s.d.Store.GetDevice(r.Context(), id)
	if err != nil {
		return err
	}
	s.Audit(r, "device.update", deviceTarget(id), changed)
	dev, err := s.toDeviceJSONWithCaps(r.Context(), d)
	if err != nil {
		return err
	}
	WriteJSON(w, http.StatusOK, dev)
	return nil
}

func (s *Server) handleDeleteDevice(w http.ResponseWriter, r *http.Request) error {
	d, err := s.deviceFromPath(r)
	if err != nil {
		return err
	}
	if err := s.d.Store.DeleteDevice(r.Context(), d.ID); err != nil {
		return err
	}
	s.d.Store.ForgetDevice(d.ID)
	s.ing.Disconnect(d.ID, ovpv1.CloseBadToken)
	s.Audit(r, "device.delete", deviceTarget(d.ID), map[string]any{"name": d.Name})
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Server) handleRotateDeviceToken(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	base, err := s.baseURL(r)
	if err != nil {
		return err
	}
	plain, hash := ingest.NewToken(ingest.PrefixDevice)
	if err := s.d.Store.SetDeviceTokenHash(r.Context(), id, hash); err != nil {
		return err
	}
	s.d.Store.ForgetDevice(id)
	s.ing.Disconnect(id, ovpv1.CloseBadToken)
	s.Audit(r, "device.rotate_token", deviceTarget(id), nil)
	w.Header().Set("Cache-Control", "no-store")
	WriteJSON(w, http.StatusOK, map[string]any{"token": plain, "install": installCommands(base, "token", plain)})
	return nil
}

func (s *Server) handleRefreshInventory(w http.ResponseWriter, r *http.Request) error {
	d, err := s.deviceFromPath(r)
	if err != nil {
		return err
	}
	sent := s.ing.RefreshHardware(d.ID)
	s.Audit(r, "device.inventory_refresh", deviceTarget(d.ID), map[string]any{"sent": sent})
	WriteJSON(w, http.StatusOK, map[string]bool{"sent": sent})
	return nil
}

// enrollTokenJSON is the EnrollToken schema.
type enrollTokenJSON struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	Group     string `json:"group"`
	ExpiresAt *int64 `json:"expires_at"`
	MaxUses   int    `json:"max_uses"`
	Uses      int    `json:"uses"`
	CreatedAt int64  `json:"created_at"`
}

func toEnrollTokenJSON(t *store.EnrollTokenRow) enrollTokenJSON {
	return enrollTokenJSON{ID: t.ID, Name: t.Name, Group: t.Group, ExpiresAt: t.ExpiresAt, MaxUses: t.MaxUses, Uses: t.Uses, CreatedAt: t.CreatedAt}
}

func (s *Server) handleListEnrollTokens(w http.ResponseWriter, r *http.Request) error {
	toks, err := s.d.Store.ListEnrollTokens(r.Context())
	if err != nil {
		return err
	}
	items := make([]enrollTokenJSON, 0, len(toks))
	for i := range toks {
		items = append(items, toEnrollTokenJSON(&toks[i]))
	}
	WriteJSON(w, http.StatusOK, newList(items))
	return nil
}

func (s *Server) handleCreateEnrollToken(w http.ResponseWriter, r *http.Request) error {
	var req struct {
		Name      string `json:"name"`
		Group     string `json:"group"`
		ExpiresAt *int64 `json:"expires_at"`
		MaxUses   int    `json:"max_uses"`
	}
	if err := DecodeJSON(r, &req); err != nil {
		return err
	}
	name, err := cleanText("name", req.Name, 1, maxNameLen)
	if err != nil {
		return err
	}
	group, err := cleanText("group", req.Group, 0, maxGroupLen)
	if err != nil {
		return err
	}
	now := s.d.Clock.Now().UnixMilli()
	if req.ExpiresAt != nil && *req.ExpiresAt <= now {
		return badRequest("expires_at must be in the future")
	}
	if req.MaxUses < 0 || req.MaxUses > 100000 {
		return badRequest("max_uses must be between 0 and 100000")
	}
	base, err := s.baseURL(r)
	if err != nil {
		return err
	}
	plain, hash := ingest.NewToken(ingest.PrefixEnroll)
	id, err := s.d.Store.CreateEnrollToken(r.Context(), name, hash, group, req.ExpiresAt, req.MaxUses, now)
	if err != nil {
		return err
	}
	s.Audit(r, "enroll_token.create", "enroll_token:"+strconv.FormatInt(id, 10), map[string]any{"name": name, "group": group, "max_uses": req.MaxUses})
	w.Header().Set("Cache-Control", "no-store")
	WriteJSON(w, http.StatusCreated, map[string]any{
		"enroll_token": enrollTokenJSON{ID: id, Name: name, Group: group, ExpiresAt: req.ExpiresAt, MaxUses: req.MaxUses, CreatedAt: now},
		"token":        plain,
		"install":      installCommands(base, "enroll-token", plain),
	})
	return nil
}

func (s *Server) handleDeleteEnrollToken(w http.ResponseWriter, r *http.Request) error {
	id, err := pathID(r, "id")
	if err != nil {
		return err
	}
	if err := s.d.Store.DeleteEnrollToken(r.Context(), id); err != nil {
		return err
	}
	s.Audit(r, "enroll_token.delete", "enroll_token:"+strconv.FormatInt(id, 10), nil)
	w.WriteHeader(http.StatusNoContent)
	return nil
}
