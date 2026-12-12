package sso

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/tsix2019/omniviewplus/hub/display"
)

// Mask replaces the client secret in API responses; submitting it means "unchanged".
const Mask = "********"

const (
	keyEnabled         = "oidc.enabled"
	keyIssuer          = "oidc.issuer"
	keyClientID        = "oidc.client_id"
	keyClientSecret    = "oidc.client_secret"
	keyScopes          = "oidc.scopes"
	keyButtonLabel     = "oidc.button_label"
	keyAutoCreate      = "oidc.auto_create"
	keyDefaultRole     = "oidc.default_role"
	keyRoleClaim       = "oidc.role_claim"
	keyRoleMap         = "oidc.role_map"
	keyDisablePassword = "oidc.disable_password_login"

	defaultScopes = "openid profile email"
	defaultRole   = "viewer"

	// roleNone as default_role refuses a sign-in that no role_map entry
	// matches (decision D23). It is never stored as a user's role.
	roleNone = "none"

	maxButtonLabel = 64
	maxRoleClaim   = 128
	maxRoleMapKey  = 128
	maxRoleMap     = 50
	maxIssuer      = 2048
	maxClientID    = 512
	maxSecret      = 4096
)

// roleRank orders roles; a missing key ranks 0.
var roleRank = map[string]int{"viewer": 1, "operator": 2, "admin": 3}

// Settings is the OIDC configuration. ClientSecret is plaintext here.
type Settings struct {
	Enabled              bool              `json:"enabled"`
	Issuer               string            `json:"issuer"`
	ClientID             string            `json:"client_id"`
	ClientSecret         string            `json:"client_secret"` // plaintext in memory, masked in API responses
	Scopes               string            `json:"scopes"`
	ButtonLabel          string            `json:"button_label"`
	AutoCreate           bool              `json:"auto_create"`
	DefaultRole          string            `json:"default_role"` // viewer, operator or none (D23)
	RoleClaim            string            `json:"role_claim"`
	RoleMap              map[string]string `json:"role_map"`
	DisablePasswordLogin bool              `json:"disable_password_login"`
}

// ValidationError describes rejected settings; Code becomes the API error code.
type ValidationError struct{ Code, Message string }

func (e *ValidationError) Error() string { return e.Message }

func invalid(format string, a ...any) error {
	return &ValidationError{Code: "bad_request", Message: fmt.Sprintf(format, a...)}
}

// Load reads the settings and decrypts the client secret.
func (s *Service) Load(ctx context.Context) (Settings, error) {
	out, sealed, err := s.loadStored(ctx)
	if err != nil {
		return Settings{}, err
	}
	if sealed != "" {
		raw, err := base64.StdEncoding.DecodeString(sealed)
		if err != nil {
			return Settings{}, fmt.Errorf("sso: decode %s: %w", keyClientSecret, err)
		}
		plain, err := s.opt.Secret.Unseal(raw)
		if err != nil {
			return Settings{}, fmt.Errorf("sso: decrypt %s: %w", keyClientSecret, err)
		}
		out.ClientSecret = string(plain)
	}
	return out, nil
}

// loadStored reads the settings without decrypting the client secret: the
// result's ClientSecret is empty and sealed is the stored value ("" when no
// secret is set). The HTTP handlers use it, so a secret that can no longer
// be decrypted (master key replaced) never stops an admin from reading the
// settings or storing a new secret, and the public route never decrypts.
func (s *Service) loadStored(ctx context.Context) (out Settings, sealed string, err error) {
	kv, err := s.opt.Store.SettingsByPrefix(ctx, "oidc.")
	if err != nil {
		return Settings{}, "", err
	}
	out = Settings{
		Enabled:              kv[keyEnabled] == "true",
		Issuer:               kv[keyIssuer],
		ClientID:             kv[keyClientID],
		Scopes:               defaultScopes,
		ButtonLabel:          kv[keyButtonLabel],
		AutoCreate:           kv[keyAutoCreate] == "true",
		DefaultRole:          defaultRole,
		RoleClaim:            kv[keyRoleClaim],
		RoleMap:              map[string]string{},
		DisablePasswordLogin: kv[keyDisablePassword] == "true",
	}
	if v := kv[keyScopes]; v != "" {
		out.Scopes = v
	}
	if v := kv[keyDefaultRole]; v != "" {
		out.DefaultRole = v
	}
	if v := kv[keyRoleMap]; v != "" {
		if err := json.Unmarshal([]byte(v), &out.RoleMap); err != nil {
			return Settings{}, "", fmt.Errorf("sso: decode %s: %w", keyRoleMap, err)
		}
		if out.RoleMap == nil {
			out.RoleMap = map[string]string{}
		}
	}
	return out, kv[keyClientSecret], nil
}

// cleanText removes control characters, invalid UTF-8 and bidi controls
// (D2), trims spaces and checks the length in characters, the same way the
// API cleans device names.
func cleanText(field, v string, max int) (string, error) {
	v = strings.TrimSpace(display.Clean(v, 4*max))
	if utf8.RuneCountInString(v) > max {
		return "", invalid("%s is longer than %d characters", field, max)
	}
	return v, nil
}

// isLoopbackHost reports whether host (without port or brackets) is
// localhost or a loopback address (127.0.0.0/8, ::1).
func isLoopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// checkIssuer enforces decision D22: the issuer is an absolute https URL
// without user info, query or fragment; http is accepted only for loopback
// hosts. It may contain no spaces, because the subject key is
// "<issuer> <sub>" (D21).
func checkIssuer(raw string) error {
	if raw == "" {
		return invalid("issuer is required")
	}
	if len(raw) > maxIssuer {
		return invalid("issuer is longer than %d bytes", maxIssuer)
	}
	if strings.ContainsFunc(raw, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) ||
		strings.ContainsAny(raw, "?#") {
		return invalid("issuer must be a URL without spaces, query or fragment")
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.Hostname() == "" || u.User != nil || u.Opaque != "" {
		return invalid("issuer must be an absolute https URL")
	}
	switch u.Scheme {
	case "https":
	case "http":
		if !isLoopbackHost(u.Hostname()) {
			return invalid("issuer must use https; http is allowed only for localhost and loopback addresses")
		}
	default:
		return invalid("issuer must be an absolute https URL")
	}
	return nil
}

// normalize applies defaults and validates. publicURL is the hub's configured public_url.
func normalize(in Settings, publicURL string) (Settings, error) {
	out := in
	out.Issuer = strings.TrimSpace(in.Issuer)
	out.ClientID = strings.TrimSpace(in.ClientID)

	var err error
	if out.ButtonLabel, err = cleanText("button_label", in.ButtonLabel, maxButtonLabel); err != nil {
		return out, err
	}
	if out.RoleClaim, err = cleanText("role_claim", in.RoleClaim, maxRoleClaim); err != nil {
		return out, err
	}

	scopes := strings.Fields(in.Scopes)
	if len(scopes) == 0 {
		scopes = strings.Fields(defaultScopes)
	}
	if !slices.Contains(scopes, "openid") {
		return out, invalid("scopes must include openid")
	}
	out.Scopes = strings.Join(scopes, " ")
	if len(out.Scopes) > maxIssuer {
		return out, invalid("scopes are longer than %d bytes", maxIssuer)
	}

	if out.DefaultRole == "" {
		out.DefaultRole = defaultRole
	}
	switch out.DefaultRole {
	case "viewer", "operator":
	case roleNone:
		if out.RoleClaim == "" {
			return out, invalid("default_role none requires role_claim")
		}
	default:
		return out, invalid("default_role must be viewer, operator or none; admin can only be granted through role_map")
	}

	if len(in.RoleMap) > maxRoleMap {
		return out, invalid("role_map has more than %d entries", maxRoleMap)
	}
	out.RoleMap = make(map[string]string, len(in.RoleMap))
	for k, v := range in.RoleMap {
		key, err := cleanText("role_map key", k, maxRoleMapKey)
		if err != nil {
			return out, err
		}
		if key == "" {
			return out, invalid("role_map keys must be 1-%d characters", maxRoleMapKey)
		}
		if _, dup := out.RoleMap[key]; dup {
			return out, invalid("role_map has the key %q twice", key)
		}
		if roleRank[v] == 0 {
			return out, invalid("role_map value %q is not a role", v)
		}
		out.RoleMap[key] = v
	}

	if out.DisablePasswordLogin && !out.Enabled {
		return out, invalid("disable_password_login requires enabled")
	}
	if len(out.ClientID) > maxClientID {
		return out, invalid("client_id is longer than %d bytes", maxClientID)
	}
	if len(out.ClientSecret) > maxSecret {
		return out, invalid("client_secret is longer than %d bytes", maxSecret)
	}
	if out.Enabled && publicURL == "" {
		return out, &ValidationError{Code: "public_url_required",
			Message: "set public_url (OVP_PUBLIC_URL) on the hub before enabling OIDC"}
	}
	// A stored issuer is always valid, so that enabling later cannot meet
	// an http issuer saved while disabled.
	if out.Enabled || out.Issuer != "" {
		if err := checkIssuer(out.Issuer); err != nil {
			return out, err
		}
	}
	if out.Enabled {
		if out.ClientID == "" {
			return out, invalid("client_id is required")
		}
		if out.ClientSecret == "" {
			return out, invalid("client_secret is required")
		}
	}
	return out, nil
}

// Save validates and stores the settings. in.ClientSecret is the plaintext
// secret ("" clears it); it is encrypted with the master key. Bad input
// returns a *ValidationError.
func (s *Service) Save(ctx context.Context, in Settings) error {
	return s.save(ctx, in, "")
}

// save is Save. When keepSealed is not empty, it is the stored, sealed
// secret to keep: in.ClientSecret then only needs to be non-empty for the
// validation and is not stored.
func (s *Service) save(ctx context.Context, in Settings, keepSealed string) error {
	cfg, err := normalize(in, s.opt.PublicURL)
	if err != nil {
		return err
	}
	secretValue := keepSealed
	if secretValue == "" && cfg.ClientSecret != "" {
		sealed, err := s.opt.Secret.Seal([]byte(cfg.ClientSecret))
		if err != nil {
			return err
		}
		secretValue = base64.StdEncoding.EncodeToString(sealed)
	}
	roleMap, err := json.Marshal(cfg.RoleMap)
	if err != nil {
		return err
	}
	err = s.opt.Store.SetSettings(ctx, map[string]string{
		keyEnabled:         strconv.FormatBool(cfg.Enabled),
		keyIssuer:          cfg.Issuer,
		keyClientID:        cfg.ClientID,
		keyClientSecret:    secretValue,
		keyScopes:          cfg.Scopes,
		keyButtonLabel:     cfg.ButtonLabel,
		keyAutoCreate:      strconv.FormatBool(cfg.AutoCreate),
		keyDefaultRole:     cfg.DefaultRole,
		keyRoleClaim:       cfg.RoleClaim,
		keyRoleMap:         string(roleMap),
		keyDisablePassword: strconv.FormatBool(cfg.DisablePasswordLogin),
	})
	if err != nil {
		return err
	}
	s.gen.Add(1)
	return nil
}
