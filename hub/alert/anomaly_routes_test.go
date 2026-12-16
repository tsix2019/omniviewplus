package alert

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/baseline"
	"github.com/tsix2019/omniviewplus/hub/store"
)

func TestAnomalyRuleAPI(t *testing.T) {
	e := newAPIEnv(t)

	// Defaults: sensitivity 3, 15 minutes, high side only.
	created := into[ruleJSON](t, e.call(auth.RoleOperator, http.MethodPost, "/api/v1/rules", map[string]any{
		"name": "CPU anomaly", "scope_type": "global", "kind": "anomaly", "metric": "cpu.usage", "threshold": 0,
		"recover_threshold": 50,
	}), http.StatusCreated)
	if created.Kind != "anomaly" || created.Metric != "cpu.usage" || created.Op != ">" || created.Threshold != 3 ||
		created.DurationSec != 900 || created.DirectionBoth || created.RecoverThreshold != nil || created.Severity != "warning" {
		t.Fatalf("created rule: %+v", created)
	}
	if e.auditCount("rule.create") != 1 {
		t.Fatal("rule.create was not audited")
	}

	// The stored row matches the response.
	stored, err := e.st.GetAlertRule(context.Background(), created.ID)
	if err != nil || stored.Kind != "anomaly" || stored.Threshold != 3 || stored.DurationSec != 900 || stored.DirectionBoth {
		t.Fatalf("stored rule: %+v (%v)", stored, err)
	}

	// Full replacement through PUT, both directions.
	path := fmt.Sprintf("/api/v1/rules/%d", created.ID)
	updated := into[ruleJSON](t, e.call(auth.RoleOperator, http.MethodPut, path, map[string]any{
		"name": "Disk anomaly", "scope_type": "global", "kind": "anomaly", "metric": "disk.usage", "label": "*",
		"op": "<", "threshold": 2.5, "duration_sec": 600, "direction_both": true, "severity": "critical",
	}), http.StatusOK)
	if updated.Metric != "disk.usage" || updated.Label != "*" || updated.Op != "<" || updated.Threshold != 2.5 ||
		updated.DurationSec != 600 || !updated.DirectionBoth || updated.Severity != "critical" {
		t.Fatalf("updated rule: %+v", updated)
	}

	// The list carries direction_both for every rule.
	list := into[listJSON[ruleJSON]](t, e.call(auth.RoleViewer, http.MethodGet, "/api/v1/rules", nil), http.StatusOK)
	found := false
	for _, r := range list.Items {
		if r.ID == created.ID {
			found = r.DirectionBoth && r.Kind == "anomaly"
		}
	}
	if !found {
		t.Fatalf("the anomaly rule is missing from the list or lost direction_both: %+v", list.Items)
	}

	// Other kinds ignore direction_both.
	metric := into[ruleJSON](t, e.call(auth.RoleOperator, http.MethodPost, "/api/v1/rules", map[string]any{
		"name": "CPU high", "scope_type": "global", "kind": "metric", "metric": "cpu.usage", "threshold": 90,
		"direction_both": true,
	}), http.StatusCreated)
	if metric.DirectionBoth {
		t.Fatal("direction_both must be false for a metric rule")
	}

	// Turning the anomaly rule into a metric rule clears direction_both.
	back := into[ruleJSON](t, e.call(auth.RoleOperator, http.MethodPut, path, map[string]any{
		"name": "Disk high", "scope_type": "global", "kind": "metric", "metric": "disk.usage", "label": "*",
		"threshold": 90, "direction_both": true,
	}), http.StatusOK)
	if back.DirectionBoth {
		t.Fatal("direction_both survived the change to a metric rule")
	}
	if stored, err := e.st.GetAlertRule(context.Background(), created.ID); err != nil || stored.DirectionBoth {
		t.Fatalf("stored rule after the change: %+v (%v)", stored, err)
	}
}

func TestAnomalyRuleAPIValidation(t *testing.T) {
	e := newAPIEnv(t)
	base := func(over map[string]any) map[string]any {
		body := map[string]any{"name": "CPU anomaly", "scope_type": "global", "kind": "anomaly", "metric": "cpu.usage", "threshold": 3}
		for k, v := range over {
			body[k] = v
		}
		return body
	}
	for name, body := range map[string]map[string]any{
		"metric missing":     base(map[string]any{"metric": ""}),
		"op":                 base(map[string]any{"op": "="}),
		"threshold too low":  base(map[string]any{"threshold": 0.5}),
		"threshold too high": base(map[string]any{"threshold": 11}),
		"duration too short": base(map[string]any{"duration_sec": 30}),
		"duration too long":  base(map[string]any{"duration_sec": 86401}),
		"unknown kind":       base(map[string]any{"kind": "forecast"}),
		"state metric":       base(map[string]any{"metric": "container.state", "label": "*"}),
		"monotonic counter":  base(map[string]any{"metric": "net.tx_total"}),
	} {
		rec := e.call(auth.RoleOperator, http.MethodPost, "/api/v1/rules", body)
		if rec.Status != http.StatusBadRequest || rec.ErrorCode() != "bad_request" {
			t.Errorf("%s: status %d code %q, want 400 bad_request; body: %s", name, rec.Status, rec.ErrorCode(), rec.Body)
		}
	}
	if n := e.auditCount("rule.create"); n != 0 {
		t.Fatalf("%d rules were created by invalid requests", n)
	}

	// The refusal says why and what to use instead.
	rec := e.call(auth.RoleOperator, http.MethodPost, "/api/v1/rules", base(map[string]any{"metric": "wan.up"}))
	if !strings.Contains(string(rec.Body), "wan.up is a state") || !strings.Contains(string(rec.Body), "metric rule") {
		t.Errorf("state refusal: %s", rec.Body)
	}
	rec = e.call(auth.RoleOperator, http.MethodPost, "/api/v1/rules", base(map[string]any{"metric": "uptime"}))
	if !strings.Contains(string(rec.Body), "uptime only grows") || !strings.Contains(string(rec.Body), "metric rule") {
		t.Errorf("counter refusal: %s", rec.Body)
	}

	// The same checks apply to PUT.
	id := into[ruleJSON](t, e.call(auth.RoleOperator, http.MethodPost, "/api/v1/rules", base(nil)), http.StatusCreated).ID
	rec = e.call(auth.RoleOperator, http.MethodPut, fmt.Sprintf("/api/v1/rules/%d", id), base(map[string]any{"metric": "smart.health"}))
	if rec.Status != http.StatusBadRequest || rec.ErrorCode() != "bad_request" {
		t.Errorf("PUT with a state metric: status %d code %q; body: %s", rec.Status, rec.ErrorCode(), rec.Body)
	}
	if n := e.auditCount("rule.update"); n != 0 {
		t.Fatalf("%d rules were updated by invalid requests", n)
	}
}

func TestAnomalyRuleAPIRoles(t *testing.T) {
	e := newAPIEnv(t)
	e.checkRoles([]roleCase{
		{http.MethodPost, "/api/v1/rules", map[string]any{
			"name": "CPU anomaly", "scope_type": "global", "kind": "anomaly", "metric": "cpu.usage", "threshold": 3,
		}, auth.RoleOperator},
	})
}

// An anomaly alert served by the API matches the contract (Alert.kind and
// the anomaly facts); call fails the test if it does not.
func TestAnomalyAlertMatchesTheContract(t *testing.T) {
	e := newAPIEnv(t)
	dev := e.device("web-1", "")
	rule := store.AlertRule{Name: "Disk anomaly", Kind: "anomaly", Metric: "disk.usage", Label: "*", Op: "<",
		Threshold: 2.5, DurationSec: 900, DirectionBoth: true, Severity: "warning"}
	ruleID := e.rule(rule)
	rule.ID = ruleID
	b := baseline.Baseline{Mean: 42, Sigma: 3.5, N: 4}
	v := 70.0
	now := e.clk.Now().UnixMilli()
	if _, err := e.st.InsertAlert(context.Background(), &store.Alert{RuleID: &ruleID, DeviceID: dev,
		Key: fmt.Sprintf("rule:%d:dev:%d:/data", ruleID, dev), Kind: "anomaly", Severity: "warning",
		Title: "Disk anomaly: web-1", Detail: anomalyDetail(&rule, "/data", v, b), Value: &v,
		FiredAt: now, LastNotifiedAt: now, Facts: encodeFacts(anomalyFacts(&rule, "/data", b))}); err != nil {
		t.Fatal(err)
	}
	list := into[struct {
		Items []struct {
			Kind  string         `json:"kind"`
			Facts map[string]any `json:"facts"`
		} `json:"items"`
	}](t, e.call(auth.RoleViewer, http.MethodGet, "/api/v1/alerts", nil), http.StatusOK)
	if len(list.Items) != 1 || list.Items[0].Kind != "anomaly" || list.Items[0].Facts["sensitivity"] != 2.5 {
		t.Fatalf("alerts: %+v", list.Items)
	}
}
