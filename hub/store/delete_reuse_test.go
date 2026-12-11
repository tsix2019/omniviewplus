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
	if err := st.DeleteProbe(ctx, 9); !errors.Is(err, ErrNotFound) {
		t.Fatalf("delete missing probe: %v", err)
	}
	p, _ := st.GetStatusPage(ctx, pageID)
	if p.Items != items || p.UpdatedAt != 1000 {
		t.Fatalf("page changed by a failed delete: %+v", *p)
	}
}
