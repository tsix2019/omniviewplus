package alert_test

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/hubtest"
)

// Secrets of the new channel types never come back from the API, for any role
// that may list channels, and never reach the audit log. Saving a channel with
// the masked value keeps the stored secret. (A13-5, under D16: the phase-1
// masking hides the webhook's last path segment.)
func TestNewChannelSecretsAreMasked(t *testing.T) {
	var mu sync.Mutex
	var hits []string
	vendor := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		hits = append(hits, r.Method+" "+r.URL.Path)
		mu.Unlock()
		w.WriteHeader(http.StatusNoContent)
	}))
	defer vendor.Close()

	env := newP2Env(t) // hubtest + alert routes, see p2_03_env_test.go

	const hookPath = "/api/webhooks/42/very-secret-hook-token"
	discord := map[string]any{
		"name": "discord-ops", "type": "discord", "enabled": true, "min_severity": "info",
		"config": map[string]any{"webhook": vendor.URL + hookPath},
	}
	channels := []map[string]any{
		discord,
		{"name": "slack-ops", "type": "slack", "enabled": false, "min_severity": "info",
			"config": map[string]any{"webhook": vendor.URL + "/services/T0/B0/slack-secret-token"}},
		{"name": "gotify-ops", "type": "gotify", "enabled": false, "min_severity": "info",
			"config": map[string]any{"server": vendor.URL, "token": "gotify-secret-token", "priority": 7}},
		{"name": "sc-ops", "type": "serverchan", "enabled": false, "min_severity": "info",
			"config": map[string]any{"sendkey": "SCTverysecretsendkey01"}},
		{"name": "pp-ops", "type": "pushplus", "enabled": false, "min_severity": "info",
			"config": map[string]any{"token": "pushplus-secret-token", "topic": "ops-group"}},
	}
	secrets := []string{"very-secret-hook-token", "slack-secret-token", "gotify-secret-token",
		"SCTverysecretsendkey01", "pushplus-secret-token"}
	for _, ch := range channels {
		// env.Do checks every response against proto/openapi.yaml.
		r := env.Do(auth.RoleOperator, "POST", "/api/v1/channels", ch)
		require2xx(t, fmt.Sprintf("create %s channel", ch["type"]), r)
		for _, secret := range secrets {
			if bytes.Contains(r.Body, []byte(secret)) {
				t.Fatalf("create %s answer leaks %q: %s", ch["type"], secret, r.Body)
			}
		}
	}

	// What each listed config must look like: secrets masked, the rest intact.
	want := map[string]map[string]any{
		"discord-ops": {"webhook": vendor.URL + "/api/webhooks/42/********"},
		"slack-ops":   {"webhook": vendor.URL + "/services/T0/B0/********"},
		"gotify-ops":  {"server": vendor.URL, "token": "********", "priority": float64(7)},
		"sc-ops":      {"sendkey": "********"},
		"pp-ops":      {"token": "********", "topic": "ops-group"},
	}
	for _, role := range []auth.Role{auth.RoleOperator, auth.RoleAdmin, hubtest.ReadOnly} {
		list := env.Do(role, "GET", "/api/v1/channels", nil)
		require2xx(t, fmt.Sprintf("list channels as %q", role), list)
		for _, secret := range secrets {
			if bytes.Contains(list.Body, []byte(secret)) {
				t.Fatalf("channel list as %q leaks %q: %s", role, secret, list.Body)
			}
		}
		var body struct {
			Items []struct {
				Name   string         `json:"name"`
				Config map[string]any `json:"config"`
			} `json:"items"`
		}
		list.JSON(&body)
		seen := 0
		for _, it := range body.Items {
			w, ok := want[it.Name]
			if !ok {
				continue
			}
			seen++
			if fmt.Sprint(it.Config) != fmt.Sprint(w) {
				t.Errorf("as %q, %s config = %v, want %v", role, it.Name, it.Config, w)
			}
		}
		if seen != len(want) {
			t.Fatalf("as %q, listed %d of the %d new channels: %s", role, seen, len(want), list.Body)
		}
	}
	// Viewers cannot list channels at all.
	if r := env.Do(auth.RoleViewer, "GET", "/api/v1/channels", nil); r.Status != http.StatusForbidden {
		t.Fatalf("list channels as viewer = %d, want 403", r.Status)
	} else {
		for _, secret := range secrets {
			if bytes.Contains(r.Body, []byte(secret)) {
				t.Fatalf("viewer's 403 leaks %q", secret)
			}
		}
	}

	// Saving the masked URL exactly as returned keeps the stored webhook: the
	// test message still arrives at the original secret path.
	dc := itemByName(t, env, "/api/v1/channels", "discord-ops")
	id := int64(dc["id"].(float64))
	discord["config"] = map[string]any{"webhook": vendor.URL + "/api/webhooks/42/********"}
	require2xx(t, "update discord channel with the masked webhook",
		env.Do(auth.RoleOperator, "PUT", fmt.Sprintf("/api/v1/channels/%d", id), discord))
	// A bare mask is not the returned form of the address and is refused.
	discord["config"] = map[string]any{"webhook": "********"}
	if r := env.Do(auth.RoleOperator, "PUT", fmt.Sprintf("/api/v1/channels/%d", id), discord); r.Status != http.StatusBadRequest {
		t.Fatalf("update with a bare mask = %d, want 400", r.Status)
	}
	test := env.Do(auth.RoleOperator, "POST", fmt.Sprintf("/api/v1/channels/%d/test", id), nil)
	require2xx(t, "send test message", test)
	var result struct {
		OK    bool   `json:"ok"`
		Error string `json:"error"`
	}
	test.JSON(&result)
	if !result.OK {
		t.Fatalf("test message failed: %s", result.Error)
	}
	mu.Lock()
	got := append([]string(nil), hits...)
	mu.Unlock()
	if len(got) != 1 || got[0] != "POST "+hookPath {
		t.Fatalf("vendor hits = %v, want exactly one POST %s", got, hookPath)
	}

	// The audit log records the changes without the secrets.
	audit := env.Do(auth.RoleAdmin, "GET", "/api/v1/audit", nil)
	require2xx(t, "read audit log", audit)
	for _, secret := range secrets {
		if bytes.Contains(audit.Body, []byte(secret)) {
			t.Fatalf("audit log leaks %q", secret)
		}
	}

	// Unknown channel types are still rejected.
	bogus := map[string]any{"name": "x", "type": "pagerduty", "enabled": true, "min_severity": "info", "config": map[string]any{}}
	if r := env.DoRaw(auth.RoleOperator, "POST", "/api/v1/channels", bogus); r.Status != http.StatusBadRequest {
		t.Fatalf("unknown channel type: POST = %d, want 400", r.Status)
	}
}
