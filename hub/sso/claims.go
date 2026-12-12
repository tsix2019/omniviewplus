package sso

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"unicode/utf8"

	"github.com/tsix2019/omniviewplus/hub/display"
)

// maxUsernameBase leaves room for the "-NNN" suffix CreateOIDCUser adds on a
// clash, within the phase-1 limit of 64 characters.
const maxUsernameBase = 60

// roleFromClaims maps the configured claim through roleMap and returns the
// highest matching role. matched is false when claimName is empty, the claim
// is absent, or no value is in roleMap.
//
// Matching is exact and fails closed: the role_map keys were stored clean
// (display.Clean, then TrimSpace, A3-1), and a claim value that cleaning
// would change (surrounding spaces, control, bidi or invalid UTF-8
// characters) matches nothing, so a look-alike such as "ovp-\u202eadmins"
// or "ovp-admins\x00" cannot map to the role of the clean key.
func roleFromClaims(claims map[string]any, claimName string, roleMap map[string]string) (string, bool) {
	if claimName == "" || len(roleMap) == 0 {
		return "", false
	}
	best := ""
	for _, v := range claimStrings(lookupClaim(claims, claimName)) {
		if v == "" || utf8.RuneCountInString(v) > maxRoleMapKey ||
			strings.TrimSpace(display.Clean(v, maxRoleMapKey)) != v {
			continue
		}
		if r, ok := roleMap[v]; ok && roleRank[r] > roleRank[best] {
			best = r
		}
	}
	return best, best != ""
}

// lookupClaim tries the exact key first (claims such as "https://example.com/roles"
// contain dots), then walks a dotted path such as "realm_access.roles".
func lookupClaim(claims map[string]any, name string) any {
	if v, ok := claims[name]; ok {
		return v
	}
	var cur any = claims
	for _, part := range strings.Split(name, ".") {
		m, ok := cur.(map[string]any)
		if !ok {
			return nil
		}
		if cur, ok = m[part]; !ok {
			return nil
		}
	}
	return cur
}

func claimStrings(v any) []string {
	switch t := v.(type) {
	case string:
		return []string{t}
	case []any:
		out := make([]string, 0, len(t))
		for _, e := range t {
			if s, ok := e.(string); ok {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}

// usernameFromClaims picks a username for an auto-created user: the first of
// preferred_username and email that gives a usable name, else "oidc-" and
// 12 hex digits of the subject's SHA-256. Every result meets the phase-1
// username rule (A-Z a-z 0-9 _ . -, which is why "@" becomes "_"), is at
// most maxUsernameBase characters and is none of the reserved actor names.
func usernameFromClaims(claims map[string]any, subject string) string {
	for _, k := range []string{"preferred_username", "email"} {
		if v, _ := claims[k].(string); v != "" {
			if n := sanitizeUsername(v); n != "" && !reservedUsername(n) {
				return n
			}
		}
	}
	sum := sha256.Sum256([]byte(subject))
	return "oidc-" + hex.EncodeToString(sum[:6])
}

func sanitizeUsername(s string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(s) {
		if b.Len() >= maxUsernameBase {
			break
		}
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9',
			r == '.', r == '_', r == '-':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	return strings.Trim(b.String(), "_")
}

// reservedUsername reports the names the audit log uses for actors that are
// not users, in any case (hub/api checkUsername).
func reservedUsername(n string) bool {
	switch strings.ToLower(n) {
	case "agent", "system", "cli":
		return true
	}
	return false
}
