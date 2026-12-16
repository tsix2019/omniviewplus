package store

import (
	"context"
	"errors"
	"testing"
)

// Devices and probes have INTEGER PRIMARY KEY ids without AUTOINCREMENT, so
// SQLite hands the id of the newest deleted row to the next insert. A status
// page item or a device-scoped alert rule that outlived the delete would then
// apply to an object nobody picked (decision D19).

func TestDeleteDevicePrunesStatusPageItemsAndRules(t *testing.T) {
	st, clk := openDisplayStore(t)
	ctx := context.Background()
	displayExec(t, st, `INSERT INTO devices(id, name, token_hash, created_at) VALUES (1, 'keep', 'h1', 1), (2, 'gone', 'h2', 1)`)
	displayExec(t, st, `INSERT INTO probes(id, device_id, name, kind, target, runner, created_at) VALUES
		(7, 2,    'on gone', 'tcp',  'h:1',                  'agent', 1),
		(8, NULL, 'hub',     'http', 'https://example.test', 'hub',   1)`)
	displayExec(t, st, `INSERT INTO alert_rules(id, name, scope_type, scope_value, kind, created_at) VALUES
		(1, 'gone offline', 'device', '2', 'offline', 1),
		(2, 'keep offline', 'device', '1', 'offline', 1),
		(3, 'all',          'global', '',  'offline', 1),
		(4, 'group two',    'group',  '2', 'offline', 1)`)

	items := `[{"type":"heading","id":0,"name":"Core"},{"type":"device","id":1,"name":"Keep"},` +
		`{"type":"device","id":2,"name":"Gone"},{"type":"probe","id":7,"name":"Gone probe"},` +
		`{"type":"probe","id":2,"name":"Probe two"},{"type":"probe","id":8,"name":"Hub"}]`
	pageID, err := st.CreateStatusPage(ctx, &StatusPage{Slug: "a", Title: "A", Items: items, Theme: "auto"}, 1000)
	if err != nil {
		t.Fatal(err)
	}
	untouched := `[{"type":"device","id":1,"name":"Keep"}]`
	otherID, err := st.CreateStatusPage(ctx, &StatusPage{Slug: "b", Title: "B", Items: untouched, Theme: "auto"}, 1000)
	if err != nil {
		t.Fatal(err)
	}

	if err := st.DeleteDevice(ctx, 2); err != nil {
		t.Fatalf("delete device: %v", err)
	}

	// The device and its probe (gone through ON DELETE CASCADE) leave the
	// page; a probe that merely shares the device's id number stays.
	want := `[{"type":"heading","id":0,"name":"Core"},{"type":"device","id":1,"name":"Keep"},` +
		`{"type":"probe","id":2,"name":"Probe two"},{"type":"probe","id":8,"name":"Hub"}]`
	p, err := st.GetStatusPage(ctx, pageID)
	if err != nil {
		t.Fatal(err)
	}
	if p.Items != want {
		t.Fatalf("items after delete:\n got %s\nwant %s", p.Items, want)
	}
	if p.UpdatedAt != clk.Now().UnixMilli() {
		t.Errorf("updated_at = %d, want the store clock %d", p.UpdatedAt, clk.Now().UnixMilli())
	}
	other, err := st.GetStatusPage(ctx, otherID)
	if err != nil {
		t.Fatal(err)
	}
	if other.Items != untouched || other.UpdatedAt != 1000 {
		t.Errorf("page without the device changed: %+v", *other)
	}

	if n := queryInt(t, st, `SELECT COUNT(*) FROM alert_rules WHERE scope_type = 'device' AND scope_value = '2'`); n != 0 {
		t.Errorf("%d device-scoped rules of the deleted device survive", n)
	}
	if n := queryInt(t, st, `SELECT COUNT(*) FROM alert_rules WHERE id IN (2, 3, 4)`); n != 3 {
		t.Errorf("rules of other scopes: %d of 3 left", n)
	}

	// A new device takes the freed id and must not inherit page or rules.
	displayExec(t, st, `INSERT INTO devices(name, token_hash, created_at) VALUES ('new', 'h3', 2)`)
	if id := queryInt(t, st, `SELECT id FROM devices WHERE name = 'new'`); id != 2 {
		t.Fatalf("new device id = %d, want the reused id 2", id)
	}
	if n := queryInt(t, st, `SELECT COUNT(*) FROM alert_rules WHERE scope_type = 'device' AND scope_value = '2'`); n != 0 {
		t.Errorf("the new device inherits %d rules", n)
	}
	p, _ = st.GetStatusPage(ctx, pageID)
	if p.Items != want {
		t.Errorf("the new device appears on the page: %s", p.Items)
	}
}

func TestDeleteProbePrunesStatusPageItems(t *testing.T) {
	st, clk := openDisplayStore(t)
	ctx := context.Background()
	displayExec(t, st, `INSERT INTO devices(id, name, token_hash, created_at) VALUES (5, 'edge', 'h5', 1)`)
	displayExec(t, st, `INSERT INTO probes(id, device_id, name, kind, target, runner, created_at) VALUES
		(4, 5,    'four', 'tcp',  'h:1',                  'agent', 1),
		(5, NULL, 'five', 'http', 'https://example.test', 'hub',   1)`)
	items := `[{"type":"probe","id":4,"name":"Four"},{"type":"probe","id":5,"name":"Five"},{"type":"device","id":5,"name":"Edge"}]`
	pageID, err := st.CreateStatusPage(ctx, &StatusPage{Slug: "a", Title: "A", Items: items, Theme: "auto", Published: true}, 1000)
	if err != nil {
		t.Fatal(err)
	}

	if err := st.DeleteProbe(ctx, 5); err != nil {
		t.Fatalf("delete probe: %v", err)
	}
	want := `[{"type":"probe","id":4,"name":"Four"},{"type":"device","id":5,"name":"Edge"}]`
	p, err := st.GetStatusPage(ctx, pageID)
	if err != nil {
		t.Fatal(err)
	}
	if p.Items != want || p.UpdatedAt != clk.Now().UnixMilli() || !p.Published {
		t.Fatalf("page after delete: %+v, want items %s", *p, want)
	}

	id, err := st.CreateProbe(ctx, Probe{DeviceID: 5, Name: "new", Kind: "tcp", Target: "h:2",
		IntervalSec: 60, TimeoutSec: 5, Severity: "warning", Enabled: true}, 2)
	if err != nil {
		t.Fatal(err)
	}
	if id != 5 {
		t.Fatalf("new probe id = %d, want the reused id 5", id)
	}
	p, _ = st.GetStatusPage(ctx, pageID)
	if p.Items != want {
		t.Errorf("the new probe appears on the page: %s", p.Items)
	}
}

// A delete that fails (the object does not exist) leaves every page as is.
func TestFailedDeleteKeepsStatusPageItems(t *testing.T) {
	st, _ := openDisplayStore(t)
	ctx := context.Background()
	items := `[{"type":"device","id":9,"name":"Nine"},{"type":"probe","id":9,"name":"Nine"}]`
	pageID, err := st.CreateStatusPage(ctx, &StatusPage{Slug: "a", Title: "A", Items: items, Theme: "auto"}, 1000)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.DeleteDevice(ctx, 9); !errors.Is(err, ErrNotFound) {
		t.Fatalf("delete missing device: %v", err)
	}
	displayExec(t, st, `INSERT INTO alerts(rule_id, device_id, key, kind, severity, title, detail, fired_at) VALUES
		(NULL, NULL, 'probe:9', 'probe', 'warning', 't', 'd', 100)`)
	if err := st.DeleteProbe(ctx, 9); !errors.Is(err, ErrNotFound) {
		t.Fatalf("delete missing probe: %v", err)
	}
	p, _ := st.GetStatusPage(ctx, pageID)
	if p.Items != items || p.UpdatedAt != 1000 {
		t.Fatalf("page changed by a failed delete: %+v", *p)
	}
	if n := queryInt(t, st, `SELECT COUNT(*) FROM alerts WHERE key = 'probe:9' AND resolved_at IS NULL`); n != 1 {
		t.Fatalf("a failed probe delete resolved its alert")
	}
}

// DeleteProbe resolves the probe's firing alert, so that a probe reusing the
// id does not start out with it. Agent probes and hub probes (no device, so
// no cascade) are both covered.
func TestDeleteProbeResolvesItsFiringAlert(t *testing.T) {
	st, clk := openDisplayStore(t)
	ctx := context.Background()
	displayExec(t, st, `INSERT INTO devices(id, name, token_hash, created_at) VALUES (5, 'edge', 'h5', 1)`)
	displayExec(t, st, `INSERT INTO probes(id, device_id, name, kind, target, runner, created_at) VALUES
		(3, NULL, 'keep',  'http', 'https://keep.example.test', 'hub',   1),
		(4, 5,    'agent', 'tcp',  'h:1',                       'agent', 1),
		(5, NULL, 'hub',   'http', 'https://hub.example.test',  'hub',   1)`)
	displayExec(t, st, `INSERT INTO alerts(id, rule_id, device_id, key, kind, severity, title, detail, fired_at, resolved_at) VALUES
		(1, NULL, NULL, 'probe:3', 'probe', 'warning', 't', 'd', 100, NULL),
		(2, NULL, 5,    'probe:4', 'probe', 'warning', 't', 'd', 100, NULL),
		(3, NULL, NULL, 'probe:5', 'probe', 'warning', 't', 'd', 100, NULL),
		(4, NULL, NULL, 'probe:5', 'probe', 'warning', 't', 'd', 10,  50),
		(5, NULL, NULL, 'probe:55', 'probe', 'warning', 't', 'd', 100, NULL)`)

	for _, id := range []int64{4, 5} {
		if err := st.DeleteProbe(ctx, id); err != nil {
			t.Fatalf("delete probe %d: %v", id, err)
		}
	}
	now := clk.Now().UnixMilli()
	want := map[int64]int64{1: 0, 2: now, 3: now, 4: 50, 5: 0} // alert id -> resolved_at (0: firing)
	for id, at := range want {
		if got := queryInt(t, st, `SELECT COALESCE(resolved_at, 0) FROM alerts WHERE id = ?`, id); got != at {
			t.Errorf("alert %d resolved_at = %d, want %d", id, got, at)
		}
	}

	// Both freed ids are handed out again, lowest first.
	for _, reused := range []int64{4, 5} {
		id, err := st.CreateProbe(ctx, Probe{DeviceID: 5, Name: "new", Kind: "tcp", Target: "h:2",
			IntervalSec: 60, TimeoutSec: 5, Severity: "warning", Enabled: true}, 2)
		if err != nil {
			t.Fatal(err)
		}
		if id != reused {
			t.Fatalf("new probe id = %d, want the reused id %d", id, reused)
		}
		state, err := st.StatusProbeState(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if state.AlertFiring {
			t.Errorf("new probe %d inherits the deleted probe's firing alert", id)
		}
	}
}

// Items text that does not parse is left alone and does not block the
// delete; elements that are not items are kept; kept items stay byte for
// byte, even when their strings look like item separators or brackets or
// carry JSON escapes.
func TestPruneStatusPageItemsEdgeCases(t *testing.T) {
	st, _ := openDisplayStore(t)
	ctx := context.Background()
	displayExec(t, st, `INSERT INTO devices(id, name, token_hash, created_at) VALUES (1, 'keep', 'h1', 1), (2, 'gone', 'h2', 1)`)

	malformed := `[{"type":"device","id":2,"name":"Gone"}`
	tricky := `{"type":"device","id":1,"name":"a},{\"type\":\"device\",\"id\":2}] [b <\u202e"}`
	pages := map[string]struct{ items, want string }{
		"malformed": {malformed, malformed},
		"tricky": {
			`[` + tricky + `,{"type":"device","id":2,"name":"Gone"}]`,
			`[` + tricky + `]`,
		},
		"non-items": {`[1,"x",null,{"type":"device","id":2,"name":"Gone"}]`, `[1,"x",null]`},
		"emptied":   {`[{"type":"device","id":2,"name":"Gone"}]`, `[]`},
	}
	ids := map[string]int64{}
	for slug, pg := range pages {
		id, err := st.CreateStatusPage(ctx, &StatusPage{Slug: slug, Title: slug, Items: pg.items, Theme: "auto"}, 1000)
		if err != nil {
			t.Fatal(err)
		}
		ids[slug] = id
	}

	if err := st.DeleteDevice(ctx, 2); err != nil {
		t.Fatalf("delete device with a malformed page present: %v", err)
	}
	for slug, pg := range pages {
		p, err := st.GetStatusPage(ctx, ids[slug])
		if err != nil {
			t.Fatal(err)
		}
		if p.Items != pg.want {
			t.Errorf("%s: items\n got %s\nwant %s", slug, p.Items, pg.want)
		}
	}
	if p, _ := st.GetStatusPage(ctx, ids["malformed"]); p.UpdatedAt != 1000 {
		t.Errorf("malformed page was rewritten: updated_at = %d", p.UpdatedAt)
	}
}

// Deleting a device deletes the reports scoped to it, with their stored
// history (B2): a new device that takes the freed id must not silently become
// the subject of somebody's weekly report.
func TestDeleteDeviceDeletesItsReports(t *testing.T) {
	st, _ := openDisplayStore(t)
	ctx := context.Background()
	displayExec(t, st, `INSERT INTO devices(id, name, token_hash, created_at) VALUES (1, 'keep', 'h1', 1), (2, 'gone', 'h2', 1)`)
	displayExec(t, st, `INSERT INTO reports(id, name, period, scope_type, scope_value, created_at) VALUES
		(1, 'gone weekly',  'weekly',  'device', '2', 1),
		(2, 'keep weekly',  'weekly',  'device', '1', 1),
		(3, 'all',          'monthly', 'global', '',  1),
		(4, 'group two',    'weekly',  'group',  '2', 1),
		(5, 'gone monthly', 'monthly', 'device', '2', 1)`)
	for _, id := range []int64{1, 2, 4, 5} {
		if err := st.SaveReportDoc(ctx, id, 1000, `{}`); err != nil {
			t.Fatal(err)
		}
	}

	if err := st.DeleteDevice(ctx, 2); err != nil {
		t.Fatalf("delete device: %v", err)
	}
	if n := queryInt(t, st, `SELECT COUNT(*) FROM reports WHERE scope_type = 'device' AND scope_value = '2'`); n != 0 {
		t.Errorf("%d reports of the deleted device survive", n)
	}
	if n := queryInt(t, st, `SELECT COUNT(*) FROM reports WHERE id IN (2, 3, 4)`); n != 3 {
		t.Errorf("reports of other scopes: %d of 3 left", n)
	}
	for id, want := range map[int64]int{1: 0, 5: 0, 2: 1, 4: 1} {
		if docs, err := st.ListReportDocs(ctx, id); err != nil || len(docs) != want {
			t.Errorf("report %d: %d stored documents (%v), want %d", id, len(docs), err, want)
		}
	}

	// A new device takes the freed id and inherits no report.
	displayExec(t, st, `INSERT INTO devices(name, token_hash, created_at) VALUES ('new', 'h3', 2)`)
	if id := queryInt(t, st, `SELECT id FROM devices WHERE name = 'new'`); id != 2 {
		t.Fatalf("new device id = %d, want the reused id 2", id)
	}
	if n := queryInt(t, st, `SELECT COUNT(*) FROM reports WHERE scope_type = 'device' AND scope_value = '2'`); n != 0 {
		t.Errorf("the new device inherits %d reports", n)
	}
}
