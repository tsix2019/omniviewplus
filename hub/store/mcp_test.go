package store

import (
	"context"
	"testing"
)

func TestMCPAlerts(t *testing.T) {
	st, _ := openTest(t)
	ctx := context.Background()
	nas := mustDevice(t, st, "nas")
	pi := mustDevice(t, st, "pi")
	ins := `INSERT INTO alerts(rule_id, device_id, key, kind, severity, title, detail, value, fired_at, resolved_at, acked_at)
	        VALUES(NULL, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`
	mustExec(t, st, ins, nas, "k1", "metric", "warning", "Disk / on nas at 91%", "disk.usage > 90", 91.0, t0-3000, nil, nil)
	mustExec(t, st, ins, pi, "k2", "offline", "critical", "pi is offline", "", nil, t0-2000, t0-1000, t0-1500)
	mustExec(t, st, ins, nil, "k3", "probe", "warning", "https check failed", "timeout", nil, t0-1000, nil, nil)

	firing, err := st.MCPAlerts(ctx, MCPAlertFilter{State: "firing"})
	if err != nil {
		t.Fatal(err)
	}
	if len(firing) != 2 || firing[0].Title != "https check failed" || firing[1].Title != "Disk / on nas at 91%" {
		t.Fatalf("firing = %+v", firing)
	}
	hub := firing[0]
	if hub.DeviceID != 0 || hub.DeviceName != "" || hub.Value != nil || hub.ResolvedAt != nil {
		t.Fatalf("hub probe alert = %+v", hub)
	}
	if d := firing[1]; d.DeviceID != nas || d.DeviceName != "nas" || d.Value == nil || *d.Value != 91 || d.FiredAt != t0-3000 {
		t.Fatalf("device alert = %+v", d)
	}

	resolved, err := st.MCPAlerts(ctx, MCPAlertFilter{State: "resolved"})
	if err != nil {
		t.Fatal(err)
	}
	if len(resolved) != 1 || resolved[0].ResolvedAt == nil || *resolved[0].ResolvedAt != t0-1000 || resolved[0].AckedAt == nil {
		t.Fatalf("resolved = %+v", resolved)
	}

	all, err := st.MCPAlerts(ctx, MCPAlertFilter{State: "all", DeviceID: nas})
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 1 || all[0].DeviceID != nas {
		t.Fatalf("all for nas = %+v", all)
	}

	limited, err := st.MCPAlerts(ctx, MCPAlertFilter{State: "all", Limit: 1})
	if err != nil {
		t.Fatal(err)
	}
	if len(limited) != 1 {
		t.Fatalf("limit 1 gave %d rows", len(limited))
	}

	none, err := st.MCPAlerts(ctx, MCPAlertFilter{State: "firing", DeviceID: pi})
	if err != nil || none == nil || len(none) != 0 {
		t.Fatalf("none = %#v, err = %v (want an empty, non-nil slice)", none, err)
	}
	if _, err := st.MCPAlerts(ctx, MCPAlertFilter{State: "open"}); err == nil {
		t.Fatal("an unknown state must be an error")
	}
}

func TestMCPProbes(t *testing.T) {
	st, _ := openTest(t)
	ctx := context.Background()
	nas := mustDevice(t, st, "nas")
	mustExec(t, st, `INSERT INTO probes(device_id, name, kind, target, enabled, last_ok, last_checked_at, created_at, runner)
	                 VALUES(?, 'web', 'http', 'http://127.0.0.1:8080/', 1, 1, ?, ?, 'agent')`, nas, t0-100, t0)
	mustExec(t, st, `INSERT INTO probes(device_id, name, kind, target, enabled, last_ok, last_checked_at, created_at, runner)
	                 VALUES(?, 'db', 'tcp', '127.0.0.1:5432', 1, 0, ?, ?, 'agent')`, nas, t0-100, t0)
	mustExec(t, st, `INSERT INTO probes(device_id, name, kind, target, enabled, last_ok, last_checked_at, created_at, runner)
	                 VALUES(NULL, 'site', 'http', 'https://example.com/', 1, 0, ?, ?, 'hub')`, t0-50, t0)
	mustExec(t, st, `INSERT INTO probes(device_id, name, kind, target, enabled, last_ok, last_checked_at, created_at, runner)
	                 VALUES(?, 'old', 'process', 'nginx', 0, 0, 0, ?, 'agent')`, nas, t0)

	all, err := st.MCPProbes(ctx, 0, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 4 || all[0].Name != "site" || all[0].DeviceID != 0 || all[0].DeviceName != "" {
		t.Fatalf("all = %+v", all)
	}
	failing, err := st.MCPProbes(ctx, 0, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(failing) != 2 || failing[0].Name != "site" || failing[1].Name != "db" {
		t.Fatalf("failing = %+v", failing)
	}
	mine, err := st.MCPProbes(ctx, nas, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(mine) != 3 {
		t.Fatalf("nas probes = %+v", mine)
	}
	var web MCPProbe
	for _, p := range mine {
		if p.Name == "web" {
			web = p
		}
	}
	if web.LastOK == nil || !*web.LastOK || !web.Enabled || web.Kind != "http" || web.DeviceName != "nas" || web.LastCheckedAt != t0-100 {
		t.Fatalf("web = %+v", web)
	}
	empty, err := st.MCPProbes(ctx, nas+100, false)
	if err != nil || empty == nil || len(empty) != 0 {
		t.Fatalf("empty = %#v, err = %v", empty, err)
	}
}

func TestMCPInventory(t *testing.T) {
	st, _ := openTest(t)
	ctx := context.Background()
	nas := mustDevice(t, st, "nas")
	if _, _, ok, err := st.MCPInventory(ctx, nas, "hardware"); err != nil || ok {
		t.Fatalf("before any report: ok = %v, err = %v", ok, err)
	}
	mustExec(t, st, `INSERT INTO device_inventory(device_id, kind, json, updated_at) VALUES(?, 'hardware', '{"cpu":{"model":"N100"}}', ?)`, nas, t0)
	js, at, ok, err := st.MCPInventory(ctx, nas, "hardware")
	if err != nil || !ok || at != t0 || string(js) != `{"cpu":{"model":"N100"}}` {
		t.Fatalf("inventory = %s, %d, %v, %v", js, at, ok, err)
	}
	if _, _, ok, err := st.MCPInventory(ctx, nas, "netinfo"); err != nil || ok {
		t.Fatalf("netinfo before any report: ok = %v, err = %v", ok, err)
	}
}

// TestMCPInventoryDeniesOtherKinds: the raw query bypasses the generic store
// readers, so it must refuse every kind it does not need. "clients" is the
// per-client traffic snapshot of phase 5 (p5-03): MAC addresses and host
// names of the user's network must never reach an AI client. The refusal
// happens before the query, so the test holds whether or not p5-03's
// migration (which allows that kind in device_inventory) has run.
func TestMCPInventoryDeniesOtherKinds(t *testing.T) {
	st, _ := openTest(t)
	ctx := context.Background()
	nas := mustDevice(t, st, "nas")
	for _, kind := range []string{"clients", "containers", "smart", "services", ""} {
		js, _, ok, err := st.MCPInventory(ctx, nas, kind)
		if err == nil || ok || js != nil {
			t.Errorf("MCPInventory(%q) = %s, %v, %v; want an error", kind, js, ok, err)
		}
	}
}
