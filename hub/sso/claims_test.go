package sso

import (
	"regexp"
	"strings"
	"testing"
)

func TestRoleFromClaims(t *testing.T) {
	roleMap := map[string]string{"ovp-admins": "admin", "ovp-ops": "operator", "everyone": "viewer"}
	cases := []struct {
		name    string
		claims  map[string]any
		claim   string
		rm      map[string]string
		want    string
		matched bool
	}{
		{"string value", map[string]any{"role": "ovp-ops"}, "role", roleMap, "operator", true},
		{"array picks highest", map[string]any{"groups": []any{"everyone", "ovp-admins", "ovp-ops"}}, "groups", roleMap, "admin", true},
		{"array with non-strings", map[string]any{"groups": []any{1, true, "everyone"}}, "groups", roleMap, "viewer", true},
		{"dotted path", map[string]any{"realm_access": map[string]any{"roles": []any{"ovp-ops"}}}, "realm_access.roles", roleMap, "operator", true},
		{"exact key wins over path", map[string]any{"https://x.example/roles": "ovp-admins"}, "https://x.example/roles", roleMap, "admin", true},
		{"no mapped value", map[string]any{"groups": []any{"staff"}}, "groups", roleMap, "", false},
		{"claim absent", map[string]any{}, "groups", roleMap, "", false},
		{"claim name empty", map[string]any{"groups": []any{"ovp-admins"}}, "", roleMap, "", false},
		{"empty map", map[string]any{"groups": []any{"ovp-admins"}}, "groups", nil, "", false},
		{"wrong type", map[string]any{"groups": 42}, "groups", roleMap, "", false},
		{"path through non-object", map[string]any{"a": "x"}, "a.b", roleMap, "", false},
		// Exact match, failing closed: a value that cleaning would change
		// (spaces, control or bidi characters) is a look-alike and matches
		// nothing. The keys were stored clean.
		{"value with spaces", map[string]any{"groups": []any{"  ovp-ops "}}, "groups", roleMap, "", false},
		{"look-alike with spaces", map[string]any{"groups": " ovp-admins "}, "groups", roleMap, "", false},
		{"look-alike with bidi controls", map[string]any{"groups": "ovp-\u202eadmins"}, "groups", roleMap, "", false},
		{"look-alike with a NUL", map[string]any{"groups": "ovp-admins\x00"}, "groups", roleMap, "", false},
		{"value with control characters", map[string]any{"groups": "ovp-\x00ops\x07"}, "groups", roleMap, "", false},
		{"look-alike next to the real value", map[string]any{"groups": []any{"ovp-admins\x00", "ovp-ops"}}, "groups", roleMap, "operator", true},
		{"value is case-sensitive", map[string]any{"groups": "OVP-ADMINS"}, "groups", roleMap, "", false},
		{"overlong value never matches", map[string]any{"groups": "ovp-admins" + strings.Repeat("\x00", 600)}, "groups", roleMap, "", false},
		{"not a role in the map", map[string]any{"groups": "g"}, "groups", map[string]string{"g": "owner"}, "", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, ok := roleFromClaims(c.claims, c.claim, c.rm)
			if got != c.want || ok != c.matched {
				t.Fatalf("got (%q, %v), want (%q, %v)", got, ok, c.want, c.matched)
			}
		})
	}
}

// phase1Username is the username rule of hub/api (usernameRe), which every
// auto-created name must meet with room for CreateOIDCUser's "-NNN" suffix.
var phase1Username = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,60}$`)

func TestUsernameFromClaims(t *testing.T) {
	cases := []struct {
		name   string
		claims map[string]any
		sub    string
		want   string
	}{
		{"preferred username", map[string]any{"preferred_username": "alice", "email": "a@example.com"}, "s", "alice"},
		{"email fallback, @ replaced", map[string]any{"email": "Bob.Smith@example.com"}, "s", "Bob.Smith_example.com"},
		{"username with @", map[string]any{"preferred_username": "eve@example.com"}, "s", "eve_example.com"},
		{"sanitized", map[string]any{"preferred_username": " al ice/<b> "}, "s", "al_ice__b"},
		{"non-string ignored", map[string]any{"preferred_username": 7, "email": "c@example.com"}, "s", "c_example.com"},
		{"only symbols falls through", map[string]any{"preferred_username": "///", "email": "d@example.com"}, "s", "d_example.com"},
		{"reserved name falls through", map[string]any{"preferred_username": "System", "email": "sys@example.com"}, "s", "sys_example.com"},
		{"reserved agent", map[string]any{"preferred_username": "AGENT"}, "auth0|1", ""},
		{"reserved cli", map[string]any{"preferred_username": " cli "}, "auth0|1", ""},
		{"subject hash", map[string]any{}, "auth0|12345", ""}, // checked by shape below
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := usernameFromClaims(c.claims, c.sub)
			if !phase1Username.MatchString(got) {
				t.Fatalf("got %q, which breaks the username rule", got)
			}
			if c.want == "" {
				if !strings.HasPrefix(got, "oidc-") || len(got) != len("oidc-")+12 {
					t.Fatalf("got %q, want oidc-<12 hex>", got)
				}
				if got != usernameFromClaims(map[string]any{}, c.sub) {
					t.Fatal("subject hash is not deterministic")
				}
				return
			}
			if got != c.want {
				t.Fatalf("got %q, want %q", got, c.want)
			}
		})
	}
	// Long names are cut to 60 characters, which leaves room for the
	// "-NNN" suffix CreateOIDCUser adds on a clash (64 at most).
	long := usernameFromClaims(map[string]any{"preferred_username": strings.Repeat("x", 200)}, "s")
	if len(long) != 60 {
		t.Fatalf("long name length = %d, want 60", len(long))
	}
	if usernameFromClaims(map[string]any{}, "a") == usernameFromClaims(map[string]any{}, "b") {
		t.Fatal("different subjects share a hash name")
	}
}
