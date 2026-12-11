package api

import (
	"fmt"
	"reflect"
	"testing"

	"github.com/tsix2019/omniviewplus/hub/auth"
)

func TestProbeCRUDPushesConfig(t *testing.T) {
	e := newEnv(t)
	op, viewer := e.actor(t, auth.RoleOperator), e.actor(t, auth.RoleViewer)
	dev := e.addDevice(t, "web-1", "")
	listPath := fmt.Sprintf("/api/v1/devices/%d/probes", dev)

	rec := e.do(t, viewer, "GET", listPath, nil)
	wantStatus(t, rec, 200)
	if l := decode[list[probeJSON]](t, rec); l.Items == nil || len(l.Items) != 0 || l.NextCursor != nil {
		t.Fatalf("empty list = %+v", l)
	}

	// Minimal body: defaults apply.
	rec = e.do(t, op, "POST", listPath, map[string]any{"name": "ssh", "kind": "tcp", "target": "127.0.0.1:22"})
	wantStatus(t, rec, 201)
	tcp := decode[probeJSON](t, rec)
	want := probeJSON{ID: tcp.ID, DeviceID: &dev, Runner: "agent", Name: "ssh", Kind: "tcp", Target: "127.0.0.1:22",
		IntervalSec: 60, TimeoutSec: 10, Severity: "warning", Enabled: true, AgentSupported: true, CreatedAt: e.clk.Now().UnixMilli()}
	if !reflect.DeepEqual(tcp, want) {
		t.Fatalf("created = %+v\nwant      %+v", tcp, want)
	}
	if !reflect.DeepEqual(e.ing.pushed, []int64{dev}) {
		t.Fatalf("config pushes after create = %v; want [%d]", e.ing.pushed, dev)
	}
	e.wantAudit(t, "probe.create", fmt.Sprintf("probe:%d", tcp.ID), op.name)

	// Full body.
	rec = e.do(t, op, "POST", listPath, map[string]any{
		"name": "site", "kind": "http", "target": "https://example.com/health", "interval_sec": 30, "timeout_sec": 5,
		"expect": "ok", "expect_status": 200, "severity": "critical", "enabled": false,
	})
	wantStatus(t, rec, 201)
	site := decode[probeJSON](t, rec)
	if site.IntervalSec != 30 || site.TimeoutSec != 5 || site.Expect != "ok" || site.ExpectStatus != 200 || site.Severity != "critical" || site.Enabled {
		t.Fatalf("created = %+v", site)
	}

	if l := decode[list[probeJSON]](t, e.do(t, viewer, "GET", listPath, nil)); len(l.Items) != 2 || l.Items[0].ID != tcp.ID {
		t.Fatalf("list = %+v", l)
	}

	// PUT replaces the whole definition (omitted fields fall back to defaults).
	// The kind cannot change.
	putPath := fmt.Sprintf("/api/v1/probes/%d", site.ID)
	wantError(t, e.do(t, op, "PUT", putPath, map[string]any{"name": "nginx", "kind": "process", "target": "nginx"}), 400, "bad_request")
	rec = e.do(t, op, "PUT", putPath, map[string]any{"name": "nginx", "kind": "http", "target": "http://127.0.0.1/"})
	wantStatus(t, rec, 200)
	upd := decode[probeJSON](t, rec)
	want = probeJSON{ID: site.ID, DeviceID: &dev, Runner: "agent", Name: "nginx", Kind: "http", Target: "http://127.0.0.1/",
		IntervalSec: 60, TimeoutSec: 10, Severity: "warning", Enabled: true, AgentSupported: true, CreatedAt: site.CreatedAt}
	if !reflect.DeepEqual(upd, want) {
		t.Fatalf("updated = %+v\nwant      %+v", upd, want)
	}
	e.wantAudit(t, "probe.update", fmt.Sprintf("probe:%d", site.ID), op.name)

	wantStatus(t, e.do(t, op, "DELETE", putPath, nil), 204)
	e.wantAudit(t, "probe.delete", fmt.Sprintf("probe:%d", site.ID), op.name)
	if !reflect.DeepEqual(e.ing.pushed, []int64{dev, dev, dev, dev}) {
		t.Fatalf("config pushes = %v; want one per create, update and delete", e.ing.pushed)
	}

	wantError(t, e.do(t, op, "DELETE", putPath, nil), 404, "not_found")
	wantError(t, e.do(t, op, "PUT", putPath, map[string]any{"name": "x", "kind": "tcp", "target": "h:1"}), 404, "not_found")
	wantError(t, e.do(t, op, "POST", "/api/v1/devices/999/probes", map[string]any{"name": "x", "kind": "tcp", "target": "h:1"}), 404, "not_found")
	wantError(t, e.do(t, viewer, "GET", "/api/v1/devices/999/probes", nil), 404, "not_found")
}

func TestProbeValidation(t *testing.T) {
	e := newEnv(t)
	op := e.actor(t, auth.RoleOperator)
	dev := e.addDevice(t, "web-1", "")
	path := fmt.Sprintf("/api/v1/devices/%d/probes", dev)

	base := func(over map[string]any) map[string]any {
		m := map[string]any{"name": "p", "kind": "http", "target": "https://example.com"}
		for k, v := range over {
			m[k] = v
		}
		return m
	}
	bad := map[string]map[string]any{
		"empty name":            base(map[string]any{"name": " "}),
		"unknown kind":          base(map[string]any{"kind": "ftp"}),
		"http without scheme":   base(map[string]any{"target": "example.com"}),
		"http with ftp scheme":  base(map[string]any{"target": "ftp://example.com"}),
		"tcp without port":      base(map[string]any{"kind": "tcp", "target": "example.com"}),
		"tcp with bad port":     base(map[string]any{"kind": "tcp", "target": "example.com:99999"}),
		"process with a path":   base(map[string]any{"kind": "process", "target": "/usr/sbin/nginx"}),
		"interval too short":    base(map[string]any{"interval_sec": 9}),
		"interval too long":     base(map[string]any{"interval_sec": 3601}),
		"timeout zero":          base(map[string]any{"timeout_sec": 0}),
		"timeout too long":      base(map[string]any{"timeout_sec": 31}),
		"bad severity":          base(map[string]any{"severity": "fatal"}),
		"bad expect_status":     base(map[string]any{"expect_status": 99}),
		"expect on a tcp probe": base(map[string]any{"kind": "tcp", "target": "h:1", "expect": "ok"}),
		"status on a tcp probe": base(map[string]any{"kind": "tcp", "target": "h:1", "expect_status": 200}),
		"unknown field":         base(map[string]any{"device_id": 5}),
	}
	for name, body := range bad {
		if rec := e.do(t, op, "POST", path, body); rec.Code != 400 {
			t.Errorf("%s: status = %d; want 400 (%s)", name, rec.Code, rec.Body.String())
		}
	}
	if len(e.ing.pushed) != 0 {
		t.Fatalf("config pushed %d times for rejected probes", len(e.ing.pushed))
	}
	good := []map[string]any{
		base(map[string]any{"interval_sec": 10, "timeout_sec": 30}),
		base(map[string]any{"interval_sec": 3600, "timeout_sec": 1, "expect_status": 0}),
		base(map[string]any{"kind": "tcp", "target": "[::1]:5432"}),
		base(map[string]any{"target": "http://192.168.1.1:8080/status?x=1"}),
	}
	for i, body := range good {
		if rec := e.do(t, op, "POST", path, body); rec.Code != 201 {
			t.Errorf("good probe %d: status = %d (%s)", i, rec.Code, rec.Body.String())
		}
	}
}

func TestProbeHistory(t *testing.T) {
	e := newEnv(t)
	op, viewer := e.actor(t, auth.RoleOperator), e.actor(t, auth.RoleViewer)
	dev := e.addDevice(t, "web-1", "")
	probe := decode[probeJSON](t, e.do(t, op, "POST", fmt.Sprintf("/api/v1/devices/%d/probes", dev),
		map[string]any{"name": "ssh", "kind": "tcp", "target": "127.0.0.1:22"}))
	now := e.clk.Now().UnixMilli()
	const hour = int64(3600_000)
	e.exec(t, `INSERT INTO probe_results_raw (probe_id, ts, ok, latency_ms, detail) VALUES (?, ?, 1, 12, ''), (?, ?, 0, 0, 'connection refused')`,
		probe.ID, now-60_000, probe.ID, now-30_000)
	hourStart := (now/hour - 5) * hour
	e.exec(t, `INSERT INTO probe_results_1h (probe_id, ts, ok_count, total, avg_latency_ms) VALUES (?, ?, 58, 60, 14.5)`, probe.ID, hourStart)

	path := fmt.Sprintf("/api/v1/probes/%d/history", probe.ID)
	rec := e.do(t, viewer, "GET", path, nil)
	wantStatus(t, rec, 200)
	got := decode[probeHistoryJSON](t, rec)
	want := probeHistoryJSON{ProbeID: probe.ID, From: now - hour, To: now, Resolution: "raw", Points: []probePointJSON{
		{TS: now - 60_000, OKCount: 1, Total: 1, LatencyMS: 12},
		{TS: now - 30_000, OKCount: 0, Total: 1, LatencyMS: 0, Detail: "connection refused"},
	}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("raw history = %+v\nwant          %+v", got, want)
	}

	rec = e.do(t, viewer, "GET", fmt.Sprintf("%s?from=%d&to=%d", path, now-24*hour, now), nil)
	wantStatus(t, rec, 200)
	got = decode[probeHistoryJSON](t, rec)
	if got.Resolution != "1h" || !reflect.DeepEqual(got.Points, []probePointJSON{{TS: hourStart, OKCount: 58, Total: 60, LatencyMS: 14.5}}) {
		t.Fatalf("hourly history = %+v", got)
	}

	// No results in range: an empty array, not null.
	got = decode[probeHistoryJSON](t, e.do(t, viewer, "GET", fmt.Sprintf("%s?from=%d&to=%d", path, now-10, now), nil))
	if got.Points == nil || len(got.Points) != 0 {
		t.Fatalf("empty history = %+v", got)
	}
	wantError(t, e.do(t, viewer, "GET", path+"?from=10&to=5", nil), 400, "bad_request")
	wantError(t, e.do(t, viewer, "GET", "/api/v1/probes/999/history", nil), 404, "not_found")
}

func TestProbeRejectsURLCredentials(t *testing.T) {
	e := newEnv(t)
	op := e.actor(t, auth.RoleOperator)
	dev := e.addDevice(t, "web-1", "")
	path := fmt.Sprintf("/api/v1/devices/%d/probes", dev)
	ok := decode[probeJSON](t, e.do(t, op, "POST", path, map[string]any{"name": "p", "kind": "http", "target": "https://example.com"}))
	for _, target := range []string{"https://u:p@h/", "http://u@h/", "https://u:@h/"} {
		body := map[string]any{"name": "x", "kind": "http", "target": target}
		wantError(t, e.do(t, op, "POST", path, body), 400, "bad_request")
		wantError(t, e.do(t, op, "PUT", fmt.Sprintf("/api/v1/probes/%d", ok.ID), body), 400, "bad_request")
	}
}

func TestProbeDuplicateNamesAllowed(t *testing.T) {
	e := newEnv(t)
	op := e.actor(t, auth.RoleOperator)
	dev := e.addDevice(t, "web-1", "")
	path := fmt.Sprintf("/api/v1/devices/%d/probes", dev)
	for i := 0; i < 2; i++ {
		wantStatus(t, e.do(t, op, "POST", path, map[string]any{"name": "same", "kind": "tcp", "target": "h:1"}), 201)
	}
}

func TestProbePermissionsAndScopedPush(t *testing.T) {
	e := newEnv(t)
	op, viewer := e.actor(t, auth.RoleOperator), e.actor(t, auth.RoleViewer)
	d1, d2 := e.addDevice(t, "a", ""), e.addDevice(t, "b", "")
	body := map[string]any{"name": "p", "kind": "tcp", "target": "h:1"}
	wantError(t, e.do(t, viewer, "POST", fmt.Sprintf("/api/v1/devices/%d/probes", d1), body), 403, "forbidden")

	p1 := decode[probeJSON](t, e.do(t, op, "POST", fmt.Sprintf("/api/v1/devices/%d/probes", d1), body))
	p2 := decode[probeJSON](t, e.do(t, op, "POST", fmt.Sprintf("/api/v1/devices/%d/probes", d2), body))
	e.ing.pushed = nil
	wantStatus(t, e.do(t, op, "PUT", fmt.Sprintf("/api/v1/probes/%d", p2.ID), body), 200)
	if !reflect.DeepEqual(e.ing.pushed, []int64{d2}) {
		t.Fatalf("pushes after update = %v; want [%d]", e.ing.pushed, d2)
	}
	wantError(t, e.do(t, op, "PUT", fmt.Sprintf("/api/v1/probes/%d", p2.ID), map[string]any{"name": "p", "kind": "tcp", "target": "h:1", "device_id": d1}), 400, "bad_request")
	e.ing.pushed = nil
	wantStatus(t, e.do(t, op, "DELETE", fmt.Sprintf("/api/v1/probes/%d", p1.ID), nil), 204)
	if !reflect.DeepEqual(e.ing.pushed, []int64{d1}) {
		t.Fatalf("pushes after delete = %v; want [%d]", e.ing.pushed, d1)
	}
}

func TestHubProbeChangesPushNoConfig(t *testing.T) {
	e := newEnv(t)
	op := e.actor(t, auth.RoleOperator)
	rec := e.do(t, op, "POST", "/api/v1/probes", map[string]any{"name": "ssh", "kind": "tcp", "target": "127.0.0.1:22"})
	wantStatus(t, rec, 201)
	p := decode[probeJSON](t, rec)
	path := fmt.Sprintf("/api/v1/probes/%d", p.ID)
	wantStatus(t, e.do(t, op, "PUT", path, map[string]any{"name": "ssh", "target": "127.0.0.1:2222"}), 200)
	wantStatus(t, e.do(t, op, "DELETE", path, nil), 204)
	if len(e.ing.pushed) != 0 {
		t.Fatalf("config pushes for a hub probe = %v; want none", e.ing.pushed)
	}
}
