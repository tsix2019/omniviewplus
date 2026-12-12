package update

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"

	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/hubtest"
	"github.com/tsix2019/omniviewplus/hub/ingest"
	"github.com/tsix2019/omniviewplus/internal/ghrelease"
	"github.com/tsix2019/omniviewplus/internal/ghrelease/ghtest"
	"github.com/tsix2019/omniviewplus/proto/capability"
	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
)

const updateCheckPath = "/api/v1/system/update-check"

type apiEnv struct {
	*hubtest.Env
	gh *ghtest.Server
}

// newAPIEnv registers the update routes on a hubtest hub. The ingest hub of
// hubtest is real and has no agents connected, so every device is offline
// here; the path that actually pushes an upgrade is covered in upgrade_test.go.
func newAPIEnv(t *testing.T, enabled bool) *apiEnv {
	t.Helper()
	return newAPIEnvWithAgents(t, enabled, nil)
}

// newAPIEnvWithAgents is newAPIEnv with agents in place of hubtest's ingest
// hub when it is not nil (review A3-2: errors after the online check).
func newAPIEnvWithAgents(t *testing.T, enabled bool, agents Agents) *apiEnv {
	t.Helper()
	e := &apiEnv{Env: hubtest.New(t), gh: ghtest.New(t, testRepo)}
	e.gh.Publish("0.2.0", nil)
	if agents == nil {
		agents = e.Ingest
	}
	New(Options{
		Settings: e.Store, Devices: e.Store, Agents: agents, Clock: e.Clock,
		Repo:    openRepo(t, map[string]string{"ovp-agent_0.2.0_linux_amd64": "agent-0.2.0"}),
		Enabled: enabled, Version: "0.1.0", PublicURL: "https://mon.example.com",
		GitHub: &ghrelease.Client{Repo: testRepo, HTTP: e.gh.Client()},
	}).RegisterRoutes(e.Server)
	return e
}

// addDevice stores a device that last said hello with the given install type
// and capabilities.
func (e *apiEnv) addDevice(t *testing.T, name, installType string, caps ...string) int64 {
	t.Helper()
	ctx := context.Background()
	_, hash := ingest.NewToken(ingest.PrefixDevice)
	id, err := e.Store.CreateDevice(ctx, name, "", hash, "")
	if err != nil {
		t.Fatal(err)
	}
	hello := &ovpv1.Hello{Protocol: ovpv1.ProtocolVersion, AgentVersion: "0.1.0", InstallType: installType, Hostname: name, Os: "linux", Arch: "amd64", Capabilities: caps}
	if err := e.Store.UpdateDeviceHello(ctx, id, hello, "127.0.0.1"); err != nil {
		t.Fatal(err)
	}
	return id
}

func upgradeURL(id int64) string { return fmt.Sprintf("/api/v1/devices/%d/upgrade", id) }

// Do validates path, method, status and body against proto/openapi.yaml, so
// every Do call below is also a contract check.

func TestUpdateCheckContract(t *testing.T) {
	e := newAPIEnv(t, true)
	// No body: Do still sends Content-Type: application/json.
	resp := e.Do(auth.RoleAdmin, http.MethodPost, updateCheckPath, nil)
	if resp.Status != http.StatusOK {
		t.Fatalf("status = %d, body = %s", resp.Status, resp.Body)
	}
	var st Status
	resp.JSON(&st)
	if !st.Enabled || st.Latest != "0.2.0" || !st.Available || st.CheckedAt != e.Clock.Now().UnixMilli() ||
		st.NotesURL != "https://github.com/tsix2019/omniviewplus/releases/tag/v0.2.0" {
		t.Errorf("status = %+v", st)
	}
}

func TestUpdateCheckDisabledContract(t *testing.T) {
	e := newAPIEnv(t, false)
	resp := e.Do(auth.RoleAdmin, http.MethodPost, updateCheckPath, nil)
	if resp.Status != http.StatusConflict || resp.ErrorCode() != "update_disabled" {
		t.Fatalf("status = %d, body = %s", resp.Status, resp.Body)
	}
	if n := len(e.gh.Requests()); n != 0 {
		t.Errorf("%d requests reached GitHub although checks are disabled", n)
	}
}

func TestUpdateCheckGitHubDownContract(t *testing.T) {
	e := newAPIEnv(t, true)
	e.gh.SetAPIStatus(http.StatusServiceUnavailable)
	resp := e.Do(auth.RoleAdmin, http.MethodPost, updateCheckPath, nil)
	if resp.Status != http.StatusBadGateway || resp.ErrorCode() != "update_check_failed" {
		t.Fatalf("status = %d, body = %s", resp.Status, resp.Body)
	}
}

func TestDeviceUpgradeErrorContract(t *testing.T) {
	e := newAPIEnv(t, true)
	binary := e.addDevice(t, "web-1", "binary")
	docker := e.addDevice(t, "web-2", "docker")

	resp := e.Do(auth.RoleOperator, http.MethodPost, upgradeURL(999999), map[string]string{})
	if resp.Status != http.StatusNotFound || resp.ErrorCode() != "not_found" {
		t.Errorf("unknown device: %d %s", resp.Status, resp.Body)
	}

	// "abc" is not a valid path parameter, so skip contract validation.
	resp = e.DoRaw(auth.RoleOperator, http.MethodPost, "/api/v1/devices/abc/upgrade", map[string]string{})
	if resp.Status != http.StatusNotFound || resp.ErrorCode() != "not_found" {
		t.Errorf("non-numeric id: %d %s", resp.Status, resp.Body)
	}

	// The body is required and must be JSON. DoRaw, because the request
	// itself violates the description.
	resp = e.DoRaw(auth.RoleOperator, http.MethodPost, upgradeURL(binary), "{not json")
	if resp.Status != http.StatusBadRequest {
		t.Errorf("malformed body: %d %s", resp.Status, resp.Body)
	}

	resp = e.Do(auth.RoleOperator, http.MethodPost, upgradeURL(docker), map[string]string{"version": "0.2.0"})
	if resp.Status != http.StatusConflict || resp.ErrorCode() != "managed_install" {
		t.Errorf("managed install: %d %s", resp.Status, resp.Body)
	}

	// No agent is connected to the ingest hub of hubtest.
	resp = e.Do(auth.RoleOperator, http.MethodPost, upgradeURL(binary), map[string]string{"version": "0.2.0"})
	if resp.Status != http.StatusConflict || resp.ErrorCode() != "device_offline" {
		t.Errorf("offline device: %d %s", resp.Status, resp.Body)
	}
	resp = e.Do(auth.RoleOperator, http.MethodPost, upgradeURL(binary), map[string]string{})
	if resp.Status != http.StatusConflict || resp.ErrorCode() != "device_offline" {
		t.Errorf("offline device, empty object: %d %s", resp.Status, resp.Body)
	}
}

func TestUpdateRouteRoles(t *testing.T) {
	e := newAPIEnv(t, true)
	upgrade := upgradeURL(e.addDevice(t, "web-1", "binary"))
	body := map[string]string{"version": "0.2.0"}

	for _, path := range []string{updateCheckPath, upgrade} {
		if resp := e.Do(hubtest.Anonymous, http.MethodPost, path, body); resp.Status != http.StatusUnauthorized {
			t.Errorf("anonymous POST %s = %d, want 401", path, resp.Status)
		}
		for _, role := range []auth.Role{hubtest.ReadOnly, auth.RoleViewer} {
			if resp := e.Do(role, http.MethodPost, path, body); resp.Status != http.StatusForbidden {
				t.Errorf("%s POST %s = %d, want 403", role, path, resp.Status)
			}
		}
	}

	if resp := e.Do(auth.RoleOperator, http.MethodPost, updateCheckPath, nil); resp.Status != http.StatusForbidden {
		t.Errorf("operator POST update-check = %d, want 403", resp.Status)
	}
	// Operators and admins pass the role check; the device is offline, so
	// they get the business error rather than 403.
	for _, role := range []auth.Role{auth.RoleOperator, auth.RoleAdmin} {
		if resp := e.Do(role, http.MethodPost, upgrade, body); resp.ErrorCode() != "device_offline" {
			t.Errorf("%s POST upgrade = %d %s, want 409 device_offline", role, resp.Status, resp.Body)
		}
	}

	if n := len(e.gh.Requests()); n != 0 {
		t.Errorf("GitHub was contacted %d times; refused requests must not trigger a check", n)
	}
	if resp := e.Do(auth.RoleAdmin, http.MethodPost, updateCheckPath, nil); resp.Status != http.StatusOK {
		t.Errorf("admin POST update-check = %d %s, want 200", resp.Status, resp.Body)
	}
}

// The 202 response cannot be produced through hubtest (no device is ever
// online there), so its shape is checked against the description directly.
// upgrade_test.go covers the behaviour that produces it.
func TestUpgradeOutcomeMatchesSpec(t *testing.T) {
	doc, err := openapi3.NewLoader().LoadFromFile(hubtest.SpecPath())
	if err != nil {
		t.Fatalf("load openapi.yaml: %v", err)
	}
	item := doc.Paths.Find("/api/v1/devices/{id}/upgrade")
	if item == nil || item.Post == nil {
		t.Fatal("openapi.yaml has no POST /api/v1/devices/{id}/upgrade")
	}
	ref := item.Post.Responses.Status(http.StatusAccepted)
	if ref == nil || ref.Value == nil || ref.Value.Content.Get("application/json") == nil {
		t.Fatal("openapi.yaml documents no JSON 202 response for the upgrade route")
	}
	raw, _ := json.Marshal(UpgradeOutcome{DeviceID: 7, FromVersion: "0.1.0", Version: "0.2.0"})
	var v any
	json.Unmarshal(raw, &v)
	if err := ref.Value.Content.Get("application/json").Schema.Value.VisitJSON(v); err != nil {
		t.Fatalf("UpgradeOutcome does not match DeviceUpgradeResponse: %v\n%s", err, raw)
	}
}

// The hub has no signed SHA256SUMS for 0.2.0 and update checks are off, so
// an agent that requires a signature gets 409 signature_unavailable, while an
// older agent is still upgraded (202). Both responses are contract-checked.
func TestDeviceUpgradeSignatureContract(t *testing.T) {
	agents := &fakeAgents{online: true}
	e := newAPIEnvWithAgents(t, false, agents)
	signed := e.addDevice(t, "web-1", "binary", capability.UpgradeSigned)
	old := e.addDevice(t, "web-2", "binary")

	resp := e.Do(auth.RoleOperator, http.MethodPost, upgradeURL(signed), map[string]string{"version": "0.2.0"})
	if resp.Status != http.StatusConflict || resp.ErrorCode() != "signature_unavailable" {
		t.Fatalf("signed agent: %d %s", resp.Status, resp.Body)
	}
	if len(agents.sent) != 0 {
		t.Fatal("an upgrade was sent to the signed agent")
	}
	resp = e.Do(auth.RoleOperator, http.MethodPost, upgradeURL(old), map[string]string{"version": "0.2.0"})
	if resp.Status != http.StatusAccepted {
		t.Fatalf("old agent: %d %s", resp.Status, resp.Body)
	}
	if len(agents.sent) != 1 || len(agents.sent[0].GetSums()) != 0 {
		t.Fatalf("sent = %v", agents.sent)
	}
}
