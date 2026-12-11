package alert_test

import (
	"database/sql"
	"fmt"
	"net/http"
	"reflect"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/hubtest"
)

// The environment (newP2Env, CreateDevice, Eventually) is in p2_03_env_test.go.
// Every env.Do below is checked against proto/openapi.yaml by hubtest itself.

func require2xx(t *testing.T, what string, r *hubtest.Response) {
	t.Helper()
	if r.Status < 200 || r.Status > 299 {
		t.Fatalf("%s: HTTP %d %s", what, r.Status, r.Body)
	}
}

// itemByName fetches a list endpoint as operator and returns the item with the given name.
func itemByName(t *testing.T, env *p2Env, path, name string) map[string]any {
	t.Helper()
	r := env.Do(auth.RoleOperator, "GET", path, nil)
	require2xx(t, "GET "+path, r)
	var list struct {
		Items []map[string]any `json:"items"`
	}
	r.JSON(&list)
	for _, it := range list.Items {
		if it["name"] == name {
			return it
		}
	}
	t.Fatalf("no item named %q in %s: %s", name, path, r.Body)
	return nil
}

func insertRow(t *testing.T, env *p2Env, q string, args ...any) int64 {
	t.Helper()
	var id int64
	err := env.Store.Write(env.Ctx, func(tx *sql.Tx) error {
		res, err := tx.Exec(q, args...)
		if err != nil {
			return err
		}
		id, _ = res.LastInsertId()
		return nil
	})
	if err != nil {
		t.Fatalf("insert: %v", err)
	}
	return id
}

func baseRule(name string) map[string]any {
	return map[string]any{
		"name": name, "scope_type": "global", "scope_value": "", "kind": "metric",
		"metric": "load.15", "label": "*", "op": ">", "threshold": 50,
		"duration_sec": 0, "severity": "warning", "repeat_sec": 0,
		"channel_ids": []int64{}, "enabled": true,
	}
}

func assertEscalation(t *testing.T, rule map[string]any, wantAfter float64, wantIDs []any) {
	t.Helper()
	if rule["escalate_after_sec"] != wantAfter {
		t.Errorf("rule %v: escalate_after_sec = %v, want %v", rule["name"], rule["escalate_after_sec"], wantAfter)
	}
	if !reflect.DeepEqual(rule["escalate_channel_ids"], wantIDs) {
		t.Errorf("rule %v: escalate_channel_ids = %#v, want %#v", rule["name"], rule["escalate_channel_ids"], wantIDs)
	}
}

// createChannel creates an ntfy channel through the API and returns its id.
func createChannel(t *testing.T, env *p2Env, name string) int64 {
	t.Helper()
	r := env.Do(auth.RoleOperator, "POST", "/api/v1/channels", map[string]any{
		"name": name, "type": "ntfy", "config": map[string]any{"server": "https://ntfy.example.com", "topic": "t"}})
	require2xx(t, "create channel "+name, r)
	var ch struct {
		ID int64 `json:"id"`
	}
	r.JSON(&ch)
	return ch.ID
}

func TestRuleEscalationFields(t *testing.T) {
	env := newP2Env(t)
	c1, c2, c3 := createChannel(t, env, "c1"), createChannel(t, env, "c2"), createChannel(t, env, "c3")

	rule := baseRule("esc-rule")
	rule["escalate_after_sec"] = 900
	rule["escalate_channel_ids"] = []int64{c1, c2, c1}
	created := env.Do(auth.RoleOperator, "POST", "/api/v1/rules", rule)
	require2xx(t, "create rule", created)
	var resp map[string]any
	created.JSON(&resp)
	assertEscalation(t, resp, 900, []any{float64(c1), float64(c2)})

	got := itemByName(t, env, "/api/v1/rules", "esc-rule")
	assertEscalation(t, got, 900, []any{float64(c1), float64(c2)})
	id := int64(got["id"].(float64))

	// The values are in the columns the escalator reads.
	var after int64
	var ids string
	wantIDs := fmt.Sprintf("[%d,%d]", c1, c2)
	if err := env.Store.Reader().QueryRow(`SELECT escalate_after_sec, escalate_channel_ids FROM alert_rules WHERE id = ?`, id).
		Scan(&after, &ids); err != nil || after != 900 || ids != wantIDs {
		t.Fatalf("stored = (%d, %q, %v), want (900, %q)", after, ids, err, wantIDs)
	}

	// Update clears the escalation.
	rule["escalate_after_sec"] = 0
	rule["escalate_channel_ids"] = []int64{}
	path := fmt.Sprintf("/api/v1/rules/%d", id)
	require2xx(t, "update rule", env.Do(auth.RoleOperator, "PUT", path, rule))
	assertEscalation(t, itemByName(t, env, "/api/v1/rules", "esc-rule"), 0, []any{})

	// Update sets it again.
	rule["escalate_after_sec"] = 120
	rule["escalate_channel_ids"] = []int64{c3}
	updated := env.Do(auth.RoleOperator, "PUT", path, rule)
	require2xx(t, "update rule", updated)
	updated.JSON(&resp)
	assertEscalation(t, resp, 120, []any{float64(c3)})
	assertEscalation(t, itemByName(t, env, "/api/v1/rules", "esc-rule"), 120, []any{float64(c3)})

	// A PUT without the fields (an older client, the phase-1 rule dialog)
	// keeps the stored escalation; one field alone changes only that field.
	delete(rule, "escalate_after_sec")
	delete(rule, "escalate_channel_ids")
	rule["threshold"] = 60
	updated = env.Do(auth.RoleOperator, "PUT", path, rule)
	require2xx(t, "update rule without escalation fields", updated)
	updated.JSON(&resp)
	assertEscalation(t, resp, 120, []any{float64(c3)})
	got = itemByName(t, env, "/api/v1/rules", "esc-rule")
	assertEscalation(t, got, 120, []any{float64(c3)})
	if got["threshold"] != 60.0 {
		t.Errorf("threshold = %v, want 60: the rest of the PUT was not applied", got["threshold"])
	}
	rule["escalate_after_sec"] = 300
	require2xx(t, "update the delay only", env.Do(auth.RoleOperator, "PUT", path, rule))
	assertEscalation(t, itemByName(t, env, "/api/v1/rules", "esc-rule"), 300, []any{float64(c3)})
	delete(rule, "escalate_after_sec")
	rule["escalate_channel_ids"] = []int64{c2}
	require2xx(t, "update the channels only", env.Do(auth.RoleOperator, "PUT", path, rule))
	assertEscalation(t, itemByName(t, env, "/api/v1/rules", "esc-rule"), 300, []any{float64(c2)})

	// On POST both fields are optional and default to 0 / [].
	require2xx(t, "create plain rule", env.Do(auth.RoleOperator, "POST", "/api/v1/rules", baseRule("plain-rule")))
	assertEscalation(t, itemByName(t, env, "/api/v1/rules", "plain-rule"), 0, []any{})

	// Every rule in the list, seeded defaults included, carries both fields.
	list := env.Do(auth.RoleViewer, "GET", "/api/v1/rules", nil)
	require2xx(t, "list rules", list)
	var all struct {
		Items []map[string]any `json:"items"`
	}
	list.JSON(&all)
	for _, it := range all.Items {
		if _, ok := it["escalate_after_sec"].(float64); !ok {
			t.Errorf("rule %v has no escalate_after_sec", it["name"])
		}
		if _, ok := it["escalate_channel_ids"].([]any); !ok {
			t.Errorf("rule %v: escalate_channel_ids is not an array: %#v", it["name"], it["escalate_channel_ids"])
		}
	}

	many := make([]int64, 21)
	for i := range many {
		many[i] = int64(i + 1)
	}
	invalid := map[string]func(m map[string]any){
		"negative delay": func(m map[string]any) { m["escalate_after_sec"] = -1 },
		"delay too long": func(m map[string]any) { m["escalate_after_sec"] = 604801 },
		"zero id":        func(m map[string]any) { m["escalate_after_sec"] = 60; m["escalate_channel_ids"] = []int64{0} },
		"unknown channel": func(m map[string]any) {
			m["escalate_after_sec"] = 60
			m["escalate_channel_ids"] = []int64{c1, c3 + 100}
		},
		"too many ids": func(m map[string]any) { m["escalate_after_sec"] = 60; m["escalate_channel_ids"] = many },
	}
	for name, mutate := range invalid {
		bad := baseRule("bad-" + name)
		mutate(bad)
		if r := env.Do(auth.RoleOperator, "POST", "/api/v1/rules", bad); r.Status != http.StatusBadRequest {
			t.Errorf("%s: POST = %d %s, want 400", name, r.Status, r.Body)
		}
		mutate(rule)
		if r := env.Do(auth.RoleOperator, "PUT", path, rule); r.Status != http.StatusBadRequest {
			t.Errorf("%s: PUT = %d %s, want 400", name, r.Status, r.Body)
		}
		delete(rule, "escalate_after_sec")
		delete(rule, "escalate_channel_ids")
	}
	// The refused PUTs changed nothing.
	assertEscalation(t, itemByName(t, env, "/api/v1/rules", "esc-rule"), 300, []any{float64(c2)})

	// Deleting a channel removes it from every escalation list.
	if r := env.Do(auth.RoleOperator, "DELETE", fmt.Sprintf("/api/v1/channels/%d", c2), nil); r.Status != http.StatusNoContent {
		t.Fatalf("delete channel: HTTP %d %s", r.Status, r.Body)
	}
	assertEscalation(t, itemByName(t, env, "/api/v1/rules", "esc-rule"), 300, []any{})
}

func TestAlertEscalatedAtExposed(t *testing.T) {
	env := newP2Env(t)
	dev := env.CreateDevice("web-1")
	now := env.Clock.Now().UnixMilli()
	const q = `INSERT INTO alerts (device_id, key, kind, severity, title, detail, fired_at, escalated_at)
		VALUES (?, ?, 'metric', 'warning', 'p2 test alert', 'd', ?, ?)`
	escalated := insertRow(t, env, q, dev, "p2-k1", now, int64(12345))
	plain := insertRow(t, env, q, dev, "p2-k2", now, nil)

	r := env.Do(auth.RoleViewer, "GET", "/api/v1/alerts?state=firing", nil)
	require2xx(t, "list alerts", r)
	var list struct {
		Items []map[string]any `json:"items"`
	}
	r.JSON(&list)
	seen := 0
	for _, it := range list.Items {
		switch int64(it["id"].(float64)) {
		case escalated:
			seen++
			if it["escalated_at"] != 12345.0 {
				t.Errorf("escalated alert: escalated_at = %v, want 12345", it["escalated_at"])
			}
		case plain:
			seen++
			if v, present := it["escalated_at"]; present {
				t.Errorf("plain alert: escalated_at = %v, want the field to be absent", v)
			}
		}
	}
	if seen != 2 {
		t.Fatalf("found %d of the 2 test alerts in %s", seen, r.Body)
	}
}

// After migration 3 an alert may have no device (device_id NULL in the
// database; alerts of probes the hub runs itself). The alert list must still
// answer, include that alert and render it as device_id 0 with an empty
// device_name; env.Do also checks that shape against openapi.yaml.
func TestAlertListToleratesAlertWithoutDevice(t *testing.T) {
	env := newP2Env(t)
	id := insertRow(t, env, `INSERT INTO alerts (device_id, key, kind, severity, title, detail, fired_at)
		VALUES (NULL, 'p2-nodev', 'probe', 'critical', 'p2 device-less alert', 'd', ?)`, env.Clock.Now().UnixMilli())

	r := env.Do(auth.RoleViewer, "GET", "/api/v1/alerts?state=firing", nil)
	require2xx(t, "list alerts with a device-less alert", r)
	var list struct {
		Items []map[string]any `json:"items"`
	}
	r.JSON(&list)
	for _, it := range list.Items {
		if int64(it["id"].(float64)) != id {
			continue
		}
		if v, present := it["device_id"]; !present || v != 0.0 {
			t.Errorf("device-less alert: device_id = %v (present: %v), want 0", v, present)
		}
		if v, present := it["device_name"]; !present || v != "" {
			t.Errorf("device-less alert: device_name = %#v (present: %v), want an empty string", v, present)
		}
		return
	}
	t.Fatalf("device-less alert %d missing from %s", id, r.Body)
}

// The engine must run the escalator: an alert firing longer than its rule's
// escalate_after_sec gets escalated_at set without any other trigger.
func TestEngineRunsEscalator(t *testing.T) {
	env := newP2Env(t)
	dev := env.CreateDevice("web-1")
	firedAt := env.Clock.Now().UnixMilli()
	ruleID := insertRow(t, env, `INSERT INTO alert_rules (name, scope_type, kind, metric, escalate_after_sec, created_at)
		VALUES ('p2 escalation test', 'global', 'metric', 'p2.test_metric', 60, ?)`, firedAt)
	alertID := insertRow(t, env, `INSERT INTO alerts (rule_id, device_id, key, kind, severity, title, detail, fired_at)
		VALUES (?, ?, ?, 'metric', 'warning', 'p2 escalation', 'd', ?)`,
		// The key the rule owns (its label is ''), so the engine's sweep keeps
		// the alert even when the engine loads it at start.
		ruleID, dev, fmt.Sprintf("rule:%d:dev:%d:", ruleID, dev), firedAt)

	var at sql.NullInt64
	env.Eventually("engine sets escalated_at", func() bool {
		env.Clock.Advance(10 * time.Second)
		if err := env.Store.Reader().QueryRow(`SELECT escalated_at FROM alerts WHERE id = ?`, alertID).Scan(&at); err != nil {
			t.Fatal(err)
		}
		return at.Valid
	})
	if at.Int64 < firedAt+60_000 {
		t.Fatalf("escalated %d ms after firing, want at least 60000", at.Int64-firedAt)
	}
}

// JSON null in a PUT counts as omitted: the stored escalation is kept.
func TestRulePutNullEscalationKeepsStored(t *testing.T) {
	env := newP2Env(t)
	c1 := createChannel(t, env, "c1")
	rule := baseRule("null-rule")
	rule["escalate_after_sec"] = 900
	rule["escalate_channel_ids"] = []int64{c1}
	require2xx(t, "create rule", env.Do(auth.RoleOperator, "POST", "/api/v1/rules", rule))
	id := int64(itemByName(t, env, "/api/v1/rules", "null-rule")["id"].(float64))

	rule["escalate_after_sec"] = nil
	rule["escalate_channel_ids"] = nil
	rule["threshold"] = 70
	r := env.Do(auth.RoleOperator, "PUT", fmt.Sprintf("/api/v1/rules/%d", id), rule)
	require2xx(t, "update rule with null escalation fields", r)
	var resp map[string]any
	r.JSON(&resp)
	assertEscalation(t, resp, 900, []any{float64(c1)})
	got := itemByName(t, env, "/api/v1/rules", "null-rule")
	assertEscalation(t, got, 900, []any{float64(c1)})
	if got["threshold"] != 70.0 {
		t.Errorf("threshold = %v, want 70: the rest of the PUT was not applied", got["threshold"])
	}
}
