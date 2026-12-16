package mcpserver_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/hubtest"
	"github.com/tsix2019/omniviewplus/hub/ingest"
	"github.com/tsix2019/omniviewplus/hub/mcpserver"
	"github.com/tsix2019/omniviewplus/hub/store"
)

// rig is a hubtest hub with two devices, some samples and the MCP handler
// behind a real HTTP server.
type rig struct {
	*hubtest.Env
	url     string
	nas, pi int64
	devHash string
	att     []mcpserver.AttentionItem
	attErr  error
	logs    lockedBuffer
}

// lockedBuffer collects the server's log output.
type lockedBuffer struct {
	mu sync.Mutex
	b  strings.Builder
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

func newRig(t *testing.T, enabled bool) *rig {
	t.Helper()
	h := hubtest.New(t)
	ctx := context.Background()
	r := &rig{Env: h}
	mk := func(name, group string) int64 {
		_, hash := ingest.NewToken(ingest.PrefixDevice)
		r.devHash = hash
		id, err := h.Store.CreateDevice(ctx, name, group, hash, "")
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	r.nas = mk("nas", "home")
	r.pi = mk("pi", "lab")

	now := hubtest.StartMS
	pts := []store.SamplePoint{
		{DeviceID: r.nas, Metric: "cpu.usage", TS: now - 1000, Value: 12.5},
		{DeviceID: r.nas, Metric: "mem.usage", TS: now - 1000, Value: 40},
		{DeviceID: r.nas, Metric: "disk.usage", Label: "/", TS: now - 1000, Value: 91},
		{DeviceID: r.nas, Metric: "disk.usage", Label: "/data", TS: now - 1000, Value: 40},
		{DeviceID: r.pi, Metric: "disk.usage", Label: "/", TS: now - 1000, Value: 55},
	}
	// One cpu.usage sample of pi every 9 s over the last hour: 400 points.
	for i := 0; i < 400; i++ {
		pts = append(pts, store.SamplePoint{DeviceID: r.pi, Metric: "cpu.usage", TS: now - 3_600_000 + int64(i)*9000, Value: float64(i % 10)})
	}
	h.Store.AppendSamples(pts)
	if err := h.Store.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	if enabled {
		if err := h.Store.SetSetting(ctx, mcpserver.SettingEnabled, "true"); err != nil {
			t.Fatal(err)
		}
	}
	srv := mcpserver.New(mcpserver.Deps{
		Store:  h.Store,
		Auth:   auth.NewService(h.Store, h.Secret, h.Clock),
		Online: func(id int64) bool { return id == r.nas },
		Attention: func(context.Context) ([]mcpserver.AttentionItem, int64, error) {
			return r.att, hubtest.StartMS, r.attErr
		},
		Clock:     h.Clock,
		PublicURL: "https://mon.example.com",
		Logger:    slog.New(slog.NewTextHandler(&r.logs, nil)),
	})
	hs := httptest.NewServer(srv.Handler())
	t.Cleanup(hs.Close)
	r.url = hs.URL + "/mcp"
	return r
}

type bearer struct{ token string }

func (b bearer) RoundTrip(req *http.Request) (*http.Response, error) {
	req = req.Clone(req.Context())
	req.Header.Set("Authorization", "Bearer "+b.token)
	return http.DefaultTransport.RoundTrip(req)
}

func (r *rig) connect(t *testing.T, token string) *mcp.ClientSession {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)
	client := mcp.NewClient(&mcp.Implementation{Name: "ovp-test", Version: "1.0.0"}, nil)
	cs, err := client.Connect(ctx, &mcp.StreamableClientTransport{
		Endpoint:             r.url,
		HTTPClient:           &http.Client{Transport: bearer{token}},
		MaxRetries:           -1,
		DisableStandaloneSSE: true,
	}, nil)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(func() { cs.Close() })
	return cs
}

// call runs a tool and decodes its JSON text into out (when not an error).
func call(t *testing.T, cs *mcp.ClientSession, name string, args map[string]any, out any) (isError bool, text string) {
	t.Helper()
	if args == nil {
		args = map[string]any{}
	}
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	if len(res.Content) == 0 {
		t.Fatalf("%s: empty content", name)
	}
	tc, ok := res.Content[0].(*mcp.TextContent)
	if !ok {
		t.Fatalf("%s: content is %T", name, res.Content[0])
	}
	if !res.IsError && out != nil {
		if err := json.Unmarshal([]byte(tc.Text), out); err != nil {
			t.Fatalf("%s: decode %s: %v", name, tc.Text, err)
		}
	}
	return res.IsError, tc.Text
}

// post sends a raw initialize request and returns the response.
func (r *rig) post(t *testing.T, token, origin string) (*http.Response, string) {
	t.Helper()
	body := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"curl","version":"1"}}}`
	req, err := http.NewRequest("POST", r.url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	return resp, string(b)
}

func TestDisabledByDefault(t *testing.T) {
	r := newRig(t, false)
	resp, body := r.post(t, r.Token(hubtest.ReadOnly), "")
	if resp.StatusCode != 404 || !strings.Contains(body, `"mcp_disabled"`) {
		t.Fatalf("disabled: %d %s", resp.StatusCode, body)
	}
	if err := r.Store.SetSetting(context.Background(), mcpserver.SettingEnabled, "true"); err != nil {
		t.Fatal(err)
	}
	if resp, body := r.post(t, r.Token(hubtest.ReadOnly), ""); resp.StatusCode != 200 {
		t.Fatalf("after enabling: %d %s", resp.StatusCode, body)
	}
}

func TestAuthentication(t *testing.T) {
	r := newRig(t, true)
	if resp, _ := r.post(t, "", ""); resp.StatusCode != 401 || !strings.HasPrefix(resp.Header.Get("WWW-Authenticate"), "Bearer") {
		t.Fatalf("no token: %d %q", resp.StatusCode, resp.Header.Get("WWW-Authenticate"))
	}
	for _, bad := range []string{"ovp_pat_" + strings.Repeat("x", 43), "ovp_dev_" + strings.Repeat("A", 43), "garbage"} {
		if resp, _ := r.post(t, bad, ""); resp.StatusCode != 401 {
			t.Fatalf("token %q: %d", bad, resp.StatusCode)
		}
	}
	// Read-scope tokens and write-scope tokens of any role are accepted.
	for _, role := range []auth.Role{hubtest.ReadOnly, auth.RoleViewer, auth.RoleAdmin} {
		if resp, body := r.post(t, r.Token(role), ""); resp.StatusCode != 200 {
			t.Fatalf("%s: %d %s", role, resp.StatusCode, body)
		}
	}
	// A user who must change the password first is refused.
	err := r.Store.Write(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec(`UPDATE users SET must_change_password = 1 WHERE username = 'operator'`)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if resp, _ := r.post(t, r.Token(auth.RoleOperator), ""); resp.StatusCode != 401 {
		t.Fatalf("must_change_password: %d", resp.StatusCode)
	}
	// Browsers on other sites are refused; native clients send no Origin.
	if resp, body := r.post(t, r.Token(hubtest.ReadOnly), "https://evil.example"); resp.StatusCode != 403 || !strings.Contains(body, "forbidden_origin") {
		t.Fatalf("foreign origin: %d %s", resp.StatusCode, body)
	}
	if resp, _ := r.post(t, r.Token(hubtest.ReadOnly), "https://mon.example.com"); resp.StatusCode != 200 {
		t.Fatalf("own public origin: %d", resp.StatusCode)
	}
}

func TestToolsAreTheSevenReadOnlyOnes(t *testing.T) {
	r := newRig(t, true)
	cs := r.connect(t, r.Token(hubtest.ReadOnly))
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, tool := range res.Tools {
		names = append(names, tool.Name)
		a := tool.Annotations
		if a == nil || !a.ReadOnlyHint || a.DestructiveHint == nil || *a.DestructiveHint {
			t.Errorf("%s: annotations %+v", tool.Name, a)
		}
	}
	sort.Strings(names)
	want := []string{"get_attention", "get_device", "list_alerts", "list_devices", "list_metrics", "list_probes", "query_metric"}
	if strings.Join(names, ",") != strings.Join(want, ",") {
		t.Fatalf("tools = %v", names)
	}
}

type deviceRow struct {
	ID           int64    `json:"id"`
	Name         string   `json:"name"`
	Group        string   `json:"group"`
	Online       bool     `json:"online"`
	CPU          *float64 `json:"cpu_usage_percent"`
	DiskMax      *float64 `json:"disk_max_usage_percent"`
	DiskMaxMount string   `json:"disk_max_mount"`
}

func TestListDevicesAnswersWhichDiskIsFullest(t *testing.T) {
	r := newRig(t, true)
	cs := r.connect(t, r.Token(hubtest.ReadOnly))
	var out struct {
		Devices []deviceRow `json:"devices"`
		Count   int         `json:"count"`
	}
	if isErr, text := call(t, cs, "list_devices", nil, &out); isErr {
		t.Fatal(text)
	}
	if out.Count != 2 || len(out.Devices) != 2 {
		t.Fatalf("devices = %+v", out)
	}
	nas := out.Devices[0]
	if nas.Name != "nas" || !nas.Online || nas.DiskMax == nil || *nas.DiskMax != 91 || nas.DiskMaxMount != "/" || nas.CPU == nil || *nas.CPU != 12.5 {
		t.Fatalf("nas = %+v", nas)
	}
	if pi := out.Devices[1]; pi.Online || pi.DiskMax == nil || *pi.DiskMax != 55 {
		t.Fatalf("pi = %+v", pi)
	}

	call(t, cs, "list_devices", map[string]any{"status": "online"}, &out)
	if len(out.Devices) != 1 || out.Devices[0].Name != "nas" {
		t.Fatalf("online = %+v", out.Devices)
	}
	call(t, cs, "list_devices", map[string]any{"group": "lab"}, &out)
	if len(out.Devices) != 1 || out.Devices[0].Name != "pi" {
		t.Fatalf("group lab = %+v", out.Devices)
	}
	if isErr, _ := call(t, cs, "list_devices", map[string]any{"status": "sleeping"}, nil); !isErr {
		t.Fatal("an unknown status must be a tool error")
	}
	if isErr, _ := call(t, cs, "list_devices", map[string]any{"bogus": 1}, nil); !isErr {
		t.Fatal("an undeclared argument must be rejected")
	}
}

func TestGetDevice(t *testing.T) {
	r := newRig(t, true)
	ctx := context.Background()
	cs := r.connect(t, r.Token(hubtest.ReadOnly))
	type out struct {
		ID     int64  `json:"id"`
		Name   string `json:"name"`
		Online bool   `json:"online"`
		Latest []struct {
			Metric string  `json:"metric"`
			Label  string  `json:"label"`
			Value  float64 `json:"value"`
			Unit   string  `json:"unit"`
		} `json:"latest"`
		Hardware *struct {
			CPUModel string `json:"cpu_model"`
			Memory   int64  `json:"memory_bytes"`
			NICs     []struct {
				Name string `json:"name"`
			} `json:"nics"`
		} `json:"hardware"`
	}
	var got out
	if isErr, text := call(t, cs, "get_device", map[string]any{"device": "nas"}, &got); isErr {
		t.Fatal(text)
	}
	if got.ID != r.nas || !got.Online || got.Hardware != nil {
		t.Fatalf("get_device = %+v", got)
	}
	found := false
	for _, l := range got.Latest {
		if l.Metric == "disk.usage" && l.Label == "/" && l.Value == 91 && l.Unit == "%" {
			found = true
		}
	}
	if !found {
		t.Fatalf("latest = %+v", got.Latest)
	}

	hw := `{"host":{"os":"linux","virtualization":"kvm"},"cpu":{"model":"Intel N100","cores":4,"threads":4,"mhz":3400},
	        "memory":{"total":16777216000,"swap_total":0},
	        "disks":[{"name":"nvme0n1","model":"X","size":512110190592,"rotational":false,"partitions":[]}],
	        "nics":[{"name":"eth0","mac":"aa:bb:cc:dd:ee:ff","mtu":1500,"speed_mbps":2500,"addrs":["192.168.1.10/24"]}],
	        "board":{"vendor":"ACME","product":"Mini","bios_version":"1.0"}}`
	if err := r.Store.SaveInventory(ctx, r.nas, "hardware", []byte(hw)); err != nil {
		t.Fatal(err)
	}
	_, text := call(t, cs, "get_device", map[string]any{"device": fmt.Sprint(r.nas)}, &got)
	if got.Hardware == nil || got.Hardware.CPUModel != "Intel N100" || got.Hardware.Memory != 16777216000 || len(got.Hardware.NICs) != 1 {
		t.Fatalf("hardware = %s", text)
	}
	for _, secret := range []string{"aa:bb:cc", "192.168.1.10", r.devHash, "fingerprint", "note"} {
		if strings.Contains(text, secret) {
			t.Fatalf("get_device leaks %q: %s", secret, text)
		}
	}

	// A second "nas": the name is now ambiguous and the candidates are listed.
	_, hash := ingest.NewToken(ingest.PrefixDevice)
	dup, err := r.Store.CreateDevice(ctx, "nas", "office", hash, "")
	if err != nil {
		t.Fatal(err)
	}
	isErr, text := call(t, cs, "get_device", map[string]any{"device": "nas"}, nil)
	if !isErr || !strings.Contains(text, fmt.Sprintf("%d (nas, group home)", r.nas)) || !strings.Contains(text, fmt.Sprintf("%d (nas, group office)", dup)) {
		t.Fatalf("ambiguous: %v %s", isErr, text)
	}
	if isErr, _ := call(t, cs, "get_device", map[string]any{"device": "router"}, nil); !isErr {
		t.Fatal("unknown device must be a tool error")
	}
}

func TestQueryMetric(t *testing.T) {
	r := newRig(t, true)
	cs := r.connect(t, r.Token(hubtest.ReadOnly))
	var out struct {
		Device string `json:"device"`
		Label  string `json:"label"`
		Unit   string `json:"unit"`
		Points []struct {
			At  string  `json:"at"`
			Avg float64 `json:"avg"`
			Max float64 `json:"max"`
		} `json:"points"`
		Min *float64 `json:"min"`
		Max *float64 `json:"max"`
		Avg *float64 `json:"avg"`
	}
	if isErr, text := call(t, cs, "query_metric", map[string]any{"device": "pi", "metric": "cpu.usage", "range": "1h"}, &out); isErr {
		t.Fatal(text)
	}
	if out.Device != "pi" || out.Unit != "%" || len(out.Points) == 0 || len(out.Points) > 200 {
		t.Fatalf("points = %d, out = %+v", len(out.Points), out)
	}
	if out.Min == nil || *out.Min != 0 || out.Max == nil || *out.Max != 9 || out.Avg == nil || *out.Avg < 4.4 || *out.Avg > 4.6 {
		t.Fatalf("stats min %v max %v avg %v", out.Min, out.Max, out.Avg)
	}
	if _, err := time.Parse(time.RFC3339, out.Points[0].At); err != nil {
		t.Fatalf("point time %q: %v", out.Points[0].At, err)
	}

	isErr, text := call(t, cs, "query_metric", map[string]any{"device": "nas", "metric": "disk.usage", "range": "1h"}, nil)
	if !isErr || !strings.Contains(text, `"/data"`) {
		t.Fatalf("several labels: %v %s", isErr, text)
	}
	if isErr, text := call(t, cs, "query_metric", map[string]any{"device": "nas", "metric": "disk.usage", "label": "/", "range": "1h"}, &out); isErr || out.Label != "/" {
		t.Fatalf("with label: %v %s", isErr, text)
	}
	if isErr, text := call(t, cs, "query_metric", map[string]any{"device": "nas", "metric": "nope", "range": "1h"}, nil); !isErr || !strings.Contains(text, "list_metrics") {
		t.Fatalf("unknown metric: %v %s", isErr, text)
	}
	if isErr, _ := call(t, cs, "query_metric", map[string]any{"device": "nas", "metric": "cpu.usage", "range": "forever"}, nil); !isErr {
		t.Fatal("bad range must be a tool error")
	}
	if isErr, _ := call(t, cs, "query_metric", map[string]any{"device": "nas", "metric": "cpu.usage"}, nil); !isErr {
		t.Fatal("range is required")
	}
}

func exec(t *testing.T, r *rig, q string, args ...any) {
	t.Helper()
	err := r.Store.Write(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec(q, args...)
		return err
	})
	if err != nil {
		t.Fatalf("%s: %v", q, err)
	}
}

func TestListAlertsAndProbes(t *testing.T) {
	r := newRig(t, true)
	now := hubtest.StartMS
	ins := `INSERT INTO alerts(rule_id, device_id, key, kind, severity, title, detail, value, fired_at, resolved_at, acked_at)
	        VALUES(NULL, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`
	exec(t, r, ins, r.nas, "k1", "metric", "warning", "Disk / on nas at 91%", "disk.usage > 90", 91.0, now-3000, nil, nil)
	exec(t, r, ins, r.pi, "k2", "offline", "critical", "pi is offline", "", nil, now-2000, now-1000, nil)
	exec(t, r, `INSERT INTO probes(device_id, name, kind, target, enabled, last_ok, last_checked_at, created_at, runner)
	            VALUES(NULL, 'site', 'http', 'https://user:secret@example.com/health?token=abc', 1, 0, ?, ?, 'hub')`, now-100, now)
	exec(t, r, `INSERT INTO probes(device_id, name, kind, target, enabled, last_ok, last_checked_at, created_at, runner)
	            VALUES(?, 'db', 'tcp', '127.0.0.1:5432', 1, 1, ?, ?, 'agent')`, r.nas, now-100, now)
	cs := r.connect(t, r.Token(hubtest.ReadOnly))

	type alert struct {
		DeviceName string   `json:"device_name"`
		State      string   `json:"state"`
		Title      string   `json:"title"`
		Value      *float64 `json:"value"`
		FiredAt    string   `json:"fired_at"`
		ResolvedAt string   `json:"resolved_at"`
	}
	var alerts struct {
		Alerts []alert `json:"alerts"`
		Count  int     `json:"count"`
	}
	call(t, cs, "list_alerts", nil, &alerts)
	if alerts.Count != 1 || alerts.Alerts[0].DeviceName != "nas" || alerts.Alerts[0].State != "firing" || alerts.Alerts[0].ResolvedAt != "" {
		t.Fatalf("firing = %+v", alerts)
	}
	call(t, cs, "list_alerts", map[string]any{"state": "all", "device": "pi"}, &alerts)
	if alerts.Count != 1 || alerts.Alerts[0].State != "resolved" || alerts.Alerts[0].ResolvedAt == "" {
		t.Fatalf("pi all = %+v", alerts)
	}
	if isErr, _ := call(t, cs, "list_alerts", map[string]any{"limit": 500}, nil); !isErr {
		t.Fatal("limit over 200 must be a tool error")
	}

	var probes struct {
		Probes []struct {
			DeviceID int64  `json:"device_id"`
			RunBy    string `json:"run_by"`
			Name     string `json:"name"`
			Target   string `json:"target"`
			Status   string `json:"status"`
		} `json:"probes"`
	}
	_, text := call(t, cs, "list_probes", map[string]any{"failing_only": true}, &probes)
	if len(probes.Probes) != 1 || probes.Probes[0].Name != "site" || probes.Probes[0].RunBy != "hub" || probes.Probes[0].Status != "failing" {
		t.Fatalf("failing = %s", text)
	}
	if strings.Contains(text, "secret") || strings.Contains(text, "abc") {
		t.Fatalf("probe target not redacted: %s", text)
	}
	call(t, cs, "list_probes", map[string]any{"device": "nas"}, &probes)
	if len(probes.Probes) != 1 || probes.Probes[0].Status != "ok" || probes.Probes[0].Target != "127.0.0.1:5432" {
		t.Fatalf("nas probes = %+v", probes)
	}
}

func TestGetAttentionAndListMetrics(t *testing.T) {
	r := newRig(t, true)
	nas := r.nas
	r.att = []mcpserver.AttentionItem{{Kind: "disk_full", Severity: "critical", DeviceID: &nas, Title: "nas / 91%", Link: fmt.Sprintf("/devices/%d", nas)}}
	cs := r.connect(t, r.Token(hubtest.ReadOnly))
	var att struct {
		Items []struct {
			Kind string `json:"kind"`
			Link string `json:"link"`
		} `json:"items"`
		Count       int    `json:"count"`
		GeneratedAt string `json:"generated_at"`
	}
	if isErr, text := call(t, cs, "get_attention", nil, &att); isErr {
		t.Fatal(text)
	}
	if att.Count != 1 || att.Items[0].Link != fmt.Sprintf("https://mon.example.com/devices/%d", nas) || att.GeneratedAt == "" {
		t.Fatalf("attention = %+v", att)
	}

	var metrics struct {
		Metrics []struct {
			Metric string   `json:"metric"`
			Unit   string   `json:"unit"`
			Labels []string `json:"labels"`
		} `json:"metrics"`
	}
	call(t, cs, "list_metrics", map[string]any{"device": "nas"}, &metrics)
	var disk []string
	for _, m := range metrics.Metrics {
		if m.Metric == "disk.usage" {
			disk = m.Labels
		}
	}
	if strings.Join(disk, ",") != "/,/data" {
		t.Fatalf("metrics = %+v", metrics)
	}
}

func TestRateLimitPerToken(t *testing.T) {
	r := newRig(t, true)
	cs := r.connect(t, r.Token(hubtest.ReadOnly))
	args := map[string]any{"device": "nas"}
	for i := 0; i < mcpserver.CallsPerMinute; i++ {
		if isErr, text := call(t, cs, "list_metrics", args, nil); isErr {
			t.Fatalf("call %d: %s", i, text)
		}
	}
	isErr, text := call(t, cs, "list_metrics", args, nil)
	if !isErr || !strings.Contains(text, "rate limit") {
		t.Fatalf("call 61: %v %s", isErr, text)
	}
	// Another token has its own budget.
	other := r.connect(t, r.Token(auth.RoleViewer))
	if isErr, text := call(t, other, "list_metrics", args, nil); isErr {
		t.Fatalf("other token: %s", text)
	}
	r.Clock.Advance(61 * time.Second)
	if isErr, text := call(t, cs, "list_metrics", args, nil); isErr {
		t.Fatalf("after a minute: %s", text)
	}
	// Rejected calls are not audited: 60 + 1 + 1 rows.
	var n int
	if err := r.Store.Reader().QueryRow(`SELECT count(*) FROM audit_log WHERE action = 'mcp.call'`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != mcpserver.CallsPerMinute+2 {
		t.Fatalf("audit rows = %d", n)
	}
}

func TestAuditRecordsToolAndParams(t *testing.T) {
	r := newRig(t, true)
	cs := r.connect(t, r.Token(hubtest.ReadOnly))
	call(t, cs, "list_alerts", map[string]any{"state": "all", "limit": 5}, nil)
	var username, target, detail string
	var userID int64
	err := r.Store.Reader().QueryRow(
		`SELECT user_id, username, target, detail FROM audit_log WHERE action = 'mcp.call' ORDER BY id DESC LIMIT 1`).Scan(&userID, &username, &target, &detail)
	if err != nil {
		t.Fatal(err)
	}
	if userID != r.UserID(auth.RoleAdmin) || username != "admin" || target != "mcp:list_alerts" {
		t.Fatalf("audit = %d %q %q", userID, username, target)
	}
	if detail != `{"params":{"state":"all","limit":5},"tool":"list_alerts"}` {
		t.Fatalf("detail = %s", detail)
	}
}

func TestNoSecretsInAnyOutput(t *testing.T) {
	r := newRig(t, true)
	tok := r.Token(hubtest.ReadOnly)
	cs := r.connect(t, tok)
	var all strings.Builder
	for _, c := range []struct {
		name string
		args map[string]any
	}{
		{"list_devices", nil}, {"get_device", map[string]any{"device": "nas"}},
		{"query_metric", map[string]any{"device": "pi", "metric": "cpu.usage", "range": "1h"}},
		{"list_alerts", map[string]any{"state": "all"}}, {"list_probes", nil},
		{"get_attention", nil}, {"list_metrics", map[string]any{"device": "nas"}},
	} {
		_, text := call(t, cs, c.name, c.args, nil)
		all.WriteString(text)
	}
	for _, secret := range []string{tok, ingest.HashToken(tok), "ovp_pat_", "ovp_dev_", r.devHash, "password", "totp"} {
		if strings.Contains(all.String(), secret) {
			t.Fatalf("output contains %q", secret)
		}
	}
}

func TestInMemorySchemasAndNoCredentials(t *testing.T) {
	h := hubtest.New(t)
	srv := mcpserver.New(mcpserver.Deps{Store: h.Store, Auth: auth.NewService(h.Store, h.Secret, h.Clock), Clock: h.Clock})
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	clientT, serverT := mcp.NewInMemoryTransports()
	ss, err := srv.MCP().Connect(ctx, serverT, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer ss.Close()
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "ovp-test", Version: "1.0.0"}, nil).Connect(ctx, clientT, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()

	res, err := cs.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	required := map[string][]string{}
	for _, tool := range res.Tools {
		raw, _ := json.Marshal(tool.InputSchema)
		var sch struct {
			Type     string   `json:"type"`
			Required []string `json:"required"`
		}
		if err := json.Unmarshal(raw, &sch); err != nil || sch.Type != "object" {
			t.Fatalf("%s input schema %s", tool.Name, raw)
		}
		sort.Strings(sch.Required)
		required[tool.Name] = sch.Required
	}
	want := map[string]string{
		"list_devices": "", "get_device": "device", "query_metric": "device,metric,range", "list_alerts": "",
		"list_probes": "", "get_attention": "", "list_metrics": "device",
	}
	for name, req := range want {
		if got := strings.Join(required[name], ","); got != req {
			t.Errorf("%s required = %q, want %q", name, got, req)
		}
	}

	// Without the HTTP layer there is no API token: tools refuse to run.
	out, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: "list_devices", Arguments: map[string]any{}})
	if err != nil {
		t.Fatal(err)
	}
	if !out.IsError || !strings.Contains(out.Content[0].(*mcp.TextContent).Text, "not authenticated") {
		t.Fatalf("unauthenticated call: %+v", out)
	}
}

// TestOnlyPersonalAPITokens: AuthenticateToken also resolves the token of a
// paired phone, but MCP accepts personal API tokens only (preflight A13,
// B11). Widget tokens are refused as well.
func TestOnlyPersonalAPITokens(t *testing.T) {
	r := newRig(t, true)
	ctx := context.Background()
	svc := auth.NewService(r.Store, r.Secret, r.Clock)
	toks, err := svc.IssueMobile(ctx, r.UserID(auth.RoleAdmin), "phone", "ios", "1.0.0")
	if err != nil {
		t.Fatal(err)
	}
	// The phone token is valid elsewhere: the refusal below is MCP's own.
	if _, err := svc.AuthenticateToken(ctx, toks.Token); err != nil {
		t.Fatalf("phone token: %v", err)
	}
	for _, tok := range []string{toks.Token, toks.WidgetToken} {
		resp, body := r.post(t, tok, "")
		if resp.StatusCode != 401 || !strings.Contains(resp.Header.Get("WWW-Authenticate"), `error="invalid_token"`) {
			t.Fatalf("%s…: %d %q %s", tok[:8], resp.StatusCode, resp.Header.Get("WWW-Authenticate"), body)
		}
	}
}

// TestAuditParamsAreCapped: long arguments are stored cut, as a string,
// with "truncated": true (preflight C5).
func TestAuditParamsAreCapped(t *testing.T) {
	r := newRig(t, true)
	cs := r.connect(t, r.Token(hubtest.ReadOnly))
	long := strings.Repeat("n", 5000)
	isErr, text := call(t, cs, "get_device", map[string]any{"device": long}, nil)
	if !isErr || strings.Count(text, "n") > 1100 {
		t.Fatalf("unknown long device: %v, %d bytes", isErr, len(text))
	}
	var detail string
	err := r.Store.Reader().QueryRow(
		`SELECT detail FROM audit_log WHERE action = 'mcp.call' ORDER BY id DESC LIMIT 1`).Scan(&detail)
	if err != nil {
		t.Fatal(err)
	}
	var d struct {
		Tool      string `json:"tool"`
		Params    string `json:"params"`
		Truncated bool   `json:"truncated"`
	}
	if err := json.Unmarshal([]byte(detail), &d); err != nil {
		t.Fatalf("detail %s: %v", detail[:80], err)
	}
	if d.Tool != "get_device" || !d.Truncated || len(d.Params) > 1024 || !strings.HasPrefix(d.Params, `{"device":"nnn`) {
		t.Fatalf("detail = %+v (%d bytes)", d.Tool, len(detail))
	}
}

// TestOutputsAreCleaned: names, titles and details from the store reach the
// client without control or bidi characters (D2).
func TestOutputsAreCleaned(t *testing.T) {
	r := newRig(t, true)
	exec(t, r, `UPDATE devices SET name = ?, hostname = ?, kernel = ? WHERE id = ?`, "na\u202es\x07", "host\tname\u2066", "6.1\x1b[0m", r.pi)
	exec(t, r, `INSERT INTO alerts(rule_id, device_id, key, kind, severity, title, detail, value, fired_at, resolved_at, acked_at)
	            VALUES(NULL, ?, 'k', 'metric', 'warning', ?, ?, NULL, ?, NULL, NULL)`, r.pi, "disk\u202e full\r\nnow", "line\x07 one\nline\ttwo", hubtest.StartMS)
	exec(t, r, `INSERT INTO probes(device_id, name, kind, target, enabled, last_ok, last_checked_at, created_at, runner)
	            VALUES(?, ?, 'http', ?, 1, 0, ?, ?, 'agent')`, r.pi, "we\u2066b", "https://u:"+strings.Repeat("p", 1100)+"@example.com/x", hubtest.StartMS, hubtest.StartMS)
	cs := r.connect(t, r.Token(hubtest.ReadOnly))
	var all strings.Builder
	for _, c := range []struct {
		name string
		args map[string]any
	}{
		{"list_devices", nil}, {"get_device", map[string]any{"device": fmt.Sprint(r.pi)}},
		{"list_alerts", nil}, {"list_probes", nil}, {"list_metrics", map[string]any{"device": fmt.Sprint(r.pi)}},
	} {
		isErr, text := call(t, cs, c.name, c.args, nil)
		if isErr {
			t.Fatalf("%s: %s", c.name, text)
		}
		all.WriteString(text)
	}
	out := all.String()
	// The JSON text escapes control characters as \u00XX; bidi characters
	// may appear raw or escaped.
	for _, bad := range []string{"\u202e", "\u2066", `\u202e`, `\u2066`, `\u0007`, `\u001b`, `\t`, `\r`, "ppp"} {
		if strings.Contains(out, bad) {
			t.Fatalf("output contains %q: %s", bad, out)
		}
	}
	for _, want := range []string{`"nas"`, `"host name"`, `"disk full now"`, `"line one\nline two"`, `"web"`, `"https://example.com/x"`} {
		if !strings.Contains(out, want) {
			t.Fatalf("output lacks %s: %s", want, out)
		}
	}
}

// TestListProbesReportsTruncation: list_probes returns at most 500 probes
// and says when it cut the list.
func TestListProbesReportsTruncation(t *testing.T) {
	r := newRig(t, true)
	err := r.Store.Write(context.Background(), func(tx *sql.Tx) error {
		for i := 0; i < 501; i++ {
			_, err := tx.Exec(`INSERT INTO probes(device_id, name, kind, target, enabled, last_ok, last_checked_at, created_at, runner)
			                   VALUES(NULL, ?, 'tcp', 'db.local:5432', 1, 1, ?, ?, 'hub')`, fmt.Sprintf("p%03d", i), hubtest.StartMS, hubtest.StartMS)
			if err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	cs := r.connect(t, r.Token(hubtest.ReadOnly))
	var out struct {
		Probes    []json.RawMessage `json:"probes"`
		Count     int               `json:"count"`
		Truncated bool              `json:"truncated"`
	}
	if isErr, text := call(t, cs, "list_probes", nil, &out); isErr || !out.Truncated || out.Count != 500 || len(out.Probes) != 500 {
		t.Fatalf("list_probes: %v count %d truncated %v %.200s", isErr, out.Count, out.Truncated, text)
	}
	if isErr, text := call(t, cs, "list_probes", map[string]any{"device": "nas"}, &out); isErr || out.Truncated || out.Count != 0 {
		t.Fatalf("list_probes nas: %v %s", isErr, text)
	}
}

// TestListMetricsIsCapped: list_metrics lists at most 300 series, like
// get_device's latest values.
func TestListMetricsIsCapped(t *testing.T) {
	r := newRig(t, true)
	var pts []store.SamplePoint
	for i := 0; i < 310; i++ {
		pts = append(pts, store.SamplePoint{DeviceID: r.pi, Metric: "container.cpu", Label: fmt.Sprintf("c%03d", i), TS: hubtest.StartMS - 1000, Value: 1})
	}
	r.Store.AppendSamples(pts)
	if err := r.Store.Flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	cs := r.connect(t, r.Token(hubtest.ReadOnly))
	var out struct {
		Metrics []struct {
			Labels []string `json:"labels"`
		} `json:"metrics"`
		Truncated bool `json:"truncated"`
	}
	if isErr, text := call(t, cs, "list_metrics", map[string]any{"device": "pi"}, &out); isErr {
		t.Fatal(text)
	}
	n := 0
	for _, m := range out.Metrics {
		n += len(m.Labels)
	}
	if n != 300 || !out.Truncated {
		t.Fatalf("series = %d, truncated = %v", n, out.Truncated)
	}
	if call(t, cs, "list_metrics", map[string]any{"device": "nas"}, &out); out.Truncated {
		t.Fatal("nas has few series")
	}
}

// TestAlertAndAttentionURLsAreRedacted: probe alerts quote the probe target
// in their detail (hub/alert probeDetail) and the needs-attention list
// copies it; both lose user info and query like list_probes' targets.
func TestAlertAndAttentionURLsAreRedacted(t *testing.T) {
	r := newRig(t, true)
	const detail = "http probe https://u:p@example.com/h?token=abc failed 3 times in a row"
	const title = "site down: https://u:p@example.com/h?token=abc"
	exec(t, r, `INSERT INTO alerts(rule_id, device_id, key, kind, severity, title, detail, value, fired_at, resolved_at, acked_at)
	            VALUES(NULL, NULL, 'k', 'probe', 'critical', ?, ?, NULL, ?, NULL, NULL)`, title, detail, hubtest.StartMS)
	r.att = []mcpserver.AttentionItem{{Kind: "alert", Severity: "critical", Title: title, Detail: detail, Link: "/alerts"}}
	cs := r.connect(t, r.Token(hubtest.ReadOnly))
	for _, c := range []struct {
		name string
		args map[string]any
	}{{"list_alerts", map[string]any{"state": "all"}}, {"get_attention", nil}} {
		isErr, text := call(t, cs, c.name, c.args, nil)
		if isErr {
			t.Fatalf("%s: %s", c.name, text)
		}
		if strings.Contains(text, "p@") || strings.Contains(text, "token") || strings.Contains(text, "abc") {
			t.Fatalf("%s leaks the probe URL: %s", c.name, text)
		}
		if !strings.Contains(text, "http probe https://example.com/h?… failed 3 times in a row") ||
			!strings.Contains(text, "site down: https://example.com/h?…") {
			t.Fatalf("%s: %s", c.name, text)
		}
	}
}

// TestNonPostAndBadRequests: the stateless transport only takes POST, and
// unauthenticated requests never reach it.
func TestNonPostAndBadRequests(t *testing.T) {
	r := newRig(t, true)
	req, _ := http.NewRequest("GET", r.url, nil)
	req.Header.Set("Authorization", "Bearer "+r.Token(hubtest.ReadOnly))
	req.Header.Set("Accept", "text/event-stream")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("GET = %d", resp.StatusCode)
	}
	req, _ = http.NewRequest("GET", r.url, nil)
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 401 {
		t.Fatalf("GET without a token = %d", resp.StatusCode)
	}

	raw := func(token, body string) (int, string) {
		t.Helper()
		req, _ := http.NewRequest("POST", r.url, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		return resp.StatusCode, string(b)
	}
	tok := r.Token(hubtest.ReadOnly)
	// JSON-RPC batches are refused even without an Mcp-Protocol-Version
	// header, where the SDK would take them: only tool calls count against
	// the call budget.
	batch := " \n\t" + `[{"jsonrpc":"2.0","id":1,"method":"tools/list"},{"jsonrpc":"2.0","id":2,"method":"tools/list"}]`
	for _, token := range []string{tok, ""} {
		if code, body := raw(token, batch); code != 400 || !strings.Contains(body, "batches") {
			t.Fatalf("batch (token %v) = %d %s", token != "", code, body)
		}
	}
	// A single request still works after the batch check has read ahead.
	if code, body := raw(tok, "\n "+`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`); code != 200 || !strings.Contains(body, "list_devices") {
		t.Fatalf("tools/list = %d %.200s", code, body)
	}
	// Bodies over 256 KiB get 413, from the SDK or from the batch check.
	big := `{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{"x":"` + strings.Repeat("a", 300<<10) + `"}}`
	if code, body := raw(tok, big); code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized request = %d %.200s", code, body)
	}
	if code, body := raw(tok, strings.Repeat(" ", 300<<10)+"[]"); code != http.StatusRequestEntityTooLarge || !strings.Contains(body, "too_large") {
		t.Fatalf("oversized white space = %d %.200s", code, body)
	}
}

// TestInternalErrorsAreNotShown: a failure inside a tool reaches the client
// as "internal error", without its details.
func TestInternalErrorsAreNotShown(t *testing.T) {
	r := newRig(t, true)
	r.attErr = errors.New("sqlite: database disk image is malformed at /var/lib/ovp/ovp.db")
	cs := r.connect(t, r.Token(hubtest.ReadOnly))
	isErr, text := call(t, cs, "get_attention", nil, nil)
	if !isErr || text != "internal error" {
		t.Fatalf("get_attention = %v %q", isErr, text)
	}
	if logs := r.logs.String(); !strings.Contains(logs, "malformed") || !strings.Contains(logs, "tool=get_attention") {
		t.Fatalf("the details belong in the server log: %s", logs)
	}
	// The SDK's per-request session bookkeeping (info) is not logged.
	if logs := r.logs.String(); strings.Contains(logs, "level=INFO") {
		t.Fatalf("info records: %s", logs)
	}
}

// The tool list never changes, so tools are not advertised as listChanged.
// A subscriptions/listen request (protocol 2026-07-28) then agrees to no
// notifications and ends at once instead of holding an event stream open
// for as long as the client likes; the same request under an older protocol
// version ends at once too.
func TestNoListChangedAndListenEndsAtOnce(t *testing.T) {
	r := newRig(t, true)
	if _, body := r.post(t, r.Token(hubtest.ReadOnly), ""); !strings.Contains(body, `"tools":{}`) || strings.Contains(body, "listChanged") {
		t.Fatalf("initialize advertises %s; want \"tools\":{} without listChanged", body)
	}

	c := &http.Client{Timeout: 10 * time.Second} // a listen that stays open fails here
	listen := func(version string) (int, string) {
		t.Helper()
		meta := `"_meta":{"io.modelcontextprotocol/protocolVersion":"` + version + `",` +
			`"io.modelcontextprotocol/clientInfo":{"name":"test","version":"1"},` +
			`"io.modelcontextprotocol/clientCapabilities":{}},`
		if version < "2026-07-28" {
			meta = ""
		}
		body := `{"jsonrpc":"2.0","id":7,"method":"subscriptions/listen","params":{` + meta +
			`"notifications":{"toolsListChanged":true}}}`
		req, _ := http.NewRequest("POST", r.url, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		req.Header.Set("Authorization", "Bearer "+r.Token(hubtest.ReadOnly))
		req.Header.Set("Mcp-Protocol-Version", version)
		req.Header.Set("Mcp-Method", "subscriptions/listen")
		resp, err := c.Do(req)
		if err != nil {
			t.Fatalf("listen (%s): %v", version, err)
		}
		defer resp.Body.Close()
		b, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatalf("listen (%s) did not end: %v", version, err)
		}
		return resp.StatusCode, string(b)
	}

	code, body := listen("2026-07-28")
	if code != 200 || !strings.Contains(body, "notifications/subscriptions/acknowledged") ||
		strings.Contains(body, `"toolsListChanged":true`) || !strings.Contains(body, `"id":7`) {
		t.Fatalf("listen (2026-07-28) = %d %s; want an acknowledgement of no notifications and the result", code, body)
	}
	listen("2025-06-18") // whatever the answer, it must end
}
