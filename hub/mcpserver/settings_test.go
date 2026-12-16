package mcpserver_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/hubtest"
	"github.com/tsix2019/omniviewplus/hub/mcpserver"
)

type mcpSettings struct {
	Enabled  bool   `json:"enabled"`
	Endpoint string `json:"endpoint"`
}

func TestEndpointURL(t *testing.T) {
	cases := map[string]string{
		"":                         "",
		"https://mon.example.com":  "https://mon.example.com/mcp",
		"https://mon.example.com/": "https://mon.example.com/mcp",
		"https://example.com/ovp/": "https://example.com/ovp/mcp",
	}
	for in, want := range cases {
		if got := mcpserver.EndpointURL(in); got != want {
			t.Errorf("EndpointURL(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSettingsRoutes(t *testing.T) {
	e := hubtest.New(t)
	mcpserver.NewSettings(e.Store, e.Config.PublicURL).RegisterRoutes(e.Server)
	ctx := context.Background()

	// Off by default.
	resp := e.Do(auth.RoleAdmin, "GET", "/api/v1/system/mcp", nil)
	var got mcpSettings
	resp.JSON(&got)
	if resp.Status != 200 || got.Enabled || got.Endpoint != mcpserver.EndpointURL(e.Config.PublicURL) {
		t.Fatalf("GET -> %d %s", resp.Status, resp.Body)
	}
	if on, err := mcpserver.Enabled(ctx, e.Store); err != nil || on {
		t.Fatalf("Enabled = %v, %v", on, err)
	}

	// Admin only.
	for _, role := range []auth.Role{auth.RoleViewer, auth.RoleOperator} {
		if resp := e.Do(role, "GET", "/api/v1/system/mcp", nil); resp.Status != 403 {
			t.Fatalf("%s GET -> %d", role, resp.Status)
		}
		if resp := e.Do(role, "PUT", "/api/v1/system/mcp", map[string]bool{"enabled": true}); resp.Status != 403 {
			t.Fatalf("%s PUT -> %d", role, resp.Status)
		}
	}
	if resp := e.Do(hubtest.ReadOnly, "PUT", "/api/v1/system/mcp", map[string]bool{"enabled": true}); resp.Status != 403 || resp.ErrorCode() != "read_only_token" {
		t.Fatalf("read-only token PUT -> %d %s", resp.Status, resp.Body)
	}

	// Validation. DoRaw: these request bodies deliberately violate the
	// request schema; only the error response matters here.
	for _, body := range []any{map[string]any{}, map[string]any{"enabled": "yes"}, "[]"} {
		if resp := e.DoRaw(auth.RoleAdmin, "PUT", "/api/v1/system/mcp", body); resp.Status != 400 || resp.ErrorCode() != "bad_request" {
			t.Fatalf("PUT %v -> %d %s", body, resp.Status, resp.Body)
		}
	}

	// Turn it on.
	resp = e.Do(auth.RoleAdmin, "PUT", "/api/v1/system/mcp", map[string]bool{"enabled": true})
	resp.JSON(&got)
	if resp.Status != 200 || !got.Enabled {
		t.Fatalf("PUT -> %d %s", resp.Status, resp.Body)
	}
	if on, err := mcpserver.Enabled(ctx, e.Store); err != nil || !on {
		t.Fatalf("Enabled after PUT = %v, %v", on, err)
	}
	v, ok, err := e.Store.GetSetting(ctx, mcpserver.SettingEnabled)
	if err != nil || !ok || v != "true" {
		t.Fatalf("stored setting = %q %v %v", v, ok, err)
	}

	var detail string
	if err := e.Store.Reader().QueryRow(
		`SELECT detail FROM audit_log WHERE action = 'mcp.settings' AND target = 'setting:mcp.enabled' ORDER BY id DESC LIMIT 1`).Scan(&detail); err != nil {
		t.Fatalf("audit: %v", err)
	}
	var d struct {
		Enabled bool `json:"enabled"`
	}
	if err := json.Unmarshal([]byte(detail), &d); err != nil || !d.Enabled {
		t.Fatalf("audit detail = %s", detail)
	}

	// And off again.
	resp = e.Do(auth.RoleAdmin, "PUT", "/api/v1/system/mcp", map[string]bool{"enabled": false})
	resp.JSON(&got)
	if resp.Status != 200 || got.Enabled {
		t.Fatalf("PUT false -> %d %s", resp.Status, resp.Body)
	}
}
