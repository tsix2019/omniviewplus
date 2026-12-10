package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"reflect"
	"testing"
)

func p5Device(t *testing.T, st *Store, name string) int64 {
	t.Helper()
	id, err := st.CreateDevice(context.Background(), name, "", "hash-"+name, "")
	if err != nil {
		t.Fatalf("create device: %v", err)
	}
	return id
}

func TestAlertLifecycle(t *testing.T) {
	st := p5Store(t)
	ctx := context.Background()
	dev := p5Device(t, st, "web-1")
	ruleID, val := int64(7), 93.5

	a := Alert{RuleID: &ruleID, DeviceID: dev, Key: fmt.Sprintf("rule:7:dev:%d:", dev), Kind: "metric", Severity: "warning",
		Title: "High CPU usage: web-1", Detail: "cpu.usage = 93.5 (threshold > 90 for 300s)", Value: &val, FiredAt: 1000, LastNotifiedAt: 1000}
	id, err := st.InsertAlert(ctx, &a)
	if err != nil {
		t.Fatalf("insert: %v", err)
	}
	if _, err := st.InsertAlert(ctx, &a); !errors.Is(err, ErrConflict) {
		t.Fatalf("second firing alert with the same key must violate alerts_firing as ErrConflict, got %v", err)
	}

	got, err := st.GetAlert(ctx, id)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	a.ID, a.DeviceName = id, "web-1"
	if !reflect.DeepEqual(*got, a) {
		t.Fatalf("round trip mismatch:\n got %+v\nwant %+v", *got, a)
	}

	firing, err := st.ListFiringAlerts(ctx)
	if err != nil || len(firing) != 1 || firing[0].ID != id || firing[0].DeviceName != "web-1" {
		t.Fatalf("firing: %v %+v", err, firing)
	}

	if err := st.SetAlertNotified(ctx, id, 2000); err != nil {
		t.Fatalf("notified: %v", err)
	}
	if err := st.AckAlert(ctx, id, "alice", 2500); err != nil {
		t.Fatalf("ack: %v", err)
	}
	if err := st.AckAlert(ctx, 999, "alice", 2500); !errors.Is(err, ErrNotFound) {
		t.Fatalf("ack missing: got %v", err)
	}
	if err := st.ResolveAlert(ctx, id, 3000); err != nil {
		t.Fatalf("resolve: %v", err)
	}
	if err := st.ResolveAlert(ctx, id, 4000); err != nil {
		t.Fatalf("resolve twice must be a no-op: %v", err)
	}
	if err := st.ResolveAlert(ctx, 999, 4000); err != nil {
		t.Fatalf("resolve missing must be a no-op: %v", err)
	}

	got, _ = st.GetAlert(ctx, id)
	if got.LastNotifiedAt != 2000 || got.AckedBy != "alice" || got.AckedAt == nil || *got.AckedAt != 2500 || got.ResolvedAt == nil || *got.ResolvedAt != 3000 {
		t.Fatalf("unexpected final alert: %+v", got)
	}
	firing, err = st.ListFiringAlerts(ctx)
	if err != nil || len(firing) != 0 || firing == nil {
		t.Fatalf("still firing or nil slice: %v %#v", err, firing)
	}
	// A resolved row frees the key for a new firing alert.
	if _, err := st.InsertAlert(ctx, &Alert{DeviceID: dev, Key: a.Key, Kind: "metric", Severity: "warning", Title: "t", Detail: "d", FiredAt: 5000}); err != nil {
		t.Fatalf("insert after resolve: %v", err)
	}
	if _, err := st.GetAlert(ctx, 999); !errors.Is(err, ErrNotFound) {
		t.Fatalf("get missing: got %v", err)
	}
}

func TestListAlertsFilterAndPaging(t *testing.T) {
	st := p5Store(t)
	ctx := context.Background()
	d1, d2 := p5Device(t, st, "a"), p5Device(t, st, "b")

	var ids []int64
	for i := 0; i < 5; i++ {
		dev := d1
		if i%2 == 1 {
			dev = d2
		}
		id, err := st.InsertAlert(ctx, &Alert{DeviceID: dev, Key: fmt.Sprintf("probe:%d", i), Kind: "probe", Severity: "warning", Title: "t", Detail: "d", FiredAt: int64(1000 + i)})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	_ = st.ResolveAlert(ctx, ids[0], 9000)
	_ = st.ResolveAlert(ctx, ids[1], 9000)

	page1, next, err := st.ListAlerts(ctx, AlertFilter{State: "all", Limit: 2})
	if err != nil || len(page1) != 2 || page1[0].ID != ids[4] || page1[1].ID != ids[3] || next != ids[3] {
		t.Fatalf("page1: %v %+v next=%d", err, page1, next)
	}
	page2, next, _ := st.ListAlerts(ctx, AlertFilter{State: "all", Limit: 2, BeforeID: next})
	if len(page2) != 2 || page2[0].ID != ids[2] || page2[1].ID != ids[1] || next != ids[1] {
		t.Fatalf("page2: %+v next=%d", page2, next)
	}
	page3, next, _ := st.ListAlerts(ctx, AlertFilter{State: "all", Limit: 2, BeforeID: next})
	if len(page3) != 1 || page3[0].ID != ids[0] || next != 0 {
		t.Fatalf("page3: %+v next=%d", page3, next)
	}

	firing, _, _ := st.ListAlerts(ctx, AlertFilter{State: "firing", Limit: 50})
	if len(firing) != 3 {
		t.Fatalf("firing: %+v", firing)
	}
	resolved, _, _ := st.ListAlerts(ctx, AlertFilter{State: "resolved", Limit: 50})
	if len(resolved) != 2 {
		t.Fatalf("resolved: %+v", resolved)
	}
	onD2, _, _ := st.ListAlerts(ctx, AlertFilter{State: "all", DeviceID: d2, Limit: 50})
	if len(onD2) != 2 || onD2[0].DeviceName != "b" {
		t.Fatalf("device filter: %+v", onD2)
	}

	empty, next, err := st.ListAlerts(ctx, AlertFilter{State: "all", DeviceID: 999, Limit: 5})
	if err != nil || empty == nil || len(empty) != 0 || next != 0 {
		t.Fatalf("empty page must be non-nil: %v %#v next=%d", err, empty, next)
	}
}

func TestListAlertsRejectsNonPositiveLimit(t *testing.T) {
	st := p5Store(t)
	ctx := context.Background()
	dev := p5Device(t, st, "a")
	if _, err := st.InsertAlert(ctx, &Alert{DeviceID: dev, Key: "k", Kind: "probe", Severity: "warning", Title: "t", Detail: "d", FiredAt: 1}); err != nil {
		t.Fatal(err)
	}
	for _, limit := range []int{0, -1} {
		items, next, err := st.ListAlerts(ctx, AlertFilter{State: "all", Limit: limit})
		if err == nil || items != nil || next != 0 {
			t.Fatalf("limit %d: want error, got items=%v next=%d err=%v", limit, items, next, err)
		}
	}
}

func TestRecentProbeOK(t *testing.T) {
	st := p5Store(t)
	ctx := context.Background()
	err := st.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO probe_results_raw(probe_id,ts,ok,latency_ms,detail) VALUES
			(1,100,1,5,''), (1,200,0,0,'refused'), (1,300,0,0,'refused'), (2,150,1,3,'')`)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	got, err := st.RecentProbeOK(ctx, 1, 2)
	if err != nil || !reflect.DeepEqual(got, []bool{false, false}) {
		t.Fatalf("got %v %v", got, err)
	}
	got, _ = st.RecentProbeOK(ctx, 1, 5)
	if !reflect.DeepEqual(got, []bool{false, false, true}) {
		t.Fatalf("got %v", got)
	}
	got, _ = st.RecentProbeOK(ctx, 3, 3)
	if got == nil || len(got) != 0 {
		t.Fatalf("got %#v", got)
	}
}
