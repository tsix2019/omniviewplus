package alert

import (
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/store"
)

type errorBody struct {
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func TestRulesAPI(t *testing.T) {
	e := newAPIEnv(t)
	dev := e.device("web-1", "edge")

	list := into[listJSON[ruleJSON]](t, e.call(auth.RoleViewer, "GET", "/api/v1/rules", nil), 200)
	if list.Items == nil || len(list.Items) != 0 || list.NextCursor != nil {
		t.Fatalf("empty list must be {items: [], next_cursor: null}: %+v", list)
	}

	// Minimal body: defaults are filled in.
	created := into[ruleJSON](t, e.call(auth.RoleOperator, "POST", "/api/v1/rules", map[string]any{
		"name": " High CPU usage ", "scope_type": "global", "kind": "metric", "metric": "cpu.usage", "threshold": 90,
		"recover_threshold": 80, "duration_sec": 300,
	}), 201)
	if created.ID == 0 || created.Name != "High CPU usage" || created.Op != ">" || created.Severity != "warning" ||
		created.RepeatSec != 1800 || !created.Enabled || created.Label != "" || created.ChannelIDs == nil ||
		created.RecoverThreshold == nil || *created.RecoverThreshold != 80 || created.CreatedAt != e.clk.Now().UnixMilli() {
		t.Fatalf("unexpected created rule: %+v", created)
	}

	// A second rule with the same scope, kind and metric is fine: both apply.
	second := into[ruleJSON](t, e.call(auth.RoleOperator, "POST", "/api/v1/rules", map[string]any{
		"name": "Critical CPU usage", "scope_type": "global", "kind": "metric", "metric": "cpu.usage", "threshold": 95, "severity": "critical"}), 201)
	if second.ID == created.ID || second.Severity != "critical" {
		t.Fatalf("unexpected second rule: %+v", second)
	}
	// So is the same metric at device scope, which overrides both on that device.
	override := into[ruleJSON](t, e.call(auth.RoleOperator, "POST", "/api/v1/rules", map[string]any{
		"name": "CPU on web-1", "scope_type": "device", "scope_value": fmt.Sprint(dev), "kind": "metric", "metric": "cpu.usage",
		"threshold": 98, "enabled": false, "repeat_sec": 0, "severity": "critical"}), 201)
	if override.Enabled || override.RepeatSec != 0 || override.Severity != "critical" || override.ScopeValue != fmt.Sprint(dev) {
		t.Fatalf("explicit values not honoured: %+v", override)
	}
	// Offline and probe rules ignore the metric-only fields.
	offline := into[ruleJSON](t, e.call(auth.RoleOperator, "POST", "/api/v1/rules", map[string]any{
		"name": "Edge offline", "scope_type": "group", "scope_value": "edge", "kind": "offline", "threshold": 120,
		"metric": "cpu.usage", "label": "x", "op": "<", "recover_threshold": 5}), 201)
	if offline.Metric != "" || offline.Label != "*" || offline.Op != ">" || offline.RecoverThreshold != nil {
		t.Fatalf("offline rule kept metric-only fields: %+v", offline)
	}

	e.clk.Advance(time.Minute)
	updated := into[ruleJSON](t, e.call(auth.RoleOperator, "PUT", fmt.Sprintf("/api/v1/rules/%d", created.ID), map[string]any{
		"name": "High CPU usage", "scope_type": "global", "kind": "metric", "metric": "cpu.usage", "threshold": 95, "op": ">"}), 200)
	if updated.ID != created.ID || updated.Threshold != 95 || updated.RecoverThreshold != nil || updated.DurationSec != 0 || updated.CreatedAt != created.CreatedAt {
		t.Fatalf("unexpected updated rule: %+v", updated)
	}
	into[errorBody](t, e.call(auth.RoleOperator, "PUT", "/api/v1/rules/9999", map[string]any{
		"name": "x", "scope_type": "global", "kind": "offline", "threshold": 90}), 404)

	list = into[listJSON[ruleJSON]](t, e.call(auth.RoleViewer, "GET", "/api/v1/rules", nil), 200)
	if len(list.Items) != 4 || list.Items[0].ID != created.ID || list.Items[0].Threshold != 95 {
		t.Fatalf("list: %+v", list.Items)
	}

	if rec := e.call(auth.RoleOperator, "DELETE", fmt.Sprintf("/api/v1/rules/%d", created.ID), nil); rec.Status != 204 || len(rec.Body) != 0 {
		t.Fatalf("delete: %d %q", rec.Status, string(rec.Body))
	}
	into[errorBody](t, e.call(auth.RoleOperator, "DELETE", fmt.Sprintf("/api/v1/rules/%d", created.ID), nil), 404)
	into[errorBody](t, e.call(auth.RoleOperator, "DELETE", "/api/v1/rules/abc", nil), 404)

	for _, action := range []string{"rule.create", "rule.update", "rule.delete"} {
		if e.auditCount(action) == 0 {
			t.Errorf("no audit entry for %s", action)
		}
	}
}

func TestRuleValidation(t *testing.T) {
	e := newAPIEnv(t)
	base := func(over map[string]any) map[string]any {
		m := map[string]any{"name": "r", "scope_type": "global", "kind": "metric", "metric": "cpu.usage", "threshold": 90}
		for k, v := range over {
			if v == nil {
				delete(m, k)
			} else {
				m[k] = v
			}
		}
		return m
	}
	cases := map[string]any{
		"empty name":                     base(map[string]any{"name": "  "}),
		"unknown scope type":             base(map[string]any{"scope_type": "tenant"}),
		"global with a scope value":      base(map[string]any{"scope_value": "edge"}),
		"group without a scope value":    base(map[string]any{"scope_type": "group"}),
		"device that does not exist":     base(map[string]any{"scope_type": "device", "scope_value": "999"}),
		"device id not a number":         base(map[string]any{"scope_type": "device", "scope_value": "web-1"}),
		"unknown kind":                   base(map[string]any{"kind": "heartbeat"}),
		"invalid metric name":            base(map[string]any{"metric": "CPU Usage"}),
		"metric rule without a metric":   base(map[string]any{"metric": nil}),
		"unknown operator":               base(map[string]any{"op": ">="}),
		"recover above a > threshold":    base(map[string]any{"recover_threshold": 95}),
		"recover below a < threshold":    base(map[string]any{"op": "<", "recover_threshold": 50}),
		"negative duration":              base(map[string]any{"duration_sec": -1}),
		"repeat too long":                base(map[string]any{"repeat_sec": 700000}),
		"unknown severity":               base(map[string]any{"severity": "fatal"}),
		"unknown channel":                base(map[string]any{"channel_ids": []int64{42}}),
		"offline threshold below 1":      base(map[string]any{"kind": "offline", "metric": nil, "threshold": 0}),
		"probe threshold not an integer": base(map[string]any{"kind": "probe", "metric": nil, "threshold": 2.5}),
		"probe threshold too large":      base(map[string]any{"kind": "probe", "metric": nil, "threshold": 101}),
		"unknown field":                  base(map[string]any{"colour": "red"}),
		"metric threshold missing":       base(map[string]any{"threshold": nil}),
		"offline threshold missing":      base(map[string]any{"kind": "offline", "metric": nil, "threshold": nil}),
		"probe threshold missing":        base(map[string]any{"kind": "probe", "metric": nil, "threshold": nil}),
		"not JSON":                       "{",
	}
	for name, body := range cases {
		rec := e.call(auth.RoleOperator, "POST", "/api/v1/rules", body)
		if rec.Status != http.StatusBadRequest {
			t.Errorf("%s: status %d, want 400; body: %s", name, rec.Status, string(rec.Body))
		}
	}
	if rules, _ := e.st.ListAlertRules(t.Context()); len(rules) != 0 {
		t.Fatalf("%d rules were created by invalid requests", len(rules))
	}
}

func TestAlertsAPI(t *testing.T) {
	e := newAPIEnv(t)
	d1, d2 := e.device("web-1", ""), e.device("web-2", "")
	e.rule(store.AlertRule{Name: "High CPU usage", Kind: "metric", Metric: "cpu.usage", Label: "", Threshold: 90, RepeatSec: 1800})
	e.sample(d1, "cpu.usage", "", 95)
	e.sample(d2, "cpu.usage", "", 96)
	e.tick()
	e.clk.Advance(10 * time.Second)
	e.sample(d1, "cpu.usage", "", 95)
	e.sample(d2, "cpu.usage", "", 10)
	e.tick() // web-2 resolved, web-1 still firing
	e.out.take()

	all := into[listJSON[alertJSON]](t, e.call(auth.RoleViewer, "GET", "/api/v1/alerts", nil), 200)
	if len(all.Items) != 2 || all.NextCursor != nil || all.Items[0].DeviceName != "web-2" || all.Items[0].ResolvedAt == nil ||
		all.Items[1].DeviceName != "web-1" || all.Items[1].ResolvedAt != nil || all.Items[1].Value == nil || *all.Items[1].Value != 95 {
		t.Fatalf("all: %+v", all)
	}
	firing := into[listJSON[alertJSON]](t, e.call(auth.RoleViewer, "GET", "/api/v1/alerts?state=firing", nil), 200)
	if len(firing.Items) != 1 || firing.Items[0].DeviceID != d1 {
		t.Fatalf("firing: %+v", firing.Items)
	}
	resolved := into[listJSON[alertJSON]](t, e.call(auth.RoleViewer, "GET", "/api/v1/alerts?state=resolved", nil), 200)
	if len(resolved.Items) != 1 || resolved.Items[0].DeviceID != d2 {
		t.Fatalf("resolved: %+v", resolved.Items)
	}
	byDevice := into[listJSON[alertJSON]](t, e.call(auth.RoleViewer, "GET", fmt.Sprintf("/api/v1/alerts?state=all&device=%d", d2), nil), 200)
	if len(byDevice.Items) != 1 || byDevice.Items[0].DeviceID != d2 {
		t.Fatalf("device filter: %+v", byDevice.Items)
	}

	page1 := into[listJSON[alertJSON]](t, e.call(auth.RoleViewer, "GET", "/api/v1/alerts?limit=1", nil), 200)
	if len(page1.Items) != 1 || page1.NextCursor == nil || *page1.NextCursor == "" {
		t.Fatalf("page 1: %+v", page1)
	}
	page2 := into[listJSON[alertJSON]](t, e.call(auth.RoleViewer, "GET", "/api/v1/alerts?limit=1&cursor="+*page1.NextCursor, nil), 200)
	if len(page2.Items) != 1 || page2.Items[0].ID == page1.Items[0].ID || page2.NextCursor != nil {
		t.Fatalf("page 2: %+v", page2)
	}

	for _, bad := range []string{"?state=open", "?device=x", "?limit=0", "?cursor=x"} {
		if rec := e.call(auth.RoleViewer, "GET", "/api/v1/alerts"+bad, nil); rec.Status != 400 {
			t.Errorf("%s: status %d, want 400", bad, rec.Status)
		}
	}

	// Acknowledge the firing alert.
	id := firing.Items[0].ID
	acked := into[alertJSON](t, e.call(auth.RoleOperator, "POST", fmt.Sprintf("/api/v1/alerts/%d/ack", id), nil), 200)
	if acked.ID != id || acked.AckedBy != "operator" || acked.AckedAt == nil || *acked.AckedAt != e.clk.Now().UnixMilli() {
		t.Fatalf("acked: %+v", acked)
	}
	into[errorBody](t, e.call(auth.RoleOperator, "POST", "/api/v1/alerts/9999/ack", nil), 404)
	if e.auditCount("alert.ack") == 0 {
		t.Error("no audit entry for alert.ack")
	}

	// An acknowledged alert is not repeated, but its recovery is still announced.
	e.clk.Advance(1800 * time.Second)
	e.sample(d1, "cpu.usage", "", 95)
	e.tick()
	if sent := e.out.take(); len(sent) != 0 {
		t.Fatalf("acknowledged alert was repeated: %+v", sent)
	}
	e.clk.Advance(10 * time.Second)
	e.sample(d1, "cpu.usage", "", 10)
	e.tick()
	if got := eventsOf(e.out.take()); len(got) != 1 || got[0] != "resolved" {
		t.Fatalf("sent %v, want [resolved]", got)
	}
}

func TestRuleInputNormalisation(t *testing.T) {
	e := newAPIEnv(t)
	dev := e.device("web-1", "edge")
	ch, err := e.st.CreateChannel(t.Context(), &store.Channel{Name: "ops", Type: "webhook", ConfigEnc: []byte("sealed"), Enabled: true, MinSeverity: "info"})
	if err != nil {
		t.Fatal(err)
	}

	group := into[ruleJSON](t, e.call(auth.RoleOperator, "POST", "/api/v1/rules", map[string]any{
		"name": "Edge offline", "scope_type": "group", "scope_value": " edge ", "kind": "offline", "threshold": 120}), 201)
	if group.ScopeValue != "edge" {
		t.Errorf("group scope_value %q, want %q", group.ScopeValue, "edge")
	}
	device := into[ruleJSON](t, e.call(auth.RoleOperator, "POST", "/api/v1/rules", map[string]any{
		"name": "Web offline", "scope_type": "device", "scope_value": fmt.Sprintf("0%d", dev), "kind": "offline", "threshold": 120}), 201)
	if device.ScopeValue != fmt.Sprint(dev) {
		t.Errorf("device scope_value %q, want %q", device.ScopeValue, fmt.Sprint(dev))
	}
	withChannels := into[ruleJSON](t, e.call(auth.RoleOperator, "POST", "/api/v1/rules", map[string]any{
		"name": "CPU", "scope_type": "global", "kind": "metric", "metric": "cpu.usage", "threshold": 90,
		"channel_ids": []int64{ch, ch}}), 201)
	if len(withChannels.ChannelIDs) != 1 || withChannels.ChannelIDs[0] != ch {
		t.Errorf("channel_ids %v, want [%d]", withChannels.ChannelIDs, ch)
	}
	stored, err := e.st.GetAlertRule(t.Context(), withChannels.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(stored.ChannelIDs) != 1 || stored.ChannelIDs[0] != ch {
		t.Errorf("stored channel_ids %v, want [%d]", stored.ChannelIDs, ch)
	}

	// A rejected replacement leaves the rule as it was.
	path := fmt.Sprintf("/api/v1/rules/%d", withChannels.ID)
	for name, body := range map[string]any{
		"invalid op":        map[string]any{"name": "CPU", "scope_type": "global", "kind": "metric", "metric": "cpu.usage", "threshold": 50, "op": ">="},
		"missing threshold": map[string]any{"name": "CPU", "scope_type": "global", "kind": "metric", "metric": "cpu.usage"},
		"not JSON":          "{",
	} {
		into[errorBody](t, e.call(auth.RoleOperator, "PUT", path, body), 400)
		after, err := e.st.GetAlertRule(t.Context(), withChannels.ID)
		if err != nil {
			t.Fatal(err)
		}
		if after.Threshold != 90 || after.Op != ">" || len(after.ChannelIDs) != 1 {
			t.Errorf("%s: rule changed by a rejected PUT: %+v", name, after)
		}
	}
	if n := e.auditCount("rule.update"); n != 0 {
		t.Errorf("%d rule.update audit entries for rejected PUTs", n)
	}

	// The deleted rule's name is kept in the audit log.
	if rec := e.call(auth.RoleOperator, "DELETE", path, nil); rec.Status != 204 {
		t.Fatalf("delete: %d %s", rec.Status, rec.Body)
	}
	var detail string
	if err := e.st.Reader().QueryRow(`SELECT detail FROM audit_log WHERE action='rule.delete'`).Scan(&detail); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(detail, `"name":"CPU"`) {
		t.Errorf("rule.delete detail %q does not name the rule", detail)
	}
}

func TestAlertsAPILimitAndReack(t *testing.T) {
	e := newAPIEnv(t)
	dev := e.device("web-1", "")
	// 205 resolved alerts in one statement.
	e.exec(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i < 205)
		INSERT INTO alerts(device_id,"key",kind,severity,title,detail,fired_at,resolved_at)
		SELECT ?, 'offline:dev:' || i, 'offline', 'warning', 't', 'd', 1, 2 FROM n`, dev)

	// Like every list endpoint (hub/api pageParams): over the maximum is a
	// 400, not a silent clamp.
	if rec := e.call(auth.RoleViewer, "GET", "/api/v1/alerts?limit=201", nil); rec.Status != 400 ||
		!strings.Contains(string(rec.Body), `"bad_request"`) || !strings.Contains(string(rec.Body), "limit must be between 1 and 200") {
		t.Fatalf("limit=201: %d %s; want 400 bad_request", rec.Status, rec.Body)
	}
	page := into[listJSON[alertJSON]](t, e.call(auth.RoleViewer, "GET", "/api/v1/alerts?limit=200", nil), 200)
	if len(page.Items) != 200 || page.NextCursor == nil {
		t.Fatalf("limit=200 returned %d items, next_cursor %v; want 200 and a next page", len(page.Items), page.NextCursor)
	}
	def := into[listJSON[alertJSON]](t, e.call(auth.RoleViewer, "GET", "/api/v1/alerts", nil), 200)
	if len(def.Items) != 50 {
		t.Fatalf("default page has %d items, want 50", len(def.Items))
	}

	// A second acknowledgement overwrites the first.
	id := page.Items[0].ID
	first := into[alertJSON](t, e.call(auth.RoleOperator, "POST", fmt.Sprintf("/api/v1/alerts/%d/ack", id), nil), 200)
	e.clk.Advance(time.Minute)
	second := into[alertJSON](t, e.call(auth.RoleAdmin, "POST", fmt.Sprintf("/api/v1/alerts/%d/ack", id), nil), 200)
	if first.AckedBy != "operator" || second.AckedBy != "admin" || second.AckedAt == nil ||
		*second.AckedAt != e.clk.Now().UnixMilli() || *second.AckedAt == *first.AckedAt {
		t.Fatalf("re-ack did not overwrite: first %+v, second %+v", first, second)
	}
	if n := e.auditCount("alert.ack"); n != 2 {
		t.Errorf("%d alert.ack audit entries, want 2", n)
	}
}

// alerts.rule_id has no foreign key: an alert may name a rule that no longer
// exists. Listing and acknowledging it must still work.
func TestAlertsAPIDanglingRuleID(t *testing.T) {
	e := newAPIEnv(t)
	dev := e.device("web-1", "")
	ruleID := e.rule(store.AlertRule{Name: "High CPU usage", Kind: "metric", Metric: "cpu.usage", Label: "", Threshold: 90})
	e.sample(dev, "cpu.usage", "", 95)
	e.tick()
	e.exec(`DELETE FROM alert_rules WHERE id=?`, ruleID)

	list := into[listJSON[alertJSON]](t, e.call(auth.RoleViewer, "GET", "/api/v1/alerts", nil), 200)
	if len(list.Items) != 1 || list.Items[0].RuleID == nil || *list.Items[0].RuleID != ruleID {
		t.Fatalf("list: %+v", list.Items)
	}
	acked := into[alertJSON](t, e.call(auth.RoleOperator, "POST", fmt.Sprintf("/api/v1/alerts/%d/ack", list.Items[0].ID), nil), 200)
	if acked.RuleID == nil || *acked.RuleID != ruleID || acked.AckedBy != "operator" {
		t.Fatalf("acked: %+v", acked)
	}
}

// Since migration 3 an alert may have no device (probes run by the hub). The
// API shows it with device_id 0 and an empty device_name, the engine loads it.
func TestAlertsAPIAlertWithoutDevice(t *testing.T) {
	e := newAPIEnv(t)
	dev := e.device("web-1", "")
	e.exec(`INSERT INTO alerts(rule_id, device_id, "key", kind, severity, title, detail, fired_at)
		VALUES(NULL, ?, 'offline:dev:1', 'offline', 'critical', 'web-1 offline', 'd', 1)`, dev)
	e.exec(`INSERT INTO alerts(rule_id, device_id, "key", kind, severity, title, detail, fired_at)
		VALUES(NULL, NULL, 'probe:9', 'probe', 'critical', 'cert', 'expires soon', 2)`)

	list := into[listJSON[alertJSON]](t, e.call(auth.RoleViewer, "GET", "/api/v1/alerts", nil), 200)
	if len(list.Items) != 2 || list.Items[0].Key != "probe:9" || list.Items[0].DeviceID != 0 || list.Items[0].DeviceName != "" ||
		list.Items[1].DeviceID != dev || list.Items[1].DeviceName != "web-1" {
		t.Fatalf("list: %+v", list.Items)
	}
	byDevice := into[listJSON[alertJSON]](t, e.call(auth.RoleViewer, "GET", fmt.Sprintf("/api/v1/alerts?device=%d", dev), nil), 200)
	if len(byDevice.Items) != 1 || byDevice.Items[0].DeviceID != dev {
		t.Fatalf("by device: %+v", byDevice.Items)
	}
	acked := into[alertJSON](t, e.call(auth.RoleOperator, "POST", fmt.Sprintf("/api/v1/alerts/%d/ack", list.Items[0].ID), nil), 200)
	if acked.DeviceID != 0 || acked.DeviceName != "" || acked.AckedBy != "operator" {
		t.Fatalf("acked: %+v", acked)
	}
	e.tick() // loading the firing alerts must not fail on the NULL device_id
}

// GET /api/v1/alerts/{id} returns the same alert JSON as the list, 404 for an
// unknown id and for a non-canonical one.
func TestGetAlert(t *testing.T) {
	e := newAPIEnv(t)
	dev := e.device("web-1", "")
	e.rule(store.AlertRule{Name: "High CPU usage", Kind: "metric", Metric: "cpu.usage", Label: "", Threshold: 90})
	e.sample(dev, "cpu.usage", "", 95)
	e.tick()
	id := e.firing()[0].ID

	got := into[alertJSON](t, e.call(auth.RoleViewer, "GET", fmt.Sprintf("/api/v1/alerts/%d", id), nil), 200)
	list := into[listJSON[alertJSON]](t, e.call(auth.RoleViewer, "GET", "/api/v1/alerts", nil), 200)
	if len(list.Items) != 1 || !reflect.DeepEqual(got, list.Items[0]) {
		t.Fatalf("single alert %+v differs from list item %+v", got, list.Items)
	}
	if got.ID != id || got.DeviceName != "web-1" || got.ResolvedAt != nil || got.Value == nil || *got.Value != 95 {
		t.Fatalf("alert: %+v", got)
	}
	for _, path := range []string{"/api/v1/alerts/9999", "/api/v1/alerts/+1", fmt.Sprintf("/api/v1/alerts/0%d", id)} {
		if body := into[errorBody](t, e.call(auth.RoleViewer, "GET", path, nil), 404); body.Error.Code != "not_found" {
			t.Errorf("%s: error code %q; want not_found", path, body.Error.Code)
		}
	}

	// A resolved alert is still served, with its resolution time.
	e.clk.Advance(10 * time.Second)
	e.sample(dev, "cpu.usage", "", 10)
	e.tick()
	resolved := into[alertJSON](t, e.call(auth.RoleViewer, "GET", fmt.Sprintf("/api/v1/alerts/%d", id), nil), 200)
	if resolved.ID != id || resolved.ResolvedAt == nil || *resolved.ResolvedAt != e.clk.Now().UnixMilli() || resolved.DeviceName != "web-1" {
		t.Fatalf("resolved alert: %+v", resolved)
	}
}

func TestRolesAlertsAndRules(t *testing.T) {
	e := newAPIEnv(t)
	dev := e.device("web-1", "")
	e.rule(store.AlertRule{Name: "High CPU usage", Kind: "metric", Metric: "cpu.usage", Label: "", Threshold: 90})
	e.sample(dev, "cpu.usage", "", 95)
	e.tick()
	alertID := e.firing()[0].ID
	ruleBody := map[string]any{"name": "Mem", "scope_type": "global", "kind": "metric", "metric": "mem.usage", "threshold": 90}

	e.checkRoles([]roleCase{
		{"GET", "/api/v1/alerts", nil, auth.RoleViewer},
		{"GET", fmt.Sprintf("/api/v1/alerts/%d", alertID), nil, auth.RoleViewer},
		{"POST", fmt.Sprintf("/api/v1/alerts/%d/ack", alertID), nil, auth.RoleOperator},
		{"GET", "/api/v1/rules", nil, auth.RoleViewer},
		{"POST", "/api/v1/rules", ruleBody, auth.RoleOperator},
		{"PUT", "/api/v1/rules/9999", ruleBody, auth.RoleOperator},
		{"DELETE", "/api/v1/rules/9999", nil, auth.RoleOperator},
	})
}

// Rule, channel and silence texts are shown in the panel and in
// notifications: bidi control characters are dropped on input.
func TestAlertTextsDropBidiControls(t *testing.T) {
	e := newAPIEnv(t)
	rule := into[ruleJSON](t, e.call(auth.RoleOperator, "POST", "/api/v1/rules", map[string]any{
		"name": "CPU\u202E\x07 high", "scope_type": "global", "kind": "metric", "metric": "cpu.usage", "threshold": 90}), 201)
	if rule.Name != "CPU high" {
		t.Errorf("rule name %q, want %q", rule.Name, "CPU high")
	}
	ch := into[channelBody](t, e.call(auth.RoleOperator, "POST", "/api/v1/channels", map[string]any{
		"name": "\u2066ops\x1b\u2069", "type": "ntfy", "config": map[string]any{"server": "https://ntfy.example.com", "topic": "t"}}), 201)
	if ch.Name != "ops" {
		t.Errorf("channel name %q, want %q", ch.Name, "ops")
	}
	now := e.clk.Now().UnixMilli()
	sil := into[silenceJSON](t, e.call(auth.RoleOperator, "POST", "/api/v1/silences", map[string]any{
		"scope_type": "global", "starts_at": now, "ends_at": now + 60_000, "reason": "deploy\u202D\x1b window\x00"}), 201)
	if sil.Reason != "deploy window" {
		t.Errorf("silence reason %q, want %q", sil.Reason, "deploy window")
	}
}
