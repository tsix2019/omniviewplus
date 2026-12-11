package api_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/config"
	"github.com/tsix2019/omniviewplus/hub/hubtest"
	"github.com/tsix2019/omniviewplus/hub/ingest"
)

// probeEnv is hubtest.Env plus the few helpers these tests need.
type probeEnv struct {
	*hubtest.Env
	T *testing.T
}

func newProbeEnv(t *testing.T) *probeEnv {
	t.Helper()
	e := hubtest.New(t, func(c *config.Config) {
		c.PublicURL = "https://mon.example.com"
		c.HubProbeAllow = "any"
	})
	return &probeEnv{Env: e, T: t}
}

// decode checks the status and decodes the JSON body.
func decode[T any](t *testing.T, rec *hubtest.Response, wantStatus int) T {
	t.Helper()
	if rec.Status != wantStatus {
		t.Fatalf("status %d, want %d; body: %s", rec.Status, wantStatus, rec.Body)
	}
	var v T
	if err := json.Unmarshal(rec.Body, &v); err != nil {
		t.Fatalf("decode body: %v; body: %s", err, rec.Body)
	}
	return v
}

// Device inserts a device that declared the given capabilities.
func (e *probeEnv) Device(name string, caps ...string) int64 {
	e.T.Helper()
	ctx := context.Background()
	id, err := e.Store.CreateDevice(ctx, name, "", "hash-"+name, "")
	if err != nil {
		e.T.Fatalf("create device: %v", err)
	}
	if err := e.Store.SetDeviceCapabilities(ctx, id, caps); err != nil {
		e.T.Fatalf("set capabilities: %v", err)
	}
	return id
}

// AuditCount returns the number of audit log rows with this action.
func (e *probeEnv) AuditCount(action string) int {
	e.T.Helper()
	var n int
	if err := e.Store.Reader().QueryRow(`SELECT COUNT(*) FROM audit_log WHERE action = ?`, action).Scan(&n); err != nil {
		e.T.Fatal(err)
	}
	return n
}

// roleCase is one route with the lowest role that may call it.
type roleCase struct {
	Method, Path string
	Body         any
	Min          auth.Role
}

// CheckRoles asserts 401 without credentials, 403 below the minimum role and
// anything but 401/403 at the minimum role and above.
func (e *probeEnv) CheckRoles(cases []roleCase) {
	e.T.Helper()
	for _, c := range cases {
		if rec := e.Do(hubtest.Anonymous, c.Method, c.Path, c.Body); rec.Status != http.StatusUnauthorized {
			e.T.Errorf("%s %s without credentials: status %d, want 401", c.Method, c.Path, rec.Status)
		}
		for _, role := range []auth.Role{auth.RoleViewer, auth.RoleOperator, auth.RoleAdmin} {
			rec := e.Do(role, c.Method, c.Path, c.Body)
			allowed := role.AtLeast(c.Min)
			if !allowed && rec.Status != http.StatusForbidden {
				e.T.Errorf("%s %s as %s: status %d, want 403", c.Method, c.Path, role, rec.Status)
			}
			if allowed && (rec.Status == http.StatusUnauthorized || rec.Status == http.StatusForbidden) {
				e.T.Errorf("%s %s as %s: status %d, want the request to be let through", c.Method, c.Path, role, rec.Status)
			}
		}
	}
}

type probeBody struct {
	ID          int64  `json:"id"`
	DeviceID    *int64 `json:"device_id"`
	Runner      string `json:"runner"`
	Name        string `json:"name"`
	Kind        string `json:"kind"`
	Target      string `json:"target"`
	IntervalSec int    `json:"interval_sec"`
	TimeoutSec  int    `json:"timeout_sec"`
	Expect      string `json:"expect"`
	Severity    string `json:"severity"`
	Enabled     bool   `json:"enabled"`
	Params      struct {
		JSONPath   string `json:"json_path"`
		JSONExpect string `json:"json_expect"`
		Steps      []struct {
			Method string `json:"method"`
			URL    string `json:"url"`
		} `json:"steps"`
		MinDays  int    `json:"min_days"`
		Count    int    `json:"count"`
		DNSType  string `json:"dns_type"`
		GraceSec int    `json:"grace_sec"`
	} `json:"params"`
	LastOK         *bool    `json:"last_ok"`
	LastValue      *float64 `json:"last_value"`
	AgentSupported bool     `json:"agent_supported"`
	CreatedAt      int64    `json:"created_at"`
	PushToken      string   `json:"push_token"`
	PushURL        string   `json:"push_url"`
}

type probeList struct {
	Items      []probeBody `json:"items"`
	NextCursor *string     `json:"next_cursor"`
}

func TestHubProbeLifecycle(t *testing.T) {
	e := newProbeEnv(t)

	empty := decode[probeList](t, e.Do(auth.RoleViewer, "GET", "/api/v1/probes", nil), 200)
	if empty.Items == nil || len(empty.Items) != 0 || empty.NextCursor != nil {
		t.Fatalf(`an empty list must be {"items": [], "next_cursor": null}: %+v`, empty)
	}

	created := decode[probeBody](t, e.Do(auth.RoleOperator, "POST", "/api/v1/probes", map[string]any{
		"name": "site certificate", "kind": "tls", "target": "example.com:443", "interval_sec": 300,
		"params": map[string]any{"min_days": 14, "count": 9, "grace_sec": 5},
	}), 201)
	if created.ID == 0 || created.DeviceID != nil || created.Runner != "hub" || created.Kind != "tls" ||
		created.IntervalSec != 300 || created.TimeoutSec != 10 || created.Severity != "warning" || !created.Enabled ||
		created.Params.MinDays != 14 || created.LastOK != nil || created.LastValue != nil || !created.AgentSupported ||
		created.CreatedAt != e.Clock.Now().UnixMilli() || created.PushToken != "" || created.PushURL != "" {
		t.Fatalf("created probe: %+v", created)
	}
	if created.Params.Count != 0 || created.Params.GraceSec != 0 {
		t.Errorf("params that do not belong to a tls probe must be dropped: %+v", created.Params)
	}
	if n := e.AuditCount("probe.create"); n != 1 {
		t.Errorf("probe.create audit rows = %d, want 1", n)
	}

	path := fmt.Sprintf("/api/v1/probes/%d", created.ID)
	updated := decode[probeBody](t, e.Do(auth.RoleOperator, "PUT", path, map[string]any{
		"name": "cert", "target": "example.org:8443", "interval_sec": 600, "timeout_sec": 5, "severity": "critical",
		"enabled": false, "params": map[string]any{"min_days": 30},
	}), 200)
	if updated.Name != "cert" || updated.Kind != "tls" || updated.Target != "example.org:8443" || updated.IntervalSec != 600 ||
		updated.TimeoutSec != 5 || updated.Severity != "critical" || updated.Enabled || updated.Params.MinDays != 30 || updated.Runner != "hub" {
		t.Fatalf("updated probe: %+v", updated)
	}
	if n := e.AuditCount("probe.update"); n != 1 {
		t.Errorf("probe.update audit rows = %d, want 1", n)
	}
	if rec := e.Do(auth.RoleOperator, "PUT", path, map[string]any{"name": "cert", "kind": "tcp", "target": "example.org:8443"}); rec.Status != 400 {
		t.Errorf("changing the kind: status %d, want 400", rec.Status)
	}
	if rec := e.Do(auth.RoleOperator, "PUT", "/api/v1/probes/99999", map[string]any{"name": "x", "target": "h:1"}); rec.Status != 404 {
		t.Errorf("updating a missing probe: status %d, want 404", rec.Status)
	}

	// The default list shows hub probes only; runner=agent and runner=all filter.
	dev := e.Device("web-1")
	decode[probeBody](t, e.Do(auth.RoleOperator, "POST", fmt.Sprintf("/api/v1/devices/%d/probes", dev),
		map[string]any{"name": "ssh", "kind": "tcp", "target": "127.0.0.1:22"}), 201)
	for query, want := range map[string]int{"": 1, "?runner=hub": 1, "?runner=agent": 1, "?runner=all": 2} {
		list := decode[probeList](t, e.Do(auth.RoleViewer, "GET", "/api/v1/probes"+query, nil), 200)
		if len(list.Items) != want {
			t.Errorf("GET /api/v1/probes%s: %d items, want %d", query, len(list.Items), want)
		}
	}
	if rec := e.Do(auth.RoleViewer, "GET", "/api/v1/probes?runner=cloud", nil); rec.Status != 400 {
		t.Errorf("unknown runner filter: status %d, want 400", rec.Status)
	}

	// The phase-1 delete route also works for hub probes.
	if rec := e.Do(auth.RoleOperator, "DELETE", path, nil); rec.Status != http.StatusNoContent && rec.Status != http.StatusOK {
		t.Fatalf("DELETE %s: status %d, want 204 or 200; body: %s", path, rec.Status, string(rec.Body))
	}
	left := decode[probeList](t, e.Do(auth.RoleViewer, "GET", "/api/v1/probes", nil), 200)
	if len(left.Items) != 0 {
		t.Errorf("hub probes after the delete: %+v", left.Items)
	}
}

func TestPushAndDomainProbes(t *testing.T) {
	e := newProbeEnv(t)

	push := decode[probeBody](t, e.Do(auth.RoleOperator, "POST", "/api/v1/probes", map[string]any{
		"name": "weekly backup", "kind": "push", "target": "ignored", "interval_sec": 604800, "params": map[string]any{"grace_sec": 3600},
	}), 201)
	if !strings.HasPrefix(push.PushToken, "ovp_hb_") || len(push.PushToken) != len("ovp_hb_")+43 {
		t.Fatalf("push_token = %q", push.PushToken)
	}
	if push.PushURL != "https://mon.example.com/api/v1/push/"+push.PushToken {
		t.Errorf("push_url = %q", push.PushURL)
	}
	if push.Target != "" || push.IntervalSec != 604800 || push.Params.GraceSec != 3600 || push.Runner != "hub" {
		t.Errorf("push probe: %+v", push)
	}
	stored, err := e.Store.ProbeByPushTokenHash(context.Background(), ingest.HashToken(push.PushToken))
	if err != nil || stored.ID != push.ID {
		t.Fatalf("the token hash must lead back to the probe: %+v, %v", stored, err)
	}

	// The token is shown once: it is in no later response and not in the audit log.
	list := e.Do(auth.RoleViewer, "GET", "/api/v1/probes", nil)
	if strings.Contains(string(list.Body), push.PushToken) || strings.Contains(string(list.Body), "push_token") {
		t.Error("the list response leaks the heartbeat token")
	}
	upd := e.Do(auth.RoleOperator, "PUT", fmt.Sprintf("/api/v1/probes/%d", push.ID), map[string]any{"name": "weekly backup", "interval_sec": 86400})
	if upd.Status != 200 || strings.Contains(string(upd.Body), "push_token") {
		t.Errorf("update of a push probe: status %d, body %s", upd.Status, string(upd.Body))
	}
	var leaked int
	if err := e.Store.Reader().QueryRow(`SELECT COUNT(*) FROM probes WHERE push_token_hash = ?1 OR instr(params, ?1) > 0`, push.PushToken).Scan(&leaked); err != nil || leaked != 0 {
		t.Errorf("plain token stored in the probes table: %d rows, err %v", leaked, err)
	}
	// The same token keeps working after the update.
	if stored, err := e.Store.ProbeByPushTokenHash(context.Background(), ingest.HashToken(push.PushToken)); err != nil || stored.IntervalSec != 86400 {
		t.Errorf("after the update: %+v, %v", stored, err)
	}

	domain := decode[probeBody](t, e.Do(auth.RoleOperator, "POST", "/api/v1/probes", map[string]any{
		"name": "domain", "kind": "domain", "target": "Example.COM", "interval_sec": 60, "params": map[string]any{"min_days": 30},
	}), 201)
	if domain.Target != "example.com" || domain.IntervalSec != 43200 || domain.Params.MinDays != 30 {
		t.Errorf("domain probe: %+v", domain)
	}
}

func TestDeviceProbesAndCapabilities(t *testing.T) {
	e := newProbeEnv(t)
	modern := e.Device("web-1", "probe.icmp", "probe.dns", "probe.tls", "probe.container", "probe.multistep", "probe.http_json")
	old := e.Device("legacy-1")
	url := func(dev int64) string { return fmt.Sprintf("/api/v1/devices/%d/probes", dev) }

	bodies := []map[string]any{
		{"name": "ping", "kind": "icmp", "target": "192.168.1.1", "params": map[string]any{"count": 5}},
		{"name": "resolve", "kind": "dns", "target": "example.com", "expect": "93.184.", "params": map[string]any{"dns_type": "a", "dns_server": "192.168.1.1"}},
		{"name": "api", "kind": "http", "target": "http://127.0.0.1:8080/health", "params": map[string]any{"json_path": "status", "json_expect": "== ok"}},
		{"name": "login", "kind": "multistep", "params": map[string]any{"steps": []map[string]any{
			{"method": "post", "url": "http://127.0.0.1:8080/login", "body": `{"u":"a"}`, "extract": map[string]string{"token": "data.token"}},
			{"url": "http://127.0.0.1:8080/me", "headers": map[string]string{"Authorization": "Bearer {{token}}"}, "json_path": "name", "json_expect": "exists"},
		}}},
		{"name": "db", "kind": "container", "target": "postgres"},
		{"name": "plain", "kind": "http", "target": "http://127.0.0.1:8080/"},
	}
	for _, body := range bodies {
		got := decode[probeBody](t, e.Do(auth.RoleOperator, "POST", url(modern), body), 201)
		if got.DeviceID == nil || *got.DeviceID != modern || got.Runner != "agent" || !got.AgentSupported {
			t.Errorf("%s on a current agent: %+v", body["name"], got)
		}
		switch got.Kind {
		case "dns":
			if got.Params.DNSType != "A" || got.Expect != "93.184." {
				t.Errorf("dns probe not normalised: %+v", got)
			}
		case "multistep":
			if len(got.Params.Steps) != 2 || got.Params.Steps[0].Method != "POST" || got.Params.Steps[1].Method != "GET" {
				t.Errorf("multistep steps not normalised: %+v", got.Params.Steps)
			}
		}

		legacy := decode[probeBody](t, e.Do(auth.RoleOperator, "POST", url(old), body), 201)
		wantSupported := body["name"] == "plain"
		if legacy.AgentSupported != wantSupported {
			t.Errorf("%s on a phase-1 agent: agent_supported = %v, want %v", body["name"], legacy.AgentSupported, wantSupported)
		}
	}

	list := decode[probeList](t, e.Do(auth.RoleViewer, "GET", url(modern), nil), 200)
	if len(list.Items) != len(bodies) || list.Items[0].Name != "ping" {
		t.Fatalf("device list: %+v", list.Items)
	}
	if rec := e.Do(auth.RoleViewer, "GET", url(99999), nil); rec.Status != 404 {
		t.Errorf("probes of a missing device: status %d, want 404", rec.Status)
	}
	if rec := e.Do(auth.RoleOperator, "POST", url(99999), bodies[0]); rec.Status != 404 {
		t.Errorf("creating on a missing device: status %d, want 404", rec.Status)
	}
}

func TestProbeValidation(t *testing.T) {
	e := newProbeEnv(t)
	dev := e.Device("web-1", "probe.icmp", "probe.dns", "probe.tls", "probe.container", "probe.multistep", "probe.http_json")
	hub := "/api/v1/probes"
	device := fmt.Sprintf("/api/v1/devices/%d/probes", dev)

	steps := func(n int) []map[string]any {
		out := make([]map[string]any, n)
		for i := range out {
			out[i] = map[string]any{"url": "http://127.0.0.1/"}
		}
		return out
	}
	bad := []struct {
		name, path string
		body       any
	}{
		{"missing name", hub, map[string]any{"kind": "tcp", "target": "h:1"}},
		{"blank name", hub, map[string]any{"name": "   ", "kind": "tcp", "target": "h:1"}},
		{"name too long", hub, map[string]any{"name": strings.Repeat("n", 65), "kind": "tcp", "target": "h:1"}},
		{"missing kind", hub, map[string]any{"name": "x", "target": "h:1"}},
		{"unknown kind", hub, map[string]any{"name": "x", "kind": "ftp", "target": "h:1"}},
		{"unknown field", hub, map[string]any{"name": "x", "kind": "tcp", "target": "h:1", "colour": "red"}},
		{"unknown params field", hub, map[string]any{"name": "x", "kind": "tcp", "target": "h:1", "params": map[string]any{"retries": 3}}},
		{"not JSON", hub, `{"name":`},
		{"bad severity", hub, map[string]any{"name": "x", "kind": "tcp", "target": "h:1", "severity": "fatal"}},
		{"interval too short", hub, map[string]any{"name": "x", "kind": "tcp", "target": "h:1", "interval_sec": 5}},
		{"interval too long", hub, map[string]any{"name": "x", "kind": "tcp", "target": "h:1", "interval_sec": 3601}},
		{"timeout too long", hub, map[string]any{"name": "x", "kind": "tcp", "target": "h:1", "timeout_sec": 31}},
		{"process on the hub", hub, map[string]any{"name": "x", "kind": "process", "target": "nginx"}},
		{"container on the hub", hub, map[string]any{"name": "x", "kind": "container", "target": "nginx"}},
		{"domain on a device", device, map[string]any{"name": "x", "kind": "domain", "target": "example.com"}},
		{"push on a device", device, map[string]any{"name": "x", "kind": "push"}},
		{"tls without a port", hub, map[string]any{"name": "x", "kind": "tls", "target": "example.com"}},
		{"tls negative min_days", hub, map[string]any{"name": "x", "kind": "tls", "target": "example.com:443", "params": map[string]any{"min_days": -1}}},
		{"tls min_days too large", hub, map[string]any{"name": "x", "kind": "tls", "target": "example.com:443", "params": map[string]any{"min_days": 3651}}},
		{"icmp with a port", device, map[string]any{"name": "x", "kind": "icmp", "target": "gw.lan:80"}},
		{"icmp count too large", device, map[string]any{"name": "x", "kind": "icmp", "target": "gw.lan", "params": map[string]any{"count": 11}}},
		{"dns unknown type", device, map[string]any{"name": "x", "kind": "dns", "target": "example.com", "params": map[string]any{"dns_type": "SRV"}}},
		{"http json_expect without json_path", hub, map[string]any{"name": "x", "kind": "http", "target": "http://h/", "params": map[string]any{"json_expect": "== 1"}}},
		{"http bad json_path", hub, map[string]any{"name": "x", "kind": "http", "target": "http://h/", "params": map[string]any{"json_path": "a..b"}}},
		{"http bad json_expect", hub, map[string]any{"name": "x", "kind": "http", "target": "http://h/", "params": map[string]any{"json_path": "a", "json_expect": "~= 1"}}},
		{"multistep without steps", hub, map[string]any{"name": "x", "kind": "multistep"}},
		{"multistep nine steps", hub, map[string]any{"name": "x", "kind": "multistep", "params": map[string]any{"steps": steps(9)}}},
		{"multistep with a target", hub, map[string]any{"name": "x", "kind": "multistep", "target": "http://h/", "params": map[string]any{"steps": steps(1)}}},
		{"multistep bad step condition", hub, map[string]any{"name": "x", "kind": "multistep", "params": map[string]any{"steps": []map[string]any{
			{"url": "http://h/", "json_path": "a", "json_expect": "> ten"}}}}},
		{"multistep bad extract path", hub, map[string]any{"name": "x", "kind": "multistep", "params": map[string]any{"steps": []map[string]any{
			{"url": "http://h/", "extract": map[string]string{"t": "a[x]"}}}}}},
		{"multistep negative status", hub, map[string]any{"name": "x", "kind": "multistep", "params": map[string]any{"steps": []map[string]any{
			{"url": "http://h/", "expect_status": -200}}}}},
		{"domain with a scheme", hub, map[string]any{"name": "x", "kind": "domain", "target": "https://example.com"}},
		{"domain without a dot", hub, map[string]any{"name": "x", "kind": "domain", "target": "localhost"}},
		{"push interval too long", hub, map[string]any{"name": "x", "kind": "push", "interval_sec": 2678401}},
		{"push interval too short", hub, map[string]any{"name": "x", "kind": "push", "interval_sec": 5}},
		{"push negative grace", hub, map[string]any{"name": "x", "kind": "push", "params": map[string]any{"grace_sec": -1}}},
		{"push grace too long", hub, map[string]any{"name": "x", "kind": "push", "params": map[string]any{"grace_sec": 604801}}},
	}
	for _, tt := range bad {
		if rec := e.Do(auth.RoleOperator, "POST", tt.path, tt.body); rec.Status != 400 {
			t.Errorf("%s: status %d, body %s; want 400", tt.name, rec.Status, string(rec.Body))
		}
	}
	rec := e.Do(auth.RoleOperator, "POST", hub, map[string]any{"name": "x", "kind": "process", "target": "nginx"})
	if rec.ErrorCode() != "bad_request" || !strings.Contains(string(rec.Body), "need an agent") {
		t.Errorf("error body = %s, want code bad_request and a message that explains the problem", string(rec.Body))
	}
	if n := e.AuditCount("probe.create"); n != 0 {
		t.Errorf("rejected requests wrote %d audit rows", n)
	}
	all := decode[probeList](t, e.Do(auth.RoleViewer, "GET", "/api/v1/probes?runner=all", nil), 200)
	if len(all.Items) != 0 {
		t.Errorf("rejected requests created probes: %+v", all.Items)
	}
}

func TestProbeRoles(t *testing.T) {
	e := newProbeEnv(t)
	dev := e.Device("web-1")
	body := map[string]any{"name": "ssh", "kind": "tcp", "target": "127.0.0.1:22"}
	id := decode[probeBody](t, e.Do(auth.RoleOperator, "POST", "/api/v1/probes", body), 201).ID
	e.CheckRoles([]roleCase{
		{Method: "GET", Path: "/api/v1/probes", Min: auth.RoleViewer},
		{Method: "POST", Path: "/api/v1/probes", Body: body, Min: auth.RoleOperator},
		{Method: "GET", Path: fmt.Sprintf("/api/v1/devices/%d/probes", dev), Min: auth.RoleViewer},
		{Method: "POST", Path: fmt.Sprintf("/api/v1/devices/%d/probes", dev), Body: body, Min: auth.RoleOperator},
		{Method: "PUT", Path: fmt.Sprintf("/api/v1/probes/%d", id), Body: map[string]any{"name": "ssh", "target": "127.0.0.1:22"}, Min: auth.RoleOperator},
	})
}

// multistepBody is a two-step probe whose second step carries secrets.
func multistepBody(name string) map[string]any {
	return map[string]any{"name": name, "kind": "multistep", "params": map[string]any{"steps": []map[string]any{
		{"url": "http://k.lan:8080/health", "headers": map[string]string{"X-Api-Key": "k3y"}},
		{"method": "POST", "url": "http://127.0.0.1:8080/login", "body": `{"password":"hunter2"}`,
			"headers": map[string]string{"Authorization": "Bearer s3cret", "Accept": "application/json", "X-Empty": ""}},
	}}}
}

type stepBody struct {
	Method  string            `json:"method"`
	URL     string            `json:"url"`
	Headers map[string]string `json:"headers"`
	Body    string            `json:"body"`
}

func stepsOf(t *testing.T, rec *hubtest.Response, status int) []stepBody {
	t.Helper()
	v := decode[struct {
		Params struct {
			Steps []stepBody `json:"steps"`
		} `json:"params"`
	}](t, rec, status)
	return v.Params.Steps
}

// D10: viewers and read-scope tokens see multistep header values and bodies
// masked in every probe response; operators and admins see them in clear.
func TestMultistepSecretsAreMaskedForViewers(t *testing.T) {
	e := newProbeEnv(t)
	dev := e.Device("web-1", "probe.multistep")
	hubID := decode[probeBody](t, e.Do(auth.RoleOperator, "POST", "/api/v1/probes", multistepBody("hub login")), 201).ID
	decode[probeBody](t, e.Do(auth.RoleOperator, "POST", fmt.Sprintf("/api/v1/devices/%d/probes", dev), multistepBody("agent login")), 201)

	lists := []string{"/api/v1/probes?runner=all", "/api/v1/probes", fmt.Sprintf("/api/v1/devices/%d/probes", dev)}
	for _, role := range []auth.Role{auth.RoleViewer, hubtest.ReadOnly, auth.RoleOperator, auth.RoleAdmin} {
		masked := role == auth.RoleViewer || role == hubtest.ReadOnly
		for _, path := range lists {
			rec := e.Do(role, "GET", path, nil)
			if rec.Status != 200 {
				t.Fatalf("GET %s as %s: %d", path, role, rec.Status)
			}
			body := string(rec.Body)
			if leaked := strings.Contains(body, "s3cret") || strings.Contains(body, "hunter2"); leaked == masked {
				t.Errorf("GET %s as %s: secrets in clear = %v, want %v; body %s", path, role, leaked, !masked, body)
			}
			var l struct {
				Items []struct {
					Params struct {
						Steps []stepBody `json:"steps"`
					} `json:"params"`
				} `json:"items"`
			}
			rec.JSON(&l)
			for _, it := range l.Items {
				st := it.Params.Steps[1]
				if masked && (st.Headers["Authorization"] != "********" || st.Headers["Accept"] != "********" ||
					st.Headers["X-Empty"] != "" || st.Body != "********" || st.URL != "http://127.0.0.1:8080/login" || st.Method != "POST") {
					t.Errorf("GET %s as %s: step %+v, want header values and the body masked, empty values and the rest kept", path, role, st)
				}
				if !masked && (st.Headers["Authorization"] != "Bearer s3cret" || st.Body != `{"password":"hunter2"}`) {
					t.Errorf("GET %s as %s: step %+v, want the values in clear", path, role, st)
				}
			}
		}
	}

	// The stored definition is never touched by masking.
	stored, err := e.Store.ProbeByID(context.Background(), hubID)
	if err != nil || stored.Params.Steps[1].Headers["Authorization"] != "Bearer s3cret" || stored.Params.Steps[1].Body != `{"password":"hunter2"}` {
		t.Fatalf("stored probe: %+v, %v", stored, err)
	}
}

// D10: an operator who sends a masked value back keeps the stored one, as
// long as the step still sends to the same place.
func TestMultistepMaskedValuesAreKeptOnUpdate(t *testing.T) {
	e := newProbeEnv(t)
	id := decode[probeBody](t, e.Do(auth.RoleOperator, "POST", "/api/v1/probes", multistepBody("login")), 201).ID
	path := fmt.Sprintf("/api/v1/probes/%d", id)

	// What a viewer saw, edited by an operator: masks sent back as they are.
	masked := multistepBody("login renamed")
	steps := masked["params"].(map[string]any)["steps"].([]map[string]any)
	steps[1]["headers"] = map[string]string{"authorization": "********", "Accept": "text/plain"}
	steps[1]["body"] = "********"
	steps[1]["method"] = "post"                     // normalised, so the same method
	steps[1]["url"] = "HTTP://127.0.0.1:8080/login" // scheme case does not matter
	steps[0]["headers"] = map[string]string{"X-Api-Key": "********"}
	steps[0]["url"] = "http://K.LAN:8080/health" // nor does host case
	got := stepsOf(t, e.Do(auth.RoleOperator, "PUT", path, masked), 200)
	if got[1].Headers["authorization"] != "Bearer s3cret" || got[1].Headers["Accept"] != "text/plain" || got[1].Body != `{"password":"hunter2"}` ||
		got[0].Headers["X-Api-Key"] != "k3y" {
		t.Fatalf("after the update: %+v, want the stored secrets kept", got)
	}

	bad := map[string]func(st []map[string]any) []map[string]any{
		"masked body with a new query": func(st []map[string]any) []map[string]any {
			st[1]["url"] = "http://127.0.0.1:8080/login?v=2"
			st[1]["body"] = "********"
			return st
		},
		"masked body with a new path": func(st []map[string]any) []map[string]any {
			st[1]["url"] = "http://127.0.0.1:8080/signin"
			st[1]["body"] = "********"
			return st
		},
		"masked body with a new method": func(st []map[string]any) []map[string]any {
			st[1]["method"] = "PUT"
			st[1]["body"] = "********"
			return st
		},
		"masked header with GET turned into POST": func(st []map[string]any) []map[string]any {
			st[0]["method"] = "POST"
			st[0]["headers"] = map[string]string{"X-Api-Key": "********"}
			return st
		},
		"masked header with a Kelvin-sign host": func(st []map[string]any) []map[string]any {
			st[0]["url"] = "http://\u212A.lan:8080/health"
			st[0]["headers"] = map[string]string{"X-Api-Key": "********"}
			return st
		},
		"masked header on a newly added step": func(st []map[string]any) []map[string]any {
			return append(st, map[string]any{"url": "http://k.lan:8080/health", "headers": map[string]string{"X-Api-Key": "********"}})
		},
		"masked header with a new host": func(st []map[string]any) []map[string]any {
			st[1]["url"] = "http://192.168.1.9:8080/login"
			st[1]["body"] = "plain"
			st[1]["headers"] = map[string]string{"Authorization": "********"}
			return st
		},
		"masked body with a new port": func(st []map[string]any) []map[string]any {
			st[1]["url"] = "http://127.0.0.1:9090/login"
			st[1]["body"] = "********"
			return st
		},
		"masked body with a new scheme": func(st []map[string]any) []map[string]any {
			st[1]["url"] = "https://127.0.0.1:8080/login"
			st[1]["body"] = "********"
			return st
		},
		"partly masked header": func(st []map[string]any) []map[string]any {
			st[1]["headers"] = map[string]string{"Authorization": "Bearer ********"}
			return st
		},
		"masked header that is not stored": func(st []map[string]any) []map[string]any {
			st[1]["headers"] = map[string]string{"X-Other": "********"}
			return st
		},
		"masked body of a step that has none": func(st []map[string]any) []map[string]any {
			st[0]["body"] = "********"
			return st
		},
	}
	for name, edit := range bad {
		body := multistepBody("login")
		prm := body["params"].(map[string]any)
		prm["steps"] = edit(prm["steps"].([]map[string]any))
		if rec := e.Do(auth.RoleOperator, "PUT", path, body); rec.Status != 400 || rec.ErrorCode() != "bad_request" {
			t.Errorf("%s: status %d, body %s; want 400 bad_request", name, rec.Status, string(rec.Body))
		}
	}
	// A new probe has nothing stored to restore.
	if rec := e.Do(auth.RoleOperator, "POST", "/api/v1/probes", masked); rec.Status != 400 {
		t.Errorf("creating with masked values: status %d, want 400", rec.Status)
	}
	stored, _ := e.Store.ProbeByID(context.Background(), id)
	if stored.Params.Steps[1].Headers["authorization"] != "Bearer s3cret" {
		t.Errorf("a refused update changed the probe: %+v", stored.Params.Steps[1])
	}
}

// Phase-1 rules that stay: no credentials in URLs, cleaned names and targets,
// expect and expect_status only where they apply, the kind never changes and
// an edit forgets the last result.
func TestProbePhaseOneRulesStay(t *testing.T) {
	e := newProbeEnv(t)
	dev := e.Device("web-1", "probe.multistep", "probe.dns")
	device := fmt.Sprintf("/api/v1/devices/%d/probes", dev)

	for _, path := range []string{"/api/v1/probes", device} {
		for _, body := range []map[string]any{
			{"name": "x", "kind": "http", "target": "https://u:p@example.com/"},
			{"name": "x", "kind": "http", "target": "http://u@example.com/"},
			{"name": "x", "kind": "multistep", "params": map[string]any{"steps": []map[string]any{{"url": "https://u:p@example.com/"}}}},
			{"name": "x", "kind": "multistep", "params": map[string]any{"steps": []map[string]any{{"url": "https://{{host}}/x"}}}},
			{"name": "x", "kind": "tcp", "target": "h:1", "expect": "ok"},
			{"name": "x", "kind": "tls", "target": "h:443", "expect": "ok"},
			{"name": "x", "kind": "dns", "target": "example.com", "expect_status": 200},
			{"name": "x", "kind": "multistep", "expect_status": 200, "params": map[string]any{"steps": []map[string]any{{"url": "http://h/"}}}},
			{"name": "x", "kind": "tcp", "target": strings.Repeat("h", 511) + ":1"},
		} {
			if path == device && body["kind"] == "tls" {
				continue
			}
			if rec := e.Do(auth.RoleOperator, "POST", path, body); rec.Status != 400 {
				t.Errorf("POST %s %v: status %d, want 400", path, body, rec.Status)
			}
		}
	}
	if rec := e.Do(auth.RoleOperator, "POST", "/api/v1/probes", map[string]any{"name": "x", "kind": "push", "expect": "ok"}); rec.Status != 400 {
		t.Errorf("push with expect: status %d, want 400", rec.Status)
	}

	created := decode[probeBody](t, e.Do(auth.RoleOperator, "POST", "/api/v1/probes", map[string]any{
		"name": " ‮site⁦ ", "kind": "tls", "target": "‫example.com:443‬",
	}), 201)
	if created.Name != "site" || created.Target != "example.com:443" {
		t.Errorf("bidi controls kept: name %q, target %q", created.Name, created.Target)
	}
	step := decode[probeBody](t, e.Do(auth.RoleOperator, "POST", "/api/v1/probes", map[string]any{
		"name": "x", "kind": "multistep", "params": map[string]any{"steps": []map[string]any{{"url": "http://h/‮a"}}},
	}), 201)
	if step.Params.Steps[0].URL != "http://h/a" {
		t.Errorf("bidi controls kept in a step url: %q", step.Params.Steps[0].URL)
	}

	// An edit forgets the last result, last_value included.
	if err := e.Store.Write(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec(`UPDATE probes SET last_ok = 1, last_checked_at = 5, last_value = 61 WHERE id = ?`, created.ID)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	before := decode[probeList](t, e.Do(auth.RoleViewer, "GET", "/api/v1/probes", nil), 200)
	if v := before.Items[0].LastValue; v == nil || *v != 61 {
		t.Fatalf("last_value before the edit: %v", v)
	}
	updated := decode[probeBody](t, e.Do(auth.RoleOperator, "PUT", fmt.Sprintf("/api/v1/probes/%d", created.ID),
		map[string]any{"name": "site", "target": "example.com:8443"}), 200)
	if updated.LastOK != nil || updated.LastValue != nil || updated.Kind != "tls" {
		t.Errorf("after an edit: %+v, want no last result and the kind kept", updated)
	}
	for _, kind := range []string{"tcp", "push", "domain"} {
		if rec := e.Do(auth.RoleOperator, "PUT", fmt.Sprintf("/api/v1/probes/%d", created.ID),
			map[string]any{"name": "site", "kind": kind, "target": "example.com:8443"}); rec.Status != 400 {
			t.Errorf("changing the kind to %s: status %d, want 400", kind, rec.Status)
		}
	}
}

// A17-2: without public_url the heartbeat URL is built from the request,
// like the install commands, so it is always absolute.
func TestPushURLWithoutPublicURL(t *testing.T) {
	e := hubtest.New(t)
	push := decode[probeBody](t, e.Do(auth.RoleOperator, "POST", "/api/v1/probes", map[string]any{"name": "cron", "kind": "push"}), 201)
	if push.PushURL != hubtest.Origin+"/api/v1/push/"+push.PushToken {
		t.Errorf("push_url = %q, want %q", push.PushURL, hubtest.Origin+"/api/v1/push/"+push.PushToken)
	}
	if push.IntervalSec != 60 {
		t.Errorf("default interval of a push probe = %d", push.IntervalSec)
	}
}

// A17-4: the audit detail names the target, never the heartbeat token.
func TestProbeAuditDetail(t *testing.T) {
	e := newProbeEnv(t)
	tls := decode[probeBody](t, e.Do(auth.RoleOperator, "POST", "/api/v1/probes", map[string]any{"name": "cert", "kind": "tls", "target": "example.com:443"}), 201)
	push := decode[probeBody](t, e.Do(auth.RoleOperator, "POST", "/api/v1/probes", map[string]any{"name": "cron", "kind": "push"}), 201)
	e.Do(auth.RoleOperator, "PUT", fmt.Sprintf("/api/v1/probes/%d", tls.ID), map[string]any{"name": "cert", "target": "example.org:443"})
	rows, err := e.Store.Reader().Query(`SELECT action, target, detail FROM audit_log WHERE action LIKE 'probe.%' ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var got []string
	for rows.Next() {
		var action, target, detail string
		if err := rows.Scan(&action, &target, &detail); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(detail, push.PushToken) || strings.Contains(detail, "ovp_hb_") {
			t.Errorf("%s %s: the audit detail holds the heartbeat token: %s", action, target, detail)
		}
		got = append(got, action+" "+target+" "+detail)
	}
	want := []string{
		fmt.Sprintf(`probe.create probe:%d {"device_id":0,"enabled":true,"kind":"tls","name":"cert","target":"example.com:443"}`, tls.ID),
		fmt.Sprintf(`probe.create probe:%d {"device_id":0,"enabled":true,"kind":"push","name":"cron"}`, push.ID),
		fmt.Sprintf(`probe.update probe:%d {"device_id":0,"enabled":true,"kind":"tls","name":"cert","target":"example.org:443"}`, tls.ID),
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("audit rows:\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// Read-scope tokens cannot change probes, whatever the role behind them.
func TestReadOnlyTokenCannotChangeProbes(t *testing.T) {
	e := newProbeEnv(t)
	dev := e.Device("web-1")
	body := map[string]any{"name": "ssh", "kind": "tcp", "target": "127.0.0.1:22"}
	id := decode[probeBody](t, e.Do(auth.RoleOperator, "POST", "/api/v1/probes", body), 201).ID
	for _, c := range []struct{ method, path string }{
		{"POST", "/api/v1/probes"},
		{"POST", fmt.Sprintf("/api/v1/devices/%d/probes", dev)},
		{"PUT", fmt.Sprintf("/api/v1/probes/%d", id)},
		{"DELETE", fmt.Sprintf("/api/v1/probes/%d", id)},
	} {
		if rec := e.Do(hubtest.ReadOnly, c.method, c.path, body); rec.Status != 403 || rec.ErrorCode() != "read_only_token" {
			t.Errorf("%s %s with a read-scope token: %d %s", c.method, c.path, rec.Status, rec.ErrorCode())
		}
	}
}

// Numbers are range-checked before the uint32 conversion of the wire form:
// 2^32+60 must not wrap to 60 and pass.
func TestProbeNumbersDoNotWrap(t *testing.T) {
	e := newProbeEnv(t)
	dev := e.Device("web-1", "probe.icmp", "probe.tls", "probe.multistep")
	const wrap = int64(1) << 32
	device := fmt.Sprintf("/api/v1/devices/%d/probes", dev)
	cases := []struct {
		name, path string
		body       map[string]any
	}{
		{"interval_sec", device, map[string]any{"name": "x", "kind": "tcp", "target": "h:1", "interval_sec": wrap + 60}},
		{"hub interval_sec", "/api/v1/probes", map[string]any{"name": "x", "kind": "tcp", "target": "h:1", "interval_sec": wrap + 60}},
		{"push interval_sec", "/api/v1/probes", map[string]any{"name": "x", "kind": "push", "interval_sec": wrap + 60}},
		{"timeout_sec", device, map[string]any{"name": "x", "kind": "tcp", "target": "h:1", "timeout_sec": wrap + 10}},
		{"domain timeout_sec", "/api/v1/probes", map[string]any{"name": "x", "kind": "domain", "target": "example.com", "timeout_sec": wrap + 10}},
		{"expect_status", device, map[string]any{"name": "x", "kind": "http", "target": "http://h/", "expect_status": wrap + 200}},
		{"count", device, map[string]any{"name": "x", "kind": "icmp", "target": "h", "params": map[string]any{"count": wrap + 4}}},
		{"min_days", device, map[string]any{"name": "x", "kind": "tls", "target": "h:443", "params": map[string]any{"min_days": wrap + 14}}},
		{"step expect_status", device, map[string]any{"name": "x", "kind": "multistep", "params": map[string]any{"steps": []map[string]any{
			{"url": "http://h/", "expect_status": wrap + 200}}}}},
		{"step expect_status below 100", device, map[string]any{"name": "x", "kind": "multistep", "params": map[string]any{"steps": []map[string]any{
			{"url": "http://h/", "expect_status": 99}}}}},
	}
	for _, c := range cases {
		if rec := e.Do(auth.RoleOperator, "POST", c.path, c.body); rec.Status != 400 || rec.ErrorCode() != "bad_request" {
			t.Errorf("%s = 2^32+n: status %d, body %s; want 400", c.name, rec.Status, string(rec.Body))
		}
	}
	id := decode[probeBody](t, e.Do(auth.RoleOperator, "POST", device, map[string]any{"name": "x", "kind": "tcp", "target": "h:1"}), 201).ID
	if rec := e.Do(auth.RoleOperator, "PUT", fmt.Sprintf("/api/v1/probes/%d", id),
		map[string]any{"name": "x", "target": "h:1", "interval_sec": wrap + 60}); rec.Status != 400 {
		t.Errorf("update with interval_sec 2^32+60: status %d, want 400", rec.Status)
	}
	all := decode[probeList](t, e.Do(auth.RoleViewer, "GET", "/api/v1/probes?runner=all", nil), 200)
	if len(all.Items) != 1 || all.Items[0].IntervalSec != 60 {
		t.Errorf("probes after the refused requests: %+v", all.Items)
	}
}

// Header names with bidi or control characters are refused, not cleaned, so
// two names cannot collide; header values are secrets and kept as given.
func TestMultistepHeaderNames(t *testing.T) {
	e := newProbeEnv(t)
	step := func(h map[string]string) map[string]any {
		return map[string]any{"name": "x", "kind": "multistep", "params": map[string]any{"steps": []map[string]any{{"url": "http://h/", "headers": h}}}}
	}
	for _, name := range []string{"X-\u202EKey", "X-Key\u2066", "X-\tKey", "X-Key\x00"} {
		rec := e.Do(auth.RoleOperator, "POST", "/api/v1/probes", step(map[string]string{name: "v"}))
		if rec.Status != 400 || rec.ErrorCode() != "bad_request" {
			t.Errorf("header name %q: status %d, body %s; want 400", name, rec.Status, string(rec.Body))
		}
	}
	// "X-Key" and "X-\u202EKey" would collide if names were cleaned.
	if rec := e.Do(auth.RoleOperator, "POST", "/api/v1/probes", step(map[string]string{"X-Key": "a", "X-\u202EKey": "b"})); rec.Status != 400 {
		t.Errorf("colliding header names: status %d, want 400", rec.Status)
	}
	got := stepsOf(t, e.Do(auth.RoleOperator, "POST", "/api/v1/probes", step(map[string]string{"X-Key": "va\u202Elue"})), 201)
	if got[0].Headers["X-Key"] != "va\u202Elue" {
		t.Errorf("header value = %q, want it kept as given", got[0].Headers["X-Key"])
	}
}
