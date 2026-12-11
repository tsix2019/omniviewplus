package api

import (
	"context"
	"errors"
	"fmt"
	"net/http/httptest"
	"net/netip"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/config"
	"github.com/tsix2019/omniviewplus/hub/ingest"
	"github.com/tsix2019/omniviewplus/hub/store"
)

type deviceCreatedJSON struct {
	Device  deviceJSON  `json:"device"`
	Token   string      `json:"token"`
	Install installJSON `json:"install"`
}

type deviceTokenJSON struct {
	Token   string      `json:"token"`
	Install installJSON `json:"install"`
}

// Bidi control characters would let a name display reversed or mixed with
// the text around it ("\u202Egnp.exe"); they are stripped on input.
func TestDisplayNamesDropBidiControls(t *testing.T) {
	e := newEnv(t)
	op := e.actor(t, auth.RoleOperator)
	rec := e.do(t, op, "POST", "/api/v1/devices", map[string]string{"name": "web\u202E-1", "group": "\u2066prod\u2069", "note": "rack\u202A 3"})
	wantStatus(t, rec, 201)
	got := decode[deviceCreatedJSON](t, rec)
	if got.Device.Name != "web-1" || got.Device.Group != "prod" || got.Device.Note != "rack 3" {
		t.Fatalf("device = %+v; want the bidi controls removed", got.Device)
	}
	rec = e.do(t, op, "PATCH", fmt.Sprintf("/api/v1/devices/%d", got.Device.ID), map[string]string{"name": "\u202Edb-2"})
	wantStatus(t, rec, 200)
	if d, _ := e.st.GetDevice(context.Background(), got.Device.ID); d.Name != "db-2" {
		t.Fatalf("renamed to %q; want \"db-2\"", d.Name)
	}
	// A name that is only bidi controls is empty.
	wantError(t, e.do(t, op, "PATCH", fmt.Sprintf("/api/v1/devices/%d", got.Device.ID), map[string]string{"name": "\u202E\u202C"}), 400, "bad_request")
}

func TestCreateDevice(t *testing.T) {
	e := newEnv(t)
	op := e.actor(t, auth.RoleOperator)

	rec := e.do(t, op, "POST", "/api/v1/devices", map[string]string{"name": "  web-1 ", "group": "prod", "note": "rack 3"})
	wantStatus(t, rec, 201)
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("create device response is cacheable")
	}
	got := decode[deviceCreatedJSON](t, rec)
	if got.Device.Name != "web-1" || got.Device.Group != "prod" || got.Device.Note != "rack 3" || got.Device.Status != "never" || got.Device.Online {
		t.Fatalf("device = %+v", got.Device)
	}
	if !strings.HasPrefix(got.Token, "ovp_dev_") || len(got.Token) != 51 {
		t.Fatalf("token = %q", got.Token)
	}
	// The agent can authenticate with this token: its hash is what the store holds.
	if d, err := e.st.DeviceByTokenHash(context.Background(), ingest.HashToken(got.Token)); err != nil || d.ID != got.Device.ID {
		t.Fatalf("DeviceByTokenHash = %+v, %v", d, err)
	}
	wantSh := "curl -fsSL http://hub.test/install.sh | sh -s -- --hub http://hub.test --token " + got.Token
	wantPs := "& ([scriptblock]::Create((irm http://hub.test/install.ps1))) -Hub http://hub.test -Token " + got.Token
	if got.Install.Sh != wantSh || got.Install.Ps1 != wantPs {
		t.Fatalf("install = %+v", got.Install)
	}
	e.wantAudit(t, "device.create", fmt.Sprintf("device:%d", got.Device.ID), op.name)
	if strings.Contains(e.lastAudit(t).Detail, got.Token) {
		t.Fatal("the device token was written to the audit log")
	}

	for name, body := range map[string]map[string]string{
		"empty name":    {"name": "   "},
		"long name":     {"name": strings.Repeat("n", 65)},
		"long group":    {"name": "x", "group": strings.Repeat("g", 65)},
		"long note":     {"name": "x", "note": strings.Repeat("n", 513)},
		"unknown field": {"name": "x", "token": "mine"},
	} {
		if rec := e.do(t, op, "POST", "/api/v1/devices", body); rec.Code != 400 {
			t.Errorf("%s: status = %d; want 400", name, rec.Code)
		}
	}
	// 64 Chinese characters are 64 characters, not 192.
	wantStatus(t, e.do(t, op, "POST", "/api/v1/devices", map[string]string{"name": strings.Repeat("机", 64)}), 201)
}

func TestInstallCommandsUsePublicURL(t *testing.T) {
	e := newEnv(t, func(c *config.Config) { c.PublicURL = "https://mon.example.com/" })
	op := e.actor(t, auth.RoleOperator)
	got := decode[deviceCreatedJSON](t, e.do(t, op, "POST", "/api/v1/devices", map[string]string{"name": "a"}))
	if !strings.HasPrefix(got.Install.Sh, "curl -fsSL https://mon.example.com/install.sh | sh -s -- --hub https://mon.example.com --token ovp_dev_") {
		t.Fatalf("sh = %q", got.Install.Sh)
	}
}

func TestInstallCommandsRejectUnsafeHost(t *testing.T) {
	e := newEnv(t)
	req := e.newReq(t, e.tokenActor(t, auth.RoleOperator, "write"), "POST", "/api/v1/devices", map[string]string{"name": "a"})
	req.Host = "hub.test;rm -rf /"
	wantError(t, e.send(t, req), 400, "bad_request")
}

func TestPatchDevice(t *testing.T) {
	e := newEnv(t)
	op := e.actor(t, auth.RoleOperator)
	id := e.addDevice(t, "web-1", "prod")
	path := fmt.Sprintf("/api/v1/devices/%d", id)

	rec := e.do(t, op, "PATCH", path, map[string]string{"name": "web-01", "note": "moved"})
	wantStatus(t, rec, 200)
	if d := decode[deviceJSON](t, rec); d.Name != "web-01" || d.Group != "prod" || d.Note != "moved" {
		t.Fatalf("device = %+v", d)
	}
	e.wantAudit(t, "device.update", fmt.Sprintf("device:%d", id), op.name)

	// An empty string clears group and note; name cannot be emptied.
	rec = e.do(t, op, "PATCH", path, map[string]string{"group": "", "note": ""})
	if d := decode[deviceJSON](t, rec); d.Group != "" || d.Note != "" || d.Name != "web-01" {
		t.Fatalf("device = %+v", d)
	}
	wantError(t, e.do(t, op, "PATCH", path, map[string]string{"name": ""}), 400, "bad_request")
	wantError(t, e.do(t, op, "PATCH", path, map[string]string{}), 400, "bad_request")
	wantError(t, e.do(t, op, "PATCH", "/api/v1/devices/999", map[string]string{"name": "x"}), 404, "not_found")
}

func TestDeleteDevice(t *testing.T) {
	e := newEnv(t)
	op := e.actor(t, auth.RoleOperator)
	id := e.addDevice(t, "web-1", "")
	path := fmt.Sprintf("/api/v1/devices/%d", id)

	wantStatus(t, e.do(t, op, "DELETE", path, nil), 204)
	if _, err := e.st.GetDevice(context.Background(), id); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("device still present: %v", err)
	}
	if !reflect.DeepEqual(e.ing.disconnected, []string{fmt.Sprintf("%d:4003", id)}) {
		t.Fatalf("disconnects = %v", e.ing.disconnected)
	}
	e.wantAudit(t, "device.delete", fmt.Sprintf("device:%d", id), op.name)
	wantError(t, e.do(t, op, "DELETE", path, nil), 404, "not_found")
}

func TestRotateDeviceToken(t *testing.T) {
	e := newEnv(t)
	op := e.actor(t, auth.RoleOperator)
	created := decode[deviceCreatedJSON](t, e.do(t, op, "POST", "/api/v1/devices", map[string]string{"name": "web-1"}))
	id := created.Device.ID

	rec := e.do(t, op, "POST", fmt.Sprintf("/api/v1/devices/%d/rotate-token", id), nil)
	wantStatus(t, rec, 200)
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("rotate response is cacheable")
	}
	got := decode[deviceTokenJSON](t, rec)
	if got.Token == created.Token || !strings.HasPrefix(got.Token, "ovp_dev_") || !strings.HasSuffix(got.Install.Sh, "--token "+got.Token) {
		t.Fatalf("rotated = %+v", got)
	}
	ctx := context.Background()
	if _, err := e.st.DeviceByTokenHash(ctx, ingest.HashToken(created.Token)); !errors.Is(err, store.ErrNotFound) {
		t.Fatal("the old token still works")
	}
	if d, err := e.st.DeviceByTokenHash(ctx, ingest.HashToken(got.Token)); err != nil || d.ID != id {
		t.Fatalf("the new token does not resolve: %v", err)
	}
	if !reflect.DeepEqual(e.ing.disconnected, []string{fmt.Sprintf("%d:4003", id)}) {
		t.Fatalf("disconnects = %v", e.ing.disconnected)
	}
	e.wantAudit(t, "device.rotate_token", fmt.Sprintf("device:%d", id), op.name)
	wantError(t, e.do(t, op, "POST", "/api/v1/devices/999/rotate-token", nil), 404, "not_found")
}

func TestRefreshInventory(t *testing.T) {
	e := newEnv(t)
	op := e.actor(t, auth.RoleOperator)
	id := e.addDevice(t, "web-1", "")
	path := fmt.Sprintf("/api/v1/devices/%d/inventory/refresh", id)

	rec := e.do(t, op, "POST", path, nil)
	wantStatus(t, rec, 200)
	if decode[map[string]bool](t, rec)["sent"] {
		t.Fatal("sent = true for an offline device")
	}
	e.ing.setOnline(id, true)
	if !decode[map[string]bool](t, e.do(t, op, "POST", path, nil))["sent"] {
		t.Fatal("sent = false for an online device")
	}
	if !reflect.DeepEqual(e.ing.refreshed, []int64{id, id}) {
		t.Fatalf("refresh calls = %v", e.ing.refreshed)
	}
	e.wantAudit(t, "device.inventory_refresh", fmt.Sprintf("device:%d", id), op.name)
	wantError(t, e.do(t, op, "POST", "/api/v1/devices/999/inventory/refresh", nil), 404, "not_found")
}

type enrollCreatedJSON struct {
	EnrollToken enrollTokenJSON `json:"enroll_token"`
	Token       string          `json:"token"`
	Install     installJSON     `json:"install"`
}

func TestEnrollTokens(t *testing.T) {
	e := newEnv(t)
	op := e.actor(t, auth.RoleOperator)

	rec := e.do(t, op, "GET", "/api/v1/enroll-tokens", nil)
	wantStatus(t, rec, 200)
	if l := decode[list[enrollTokenJSON]](t, rec); l.Items == nil || len(l.Items) != 0 {
		t.Fatalf("empty list = %+v", l)
	}

	exp := e.clk.Now().Add(24 * time.Hour).UnixMilli()
	rec = e.do(t, op, "POST", "/api/v1/enroll-tokens", map[string]any{"name": "lab rollout", "group": "lab", "expires_at": exp, "max_uses": 20})
	wantStatus(t, rec, 201)
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("enroll create response is cacheable")
	}
	got := decode[enrollCreatedJSON](t, rec)
	want := enrollTokenJSON{ID: got.EnrollToken.ID, Name: "lab rollout", Group: "lab", ExpiresAt: &exp, MaxUses: 20, Uses: 0, CreatedAt: e.clk.Now().UnixMilli()}
	if !reflect.DeepEqual(got.EnrollToken, want) {
		t.Fatalf("enroll token = %+v", got.EnrollToken)
	}
	if !strings.HasPrefix(got.Token, "ovp_enr_") || len(got.Token) != 51 {
		t.Fatalf("token = %q", got.Token)
	}
	wantSh := "curl -fsSL http://hub.test/install.sh | sh -s -- --hub http://hub.test --enroll-token " + got.Token
	wantPs := "& ([scriptblock]::Create((irm http://hub.test/install.ps1))) -Hub http://hub.test -EnrollToken " + got.Token
	if got.Install.Sh != wantSh || got.Install.Ps1 != wantPs {
		t.Fatalf("install = %+v", got.Install)
	}
	e.wantAudit(t, "enroll_token.create", fmt.Sprintf("enroll_token:%d", got.EnrollToken.ID), op.name)
	// The stored hash is the hash of the plain token (what the ingest side looks up).
	var hash string
	if err := e.st.Reader().QueryRow(`SELECT token_hash FROM enroll_tokens WHERE id = ?`, got.EnrollToken.ID).Scan(&hash); err != nil {
		t.Fatal(err)
	}
	if hash != ingest.HashToken(got.Token) {
		t.Fatal("stored hash does not match the issued token")
	}

	// Minimal request: never expires, unlimited uses.
	min := decode[enrollCreatedJSON](t, e.do(t, op, "POST", "/api/v1/enroll-tokens", map[string]any{"name": "open"}))
	if min.EnrollToken.ExpiresAt != nil || min.EnrollToken.MaxUses != 0 || min.EnrollToken.Group != "" {
		t.Fatalf("minimal = %+v", min.EnrollToken)
	}
	if l := decode[list[enrollTokenJSON]](t, e.do(t, op, "GET", "/api/v1/enroll-tokens", nil)); len(l.Items) != 2 || l.Items[0].Name != "lab rollout" {
		t.Fatalf("list = %+v", l)
	}

	for name, body := range map[string]map[string]any{
		"no name":       {"name": ""},
		"expired":       {"name": "x", "expires_at": e.clk.Now().UnixMilli()},
		"negative uses": {"name": "x", "max_uses": -1},
		"huge uses":     {"name": "x", "max_uses": 100001},
	} {
		if rec := e.do(t, op, "POST", "/api/v1/enroll-tokens", body); rec.Code != 400 {
			t.Errorf("%s: status = %d; want 400", name, rec.Code)
		}
	}

	path := fmt.Sprintf("/api/v1/enroll-tokens/%d", got.EnrollToken.ID)
	wantStatus(t, e.do(t, op, "DELETE", path, nil), 204)
	e.wantAudit(t, "enroll_token.delete", fmt.Sprintf("enroll_token:%d", got.EnrollToken.ID), op.name)
	wantError(t, e.do(t, op, "DELETE", path, nil), 404, "not_found")
}

func TestInstallBaseURLValidation(t *testing.T) {
	for _, bad := range []string{"https://x/$(id)", "https://x/a;id", "https://x/'a", "https://x/a b"} {
		e := newEnv(t, func(c *config.Config) { c.PublicURL = bad })
		op := e.actor(t, auth.RoleOperator)
		wantError(t, e.do(t, op, "POST", "/api/v1/devices", map[string]string{"name": "a"}), 400, "bad_request")
		var n int
		if err := e.st.Reader().QueryRow(`SELECT COUNT(*) FROM devices`).Scan(&n); err != nil || n != 0 {
			t.Fatalf("%q: devices = %d, %v", bad, n, err)
		}
	}
	e := newEnv(t, func(c *config.Config) { c.PublicURL = "https://mon.example.com" })
	req := e.newReq(t, e.tokenActor(t, auth.RoleOperator, "write"), "POST", "/api/v1/devices", map[string]string{"name": "a"})
	req.Host = "evil;id"
	rec := e.send(t, req)
	wantStatus(t, rec, 201)
	if got := decode[deviceCreatedJSON](t, rec); !strings.Contains(got.Install.Sh, "--hub https://mon.example.com ") {
		t.Fatalf("sh = %q", got.Install.Sh)
	}
}

func TestCreateDeviceDuplicateNamesAndRoles(t *testing.T) {
	e := newEnv(t)
	op := e.actor(t, auth.RoleOperator)
	wantStatus(t, e.do(t, op, "POST", "/api/v1/devices", map[string]string{"name": "dup"}), 201)
	wantStatus(t, e.do(t, op, "POST", "/api/v1/devices", map[string]string{"name": "dup"}), 201)
	if rec := e.do(t, e.actor(t, auth.RoleViewer), "POST", "/api/v1/devices", map[string]string{"name": "x"}); rec.Code != 403 {
		t.Fatalf("viewer status = %d", rec.Code)
	}
	read := e.tokenActor(t, auth.RoleOperator, "read")
	wantError(t, e.do(t, read, "POST", "/api/v1/devices", map[string]string{"name": "x"}), 403, "read_only_token")
}

func TestBaseURL(t *testing.T) {
	trusted := []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}
	for _, c := range []struct {
		name, publicURL, host, peer, xfp string
		want                             string
	}{
		{name: "host", host: "hub.lan:4399", want: "http://hub.lan:4399"},
		{name: "ipv6 host", host: "[fd00::1]:4399", want: "http://[fd00::1]:4399"},
		{name: "public_url wins", publicURL: "https://mon.example.com//", host: "hub.lan", want: "https://mon.example.com"},
		{name: "public_url path", publicURL: "https://mon.example.com/ovp%20x/", host: "hub.lan", want: "https://mon.example.com/ovp%20x"},
		{name: "trusted proxy https", host: "hub.lan", peer: "10.0.0.1:1", xfp: "https", want: "https://hub.lan"},
		{name: "untrusted proxy https", host: "hub.lan", peer: "192.0.2.1:1", xfp: "https", want: "http://hub.lan"},
		{name: "unsafe host", host: "evil;id", want: ""},
		{name: "quote in host", host: `a"b`, want: ""},
		{name: "space in host", host: "a b", want: ""},
		{name: "unsafe public_url", publicURL: "https://x/$(id)", host: "hub.lan", want: ""},
		{name: "not http", publicURL: "ftp://x", host: "hub.lan", want: ""},
	} {
		req := httptest.NewRequest("GET", "/", nil)
		req.Host = c.host
		if c.peer != "" {
			req.RemoteAddr = c.peer
		}
		if c.xfp != "" {
			req.Header.Set("X-Forwarded-Proto", c.xfp)
		}
		req.Header.Set("X-Forwarded-Host", "forwarded.example")
		if got := BaseURL(NoteForwardedProto(req, trusted), c.publicURL); got != c.want {
			t.Errorf("%s: BaseURL = %q; want %q", c.name, got, c.want)
		}
		if got := SafeBaseURL(c.want); got != (c.want != "") {
			t.Errorf("%s: SafeBaseURL(%q) = %v", c.name, c.want, got)
		}
	}
}
