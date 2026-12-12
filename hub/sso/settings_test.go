package sso

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/hubtest"
)

const (
	settingsPath  = "/api/v1/system/oidc"
	providersPath = "/api/v1/auth/providers"
)

type settingsBody struct {
	Settings
	RedirectURL string `json:"redirect_url"`
}

func TestSettings_DefaultsAndContract(t *testing.T) {
	e, _ := newFixture(t, hubtest.Origin, nil)
	// The read-scope admin token may read. Do checks the body against the
	// OIDCSettings schema in openapi.yaml.
	resp := e.Do(hubtest.ReadOnly, http.MethodGet, settingsPath, nil)
	if resp.Status != http.StatusOK {
		t.Fatalf("GET = %d: %s", resp.Status, resp.Body)
	}
	var got settingsBody
	resp.JSON(&got)
	if got.Enabled || got.Scopes != "openid profile email" || got.DefaultRole != "viewer" ||
		got.ClientSecret != "" || got.RoleMap == nil || len(got.RoleMap) != 0 || got.AutoCreate || got.DisablePasswordLogin {
		t.Fatalf("defaults = %+v", got)
	}
	if got.RedirectURL != hubtest.Origin+"/api/v1/auth/oidc/callback" {
		t.Fatalf("redirect_url = %q", got.RedirectURL)
	}
}

func TestSettings_RedirectURLIgnoresTrailingSlash(t *testing.T) {
	_, svc := newFixture(t, hubtest.Origin+"/", nil)
	if got := svc.redirectURL(); got != hubtest.Origin+"/api/v1/auth/oidc/callback" {
		t.Fatalf("redirectURL = %q", got)
	}
}

func TestSettings_PutMasksAndEncryptsSecret(t *testing.T) {
	ctx := context.Background()
	e, svc := newFixture(t, hubtest.Origin, nil)

	resp := e.Do(auth.RoleAdmin, http.MethodPut, settingsPath, validSettings())
	if resp.Status != http.StatusOK {
		t.Fatalf("PUT = %d: %s", resp.Status, resp.Body)
	}
	var got settingsBody
	resp.JSON(&got)
	if got.ClientSecret != Mask || !got.Enabled || got.ButtonLabel != "Company SSO" || got.RoleMap["ovp-admins"] != "admin" {
		t.Fatalf("PUT response = %+v", got)
	}

	// The database holds no plaintext secret, in settings or in the audit log.
	if err := e.Store.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	var leaks int
	if err := e.Store.Reader().QueryRow(
		`SELECT (SELECT COUNT(*) FROM settings WHERE value LIKE '%s3cr3t-value%')
		      + (SELECT COUNT(*) FROM audit_log WHERE detail LIKE '%s3cr3t-value%')`).Scan(&leaks); err != nil {
		t.Fatal(err)
	}
	if leaks != 0 {
		t.Fatal("client secret stored in plaintext")
	}
	raw, ok, err := e.Store.GetSetting(ctx, "oidc.client_secret")
	if err != nil || !ok || raw == "" {
		t.Fatalf("oidc.client_secret row: %q %v %v", raw, ok, err)
	}
	var audits int
	if err := e.Store.Reader().QueryRow(`SELECT COUNT(*) FROM audit_log WHERE action = 'oidc.update' AND target = 'oidc'`).Scan(&audits); err != nil || audits != 1 {
		t.Fatalf("audit rows = %d, %v", audits, err)
	}

	// Load decrypts it.
	cfg, err := svc.Load(ctx)
	if err != nil || cfg.ClientSecret != "s3cr3t-value" {
		t.Fatalf("Load secret = %q, %v", cfg.ClientSecret, err)
	}

	// Every reader sees the mask, the read-scope token included.
	for _, role := range []auth.Role{auth.RoleAdmin, hubtest.ReadOnly} {
		resp := e.Do(role, http.MethodGet, settingsPath, nil)
		if resp.Status != http.StatusOK || strings.Contains(string(resp.Body), "s3cr3t-value") {
			t.Fatalf("%s GET = %d %s", role, resp.Status, resp.Body)
		}
		var view settingsBody
		resp.JSON(&view)
		if view.ClientSecret != Mask {
			t.Fatalf("%s GET client_secret = %q, want the mask", role, view.ClientSecret)
		}
	}

	// Submitting the mask keeps the stored secret.
	in := validSettings()
	in.ClientSecret = Mask
	in.ButtonLabel = "SSO"
	if resp := e.Do(auth.RoleAdmin, http.MethodPut, settingsPath, in); resp.Status != http.StatusOK {
		t.Fatalf("PUT with mask = %d: %s", resp.Status, resp.Body)
	}
	cfg, _ = svc.Load(ctx)
	if cfg.ClientSecret != "s3cr3t-value" || cfg.ButtonLabel != "SSO" {
		t.Fatalf("after masked PUT: %+v", cfg)
	}

	// A new secret replaces it; the audit entry says so without the value.
	in.ClientSecret = "n3w-s3cr3t"
	if resp := e.Do(auth.RoleAdmin, http.MethodPut, settingsPath, in); resp.Status != http.StatusOK {
		t.Fatalf("PUT new secret = %d: %s", resp.Status, resp.Body)
	}
	cfg, _ = svc.Load(ctx)
	if cfg.ClientSecret != "n3w-s3cr3t" {
		t.Fatalf("after new secret: %q", cfg.ClientSecret)
	}
	if err := e.Store.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	var changed, newLeaks int
	if err := e.Store.Reader().QueryRow(
		`SELECT (SELECT COUNT(*) FROM audit_log WHERE action = 'oidc.update' AND detail LIKE '%"secret_changed":true%'),
		        (SELECT COUNT(*) FROM audit_log WHERE detail LIKE '%n3w-s3cr3t%')
		      + (SELECT COUNT(*) FROM settings WHERE value LIKE '%n3w-s3cr3t%')`).Scan(&changed, &newLeaks); err != nil {
		t.Fatal(err)
	}
	if changed != 2 || newLeaks != 0 {
		t.Fatalf("audit secret_changed rows = %d (want 2: first PUT and replacement), leaks = %d", changed, newLeaks)
	}

	// An empty secret clears it, which is only valid while disabled.
	in.ClientSecret = ""
	if resp := e.Do(auth.RoleAdmin, http.MethodPut, settingsPath, in); resp.Status != http.StatusBadRequest {
		t.Fatalf("enabled without secret = %d, want 400", resp.Status)
	}
	in.Enabled = false
	if resp := e.Do(auth.RoleAdmin, http.MethodPut, settingsPath, in); resp.Status != http.StatusOK {
		t.Fatalf("disable and clear = %d: %s", resp.Status, resp.Body)
	}
	cfg, _ = svc.Load(ctx)
	if cfg.ClientSecret != "" || cfg.Enabled {
		t.Fatalf("after clear: %+v", cfg)
	}
	// The mask with nothing stored is refused with its own message, enabled
	// or not: it is a copy of a masked view, not a secret.
	for _, enabled := range []bool{true, false} {
		in.Enabled, in.ClientSecret = enabled, Mask
		resp := e.Do(auth.RoleAdmin, http.MethodPut, settingsPath, in)
		if resp.Status != http.StatusBadRequest || resp.ErrorCode() != "bad_request" ||
			!strings.Contains(string(resp.Body), "no secret is stored") {
			t.Fatalf("enabled=%v: mask without a stored secret = %d %s", enabled, resp.Status, resp.Body)
		}
	}
}

func TestSettings_Validation(t *testing.T) {
	e, _ := newFixture(t, hubtest.Origin, nil)
	tooMany := map[string]string{}
	for i := range 51 {
		tooMany[fmt.Sprintf("g%d", i)] = "viewer"
	}
	cases := []struct {
		name string
		mut  func(*Settings)
	}{
		{"bad default role", func(s *Settings) { s.DefaultRole = "root" }},
		{"admin default role", func(s *Settings) { s.DefaultRole = "admin" }},
		{"none default role without role claim", func(s *Settings) { s.DefaultRole = "none"; s.RoleClaim = "" }},
		{"bad mapped role", func(s *Settings) { s.RoleMap = map[string]string{"g": "owner"} }},
		{"none as mapped role", func(s *Settings) { s.RoleMap = map[string]string{"g": "none"} }},
		{"empty map key", func(s *Settings) { s.RoleMap = map[string]string{"": "viewer"} }},
		{"map key of control characters only", func(s *Settings) { s.RoleMap = map[string]string{"\u202e\x07": "viewer"} }},
		{"map key too long", func(s *Settings) { s.RoleMap = map[string]string{strings.Repeat("k", 129): "viewer"} }},
		{"map keys equal after cleaning", func(s *Settings) {
			s.RoleMap = map[string]string{"ops": "viewer", "o\u202eps": "admin"}
		}},
		{"too many map entries", func(s *Settings) { s.RoleMap = tooMany }},
		{"scopes without openid", func(s *Settings) { s.Scopes = "profile email" }},
		{"issuer without scheme", func(s *Settings) { s.Issuer = "idp.example.com" }},
		{"issuer with other scheme", func(s *Settings) { s.Issuer = "ftp://idp.example.com" }},
		{"http issuer on a LAN host", func(s *Settings) { s.Issuer = "http://192.168.1.10:8080/realms/ovp" }},
		{"http issuer on a public name", func(s *Settings) { s.Issuer = "http://idp.example.com" }},
		{"http issuer on a name under localhost", func(s *Settings) { s.Issuer = "http://idp.localhost.example.com" }},
		{"issuer with user info", func(s *Settings) { s.Issuer = "https://user:pw@idp.example.com" }},
		{"issuer with query", func(s *Settings) { s.Issuer = "https://idp.example.com/?tenant=1" }},
		{"issuer with fragment", func(s *Settings) { s.Issuer = "https://idp.example.com/#x" }},
		{"bad issuer while disabled", func(s *Settings) { s.Enabled = false; s.Issuer = "http://idp.example.com" }},
		{"missing issuer", func(s *Settings) { s.Issuer = "" }},
		{"missing client id", func(s *Settings) { s.ClientID = " " }},
		{"label too long", func(s *Settings) { s.ButtonLabel = strings.Repeat("x", 65) }},
		{"role claim too long", func(s *Settings) { s.RoleClaim = strings.Repeat("c", 129) }},
		{"password lock without oidc", func(s *Settings) { s.Enabled = false; s.DisablePasswordLogin = true }},
		{"partially masked secret", func(s *Settings) { s.ClientSecret = "abc" + Mask }},
		{"mask with a suffix", func(s *Settings) { s.ClientSecret = Mask + "x" }},
		{"mask twice", func(s *Settings) { s.ClientSecret = Mask + Mask }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			in := validSettings()
			c.mut(&in)
			resp := e.Do(auth.RoleAdmin, http.MethodPut, settingsPath, in)
			if resp.Status != http.StatusBadRequest || resp.ErrorCode() != "bad_request" {
				t.Fatalf("got %d %s", resp.Status, resp.Body)
			}
		})
	}

	// Unknown fields are rejected: redirect_url is read-only and must not be sent back.
	resp := e.Do(auth.RoleAdmin, http.MethodPut, settingsPath, map[string]any{"enabled": false, "redirect_url": "x"})
	if resp.Status != http.StatusBadRequest {
		t.Fatalf("unknown field = %d, want 400", resp.Status)
	}

	// Empty scopes and role fall back to the defaults.
	in := validSettings()
	in.Scopes, in.DefaultRole, in.RoleMap = "", "", nil
	resp = e.Do(auth.RoleAdmin, http.MethodPut, settingsPath, in)
	if resp.Status != http.StatusOK {
		t.Fatalf("defaults on PUT = %d: %s", resp.Status, resp.Body)
	}
	var got settingsBody
	resp.JSON(&got)
	if got.Scopes != "openid profile email" || got.DefaultRole != "viewer" || got.RoleMap == nil {
		t.Fatalf("defaults on PUT: %+v", got)
	}
}

// Decision D22: https, or http for a loopback host only.
func TestSettings_IssuerAccepted(t *testing.T) {
	e, svc := newFixture(t, hubtest.Origin, nil)
	for _, issuer := range []string{
		"https://idp.example.com",
		"https://idp.example.com/realms/ovp",
		"https://idp.example.com:8443/application/o/ovp/",
		"http://localhost:8080/realms/ovp",
		"http://LOCALHOST:8080",
		"http://127.0.0.1:5556/dex",
		"http://127.10.0.1",
		"http://[::1]:9000",
	} {
		in := validSettings()
		in.Issuer = issuer
		resp := e.Do(auth.RoleAdmin, http.MethodPut, settingsPath, in)
		if resp.Status != http.StatusOK {
			t.Fatalf("issuer %q = %d %s", issuer, resp.Status, resp.Body)
		}
		cfg, err := svc.Load(context.Background())
		if err != nil || cfg.Issuer != issuer {
			t.Fatalf("issuer %q stored as %q, %v", issuer, cfg.Issuer, err)
		}
	}
}

// Decision D23: default_role none is accepted with a role claim, and admin
// can still be granted through role_map.
func TestSettings_DefaultRoleNone(t *testing.T) {
	e, svc := newFixture(t, hubtest.Origin, nil)
	in := validSettings()
	in.DefaultRole = "none"
	resp := e.Do(auth.RoleAdmin, http.MethodPut, settingsPath, in)
	if resp.Status != http.StatusOK {
		t.Fatalf("PUT none = %d %s", resp.Status, resp.Body)
	}
	var got settingsBody
	resp.JSON(&got)
	if got.DefaultRole != "none" || got.RoleMap["ovp-admins"] != "admin" {
		t.Fatalf("PUT none response = %+v", got)
	}
	if cfg, err := svc.Load(context.Background()); err != nil || cfg.DefaultRole != "none" {
		t.Fatalf("Load = %+v, %v", cfg, err)
	}
	if resp := e.Do(hubtest.ReadOnly, http.MethodGet, settingsPath, nil); resp.Status != http.StatusOK {
		t.Fatalf("GET with none = %d %s", resp.Status, resp.Body)
	}
}

// Decision A3-1: text that is shown (the public button label) or matched
// (the role claim and role_map keys) is cleaned of control and bidi
// characters before the length checks.
func TestSettings_CleansText(t *testing.T) {
	e, svc := newFixture(t, hubtest.Origin, nil)
	in := validSettings()
	in.ButtonLabel = "  Sign in \u202egnp.exe\x07  "
	in.RoleClaim = " realm_access.\u2066roles\r\n"
	in.RoleMap = map[string]string{" ovp-\u202eadmins\t": "admin"}
	if resp := e.Do(auth.RoleAdmin, http.MethodPut, settingsPath, in); resp.Status != http.StatusOK {
		t.Fatalf("PUT = %d %s", resp.Status, resp.Body)
	}
	cfg, err := svc.Load(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if cfg.ButtonLabel != "Sign in gnp.exe" || cfg.RoleClaim != "realm_access.roles" {
		t.Fatalf("cleaned label %q, claim %q", cfg.ButtonLabel, cfg.RoleClaim)
	}
	if len(cfg.RoleMap) != 1 || cfg.RoleMap["ovp-admins"] != "admin" {
		t.Fatalf("cleaned role_map = %q", cfg.RoleMap)
	}

	// 64 visible characters plus bidi controls fit.
	in.ButtonLabel = strings.Repeat("\u202ex", 64)
	if resp := e.Do(auth.RoleAdmin, http.MethodPut, settingsPath, in); resp.Status != http.StatusOK {
		t.Fatalf("64 characters after cleaning = %d %s", resp.Status, resp.Body)
	}
}

func TestSettings_RequiresPublicURL(t *testing.T) {
	e, _ := newFixture(t, "", nil)
	resp := e.Do(auth.RoleAdmin, http.MethodPut, settingsPath, validSettings())
	if resp.Status != http.StatusBadRequest || resp.ErrorCode() != "public_url_required" {
		t.Fatalf("got %d %s", resp.Status, resp.Body)
	}
	// Saving while disabled is fine without public_url, and redirect_url is empty.
	in := validSettings()
	in.Enabled = false
	resp = e.Do(auth.RoleAdmin, http.MethodPut, settingsPath, in)
	if resp.Status != http.StatusOK {
		t.Fatalf("disabled save = %d: %s", resp.Status, resp.Body)
	}
	var got settingsBody
	resp.JSON(&got)
	if got.RedirectURL != "" {
		t.Fatalf("redirect_url without public_url = %q", got.RedirectURL)
	}
}

func TestSettings_SaveReturnsValidationError(t *testing.T) {
	_, svc := newFixture(t, hubtest.Origin, nil)
	in := validSettings()
	in.DefaultRole = "admin"
	err := svc.Save(context.Background(), in)
	var ve *ValidationError
	if !errors.As(err, &ve) || ve.Code != "bad_request" {
		t.Fatalf("Save err = %v, want *ValidationError bad_request", err)
	}
	before := svc.gen.Load()
	if err := svc.Save(context.Background(), validSettings()); err != nil {
		t.Fatal(err)
	}
	if svc.gen.Load() != before+1 {
		t.Fatalf("gen = %d, want %d", svc.gen.Load(), before+1)
	}
}

func TestSettings_Roles(t *testing.T) {
	e, _ := newFixture(t, hubtest.Origin, nil)
	for _, role := range []auth.Role{auth.RoleViewer, auth.RoleOperator} {
		if resp := e.Do(role, http.MethodGet, settingsPath, nil); resp.Status != http.StatusForbidden {
			t.Fatalf("%s GET = %d, want 403", role, resp.Status)
		}
		if resp := e.Do(role, http.MethodPut, settingsPath, validSettings()); resp.Status != http.StatusForbidden {
			t.Fatalf("%s PUT = %d, want 403", role, resp.Status)
		}
	}
	if resp := e.Do(hubtest.Anonymous, http.MethodGet, settingsPath, nil); resp.Status != http.StatusUnauthorized {
		t.Fatalf("anonymous GET = %d, want 401", resp.Status)
	}
	if resp := e.Do(hubtest.Anonymous, http.MethodPut, settingsPath, validSettings()); resp.Status != http.StatusUnauthorized {
		t.Fatalf("anonymous PUT = %d, want 401", resp.Status)
	}
	// A read-scope admin token may read but not write.
	if resp := e.Do(hubtest.ReadOnly, http.MethodPut, settingsPath, validSettings()); resp.Status != http.StatusForbidden {
		t.Fatalf("read-scope PUT = %d, want 403", resp.Status)
	}
	var n int
	if err := e.Store.Reader().QueryRow(`SELECT COUNT(*) FROM settings WHERE key LIKE 'oidc.%'`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("refused PUTs stored %d settings rows, %v", n, err)
	}
}

type providersBody struct {
	Password          bool `json:"password"`
	PasswordAdminOnly bool `json:"password_admin_only"`
	OIDC              struct {
		Enabled bool   `json:"enabled"`
		Label   string `json:"label"`
	} `json:"oidc"`
}

func TestProviders(t *testing.T) {
	ctx := context.Background()
	e, svc := newFixture(t, hubtest.Origin, nil)

	resp := e.Do(hubtest.Anonymous, http.MethodGet, providersPath, nil) // public
	if resp.Status != http.StatusOK {
		t.Fatalf("GET = %d: %s", resp.Status, resp.Body)
	}
	var got providersBody
	resp.JSON(&got)
	if !got.Password || got.PasswordAdminOnly || got.OIDC.Enabled || got.OIDC.Label != "" {
		t.Fatalf("disabled providers = %+v", got)
	}

	in := validSettings()
	in.DisablePasswordLogin = true
	if err := svc.Save(ctx, in); err != nil {
		t.Fatal(err)
	}
	resp = e.Do(hubtest.Anonymous, http.MethodGet, providersPath, nil)
	got = providersBody{}
	resp.JSON(&got)
	if !got.Password || !got.PasswordAdminOnly || !got.OIDC.Enabled || got.OIDC.Label != "Company SSO" {
		t.Fatalf("enabled providers = %+v", got)
	}
	// The public response must not expose issuer, client id, secret or role mapping.
	for _, s := range []string{"idp.example.com", "s3cr3t-value", `"ovp"`, "groups", "ovp-admins", "issuer", "client"} {
		if strings.Contains(string(resp.Body), s) {
			t.Fatalf("providers leaks %q: %s", s, resp.Body)
		}
	}
}

// A3-1: the label is served to anyone; a value stored before cleaning (or
// written to the settings table by hand) is still cleaned on the way out.
func TestProviders_CleansStoredLabel(t *testing.T) {
	ctx := context.Background()
	e, svc := newFixture(t, hubtest.Origin, nil)
	if err := svc.Save(ctx, validSettings()); err != nil {
		t.Fatal(err)
	}
	if err := e.Store.SetSetting(ctx, "oidc.button_label", "Sign in \u202egnp.exe"); err != nil {
		t.Fatal(err)
	}
	resp := e.Do(hubtest.Anonymous, http.MethodGet, providersPath, nil)
	var got providersBody
	resp.JSON(&got)
	if got.OIDC.Label != "Sign in gnp.exe" {
		t.Fatalf("label = %q", got.OIDC.Label)
	}
}

// Without public_url there is no callback address, so the login page must
// not offer OIDC or announce the password restriction, whatever is stored.
func TestProviders_WithoutPublicURL(t *testing.T) {
	ctx := context.Background()
	e, _ := newFixture(t, "", nil)
	if err := e.Store.SetSettings(ctx, map[string]string{
		"oidc.enabled": "true", "oidc.disable_password_login": "true", "oidc.button_label": "SSO",
	}); err != nil {
		t.Fatal(err)
	}
	resp := e.Do(hubtest.Anonymous, http.MethodGet, providersPath, nil)
	var got providersBody
	resp.JSON(&got)
	if !got.Password || got.PasswordAdminOnly || got.OIDC.Enabled {
		t.Fatalf("providers without public_url = %+v", got)
	}
}

// The public route never decrypts the client secret, so a damaged secret
// (for example after the master key changed) does not break the login page.
func TestProviders_IgnoresUnreadableSecret(t *testing.T) {
	ctx := context.Background()
	e, svc := newFixture(t, hubtest.Origin, nil)
	if err := svc.Save(ctx, validSettings()); err != nil {
		t.Fatal(err)
	}
	if err := e.Store.SetSetting(ctx, "oidc.client_secret", "bm90LXNlYWxlZA=="); err != nil {
		t.Fatal(err)
	}
	if resp := e.Do(hubtest.Anonymous, http.MethodGet, providersPath, nil); resp.Status != http.StatusOK {
		t.Fatalf("providers = %d %s", resp.Status, resp.Body)
	}
	if _, err := svc.Load(ctx); err == nil {
		t.Fatal("Load of an unreadable secret succeeded")
	}
}

// A stored secret that no longer decrypts (for example after the master key
// was replaced) must not lock the admin out: GET still answers with the
// mask, and a PUT with a new secret replaces it.
func TestSettings_UnreadableSecretCanBeReplaced(t *testing.T) {
	ctx := context.Background()
	e, svc := newFixture(t, hubtest.Origin, nil)
	if err := svc.Save(ctx, validSettings()); err != nil {
		t.Fatal(err)
	}
	if err := e.Store.SetSetting(ctx, "oidc.client_secret", "bm90LXNlYWxlZA=="); err != nil {
		t.Fatal(err)
	}
	resp := e.Do(auth.RoleAdmin, http.MethodGet, settingsPath, nil)
	var got settingsBody
	resp.JSON(&got)
	if resp.Status != http.StatusOK || got.ClientSecret != Mask {
		t.Fatalf("GET = %d %s", resp.Status, resp.Body)
	}
	in := validSettings()
	in.ClientSecret = "replacement"
	if resp := e.Do(auth.RoleAdmin, http.MethodPut, settingsPath, in); resp.Status != http.StatusOK {
		t.Fatalf("PUT = %d %s", resp.Status, resp.Body)
	}
	if cfg, err := svc.Load(ctx); err != nil || cfg.ClientSecret != "replacement" {
		t.Fatalf("Load = %q, %v", cfg.ClientSecret, err)
	}
}

// The mask keeps the stored secret only for the issuer it was entered for.
// Otherwise an admin session (or a stolen one) could point the issuer at
// another host and have the hub send it the secret in the token request,
// without anyone ever reading the secret. Same rule as notification
// channels: re-enter the secret when changing where it is sent.
func TestSettings_MaskedSecretRequiresSameIssuer(t *testing.T) {
	ctx := context.Background()
	e, svc := newFixture(t, hubtest.Origin, nil)
	if err := svc.Save(ctx, validSettings()); err != nil {
		t.Fatal(err)
	}

	for _, enabled := range []bool{true, false} {
		in := validSettings()
		in.Enabled = enabled
		in.Issuer = "https://evil.example.net"
		in.ClientSecret = Mask
		resp := e.Do(auth.RoleAdmin, http.MethodPut, settingsPath, in)
		if resp.Status != http.StatusBadRequest || resp.ErrorCode() != "bad_request" ||
			!strings.Contains(string(resp.Body), "client_secret") {
			t.Fatalf("enabled=%v: mask with a new issuer = %d %s, want 400 bad_request naming client_secret", enabled, resp.Status, resp.Body)
		}
	}
	cfg, err := svc.Load(ctx)
	if err != nil || cfg.Issuer != "https://idp.example.com" || cfg.ClientSecret != "s3cr3t-value" {
		t.Fatalf("after refused PUTs: issuer %q secret %q, %v", cfg.Issuer, cfg.ClientSecret, err)
	}

	// The issuer is compared as stored: a trailing slash or a different
	// case is a different issuer (discovery and the iss check are exact).
	for _, issuer := range []string{"https://idp.example.com/", "https://IDP.example.com", "HTTPS://idp.example.com"} {
		in := validSettings()
		in.Issuer = issuer
		in.ClientSecret = Mask
		resp := e.Do(auth.RoleAdmin, http.MethodPut, settingsPath, in)
		if resp.Status != http.StatusBadRequest || resp.ErrorCode() != "bad_request" ||
			!strings.Contains(string(resp.Body), "client_secret") {
			t.Fatalf("mask with issuer %q = %d %s, want 400 bad_request naming client_secret", issuer, resp.Status, resp.Body)
		}
	}
	if cfg, err := svc.Load(ctx); err != nil || cfg.Issuer != "https://idp.example.com" {
		t.Fatalf("after refused variants: issuer %q, %v", cfg.Issuer, err)
	}

	// Spaces around the same issuer are not a change.
	in := validSettings()
	in.Issuer = "  https://idp.example.com "
	in.ClientSecret = Mask
	if resp := e.Do(auth.RoleAdmin, http.MethodPut, settingsPath, in); resp.Status != http.StatusOK {
		t.Fatalf("mask with the same issuer = %d %s", resp.Status, resp.Body)
	}

	// A new issuer with the secret entered again is accepted.
	in.Issuer = "https://idp2.example.com"
	in.ClientSecret = "other-s3cr3t"
	if resp := e.Do(auth.RoleAdmin, http.MethodPut, settingsPath, in); resp.Status != http.StatusOK {
		t.Fatalf("new issuer with a new secret = %d %s", resp.Status, resp.Body)
	}
	if cfg, err := svc.Load(ctx); err != nil || cfg.Issuer != "https://idp2.example.com" || cfg.ClientSecret != "other-s3cr3t" {
		t.Fatalf("after re-entry: %+v, %v", cfg, err)
	}
}
