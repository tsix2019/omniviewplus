package store

import (
	"context"
	"database/sql"
	"errors"
	"reflect"
	"testing"
	"time"
)

func TestAlertRuleCRUD(t *testing.T) {
	st := p5Store(t)
	ctx := context.Background()
	rec := 80.0

	r1 := AlertRule{Name: "High CPU usage", ScopeType: "global", Kind: "metric", Metric: "cpu.usage", Label: "", Op: ">",
		Threshold: 90, RecoverThreshold: &rec, DurationSec: 300, Severity: "warning", RepeatSec: 1800,
		ChannelIDs: []int64{3, 5}, Enabled: true, CreatedAt: 1000, EscalateAfterSec: 600, EscalateChannelIDs: []int64{5}}
	id1, err := st.CreateAlertRule(ctx, &r1)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	r2 := AlertRule{Name: "Device offline", ScopeType: "group", ScopeValue: "edge", Kind: "offline", Label: "*", Op: ">",
		Threshold: 90, Severity: "critical", Enabled: false, CreatedAt: 1001}
	id2, err := st.CreateAlertRule(ctx, &r2)
	if err != nil {
		t.Fatalf("create second: %v", err)
	}

	got, err := st.GetAlertRule(ctx, id1)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	r1.ID = id1
	if !reflect.DeepEqual(*got, r1) {
		t.Fatalf("round trip mismatch:\n got %+v\nwant %+v", *got, r1)
	}

	got2, _ := st.GetAlertRule(ctx, id2)
	if got2.RecoverThreshold != nil || got2.ChannelIDs == nil || len(got2.ChannelIDs) != 0 || got2.Enabled || got2.ScopeValue != "edge" {
		t.Fatalf("unexpected second rule: %+v", got2)
	}

	got.Threshold, got.RecoverThreshold, got.ChannelIDs, got.Enabled, got.CreatedAt = 95, nil, nil, false, 9999
	if err := st.UpdateAlertRule(ctx, got); err != nil {
		t.Fatalf("update: %v", err)
	}
	after, _ := st.GetAlertRule(ctx, id1)
	if after.Threshold != 95 || after.RecoverThreshold != nil || after.ChannelIDs == nil || len(after.ChannelIDs) != 0 || after.Enabled || after.CreatedAt != 1000 {
		t.Fatalf("unexpected after update: %+v", after)
	}
	if err := st.UpdateAlertRule(ctx, &AlertRule{ID: 999, Name: "x", ScopeType: "global", Kind: "offline", Label: "*", Op: ">", Severity: "info"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("update missing: got %v", err)
	}

	list, err := st.ListAlertRules(ctx)
	if err != nil || len(list) != 2 || list[0].ID != id1 || list[1].ID != id2 {
		t.Fatalf("list: %v %+v", err, list)
	}
	for _, r := range list {
		if r.ChannelIDs == nil {
			t.Fatalf("listed rule %d has nil ChannelIDs", r.ID)
		}
	}

	if err := st.DeleteAlertRule(ctx, id1); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := st.GetAlertRule(ctx, id1); !errors.Is(err, ErrNotFound) {
		t.Fatalf("get deleted: got %v", err)
	}
	if err := st.DeleteAlertRule(ctx, id1); !errors.Is(err, ErrNotFound) {
		t.Fatalf("delete twice: got %v", err)
	}
}

func TestListAlertRulesEmptyIsNonNil(t *testing.T) {
	st := p5Store(t)
	list, err := st.ListAlertRules(context.Background())
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if list == nil || len(list) != 0 {
		t.Fatalf("want non-nil empty slice, got %#v", list)
	}
}

// A corrupt channel_ids column must surface as an error: silently reading it as
// an empty list would widen "these channels" to "all channels".
func TestAlertRuleMalformedChannelIDs(t *testing.T) {
	st := p5Store(t)
	ctx := context.Background()
	id, err := st.CreateAlertRule(ctx, &AlertRule{Name: "r", ScopeType: "global", Kind: "offline", Label: "*", Op: ">",
		Severity: "info", ChannelIDs: []int64{1}, CreatedAt: 1})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if err := st.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `UPDATE alert_rules SET channel_ids=? WHERE id=?`, "{not json", id)
		return err
	}); err != nil {
		t.Fatalf("corrupt: %v", err)
	}
	if _, err := st.GetAlertRule(ctx, id); err == nil || errors.Is(err, ErrNotFound) {
		t.Fatalf("get: want decode error, got %v", err)
	}
	if list, err := st.ListAlertRules(ctx); err == nil {
		t.Fatalf("list: want decode error, got %+v", list)
	}
}

// Deleting a rule resolves its open alerts in the same transaction, matched
// by the "rule:<id>:" key prefix only: rule 30's alert and the alert of
// probe 3 stay open, as does an already resolved row's resolved_at.
func TestDeleteAlertRuleResolvesItsAlerts(t *testing.T) {
	st, clk := openTest(t)
	ctx := context.Background()
	dev, err := st.CreateDevice(ctx, "web-1", "", "hash-web-1", "")
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []int64{3, 30} {
		r := AlertRule{Name: "CPU", ScopeType: "global", Kind: "metric", Metric: "cpu.usage", Op: ">", Threshold: 90,
			Severity: "warning", Enabled: true, CreatedAt: t0}
		got, err := st.CreateAlertRule(ctx, &r)
		if err != nil {
			t.Fatal(err)
		}
		mustExec(t, st, `UPDATE alert_rules SET id=? WHERE id=?`, id, got)
	}
	three, thirty := int64(3), int64(30)
	earlier := t0 - 5000
	insert := func(rule *int64, key string, resolved *int64) int64 {
		t.Helper()
		id, err := st.InsertAlert(ctx, &Alert{RuleID: rule, DeviceID: dev, Key: key, Kind: "metric", Severity: "warning",
			Title: key, Detail: "d", FiredAt: t0 - 10_000, ResolvedAt: resolved})
		if err != nil {
			t.Fatalf("insert %s: %v", key, err)
		}
		return id
	}
	own := insert(&three, "rule:3:dev:1:", nil)
	ownLabel := insert(&three, "rule:3:dev:1:/var", nil)
	ownOld := insert(&three, "rule:3:dev:1:/tmp", &earlier)
	other := insert(&thirty, "rule:30:dev:1:", nil)
	probe := insert(nil, "probe:3", nil)

	clk.Advance(time.Minute)
	if err := st.DeleteAlertRule(ctx, 3); err != nil {
		t.Fatal(err)
	}
	now := clk.Now().UnixMilli()
	want := map[int64]*int64{own: &now, ownLabel: &now, ownOld: &earlier, other: nil, probe: nil}
	for id, w := range want {
		a, err := st.GetAlert(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if (a.ResolvedAt == nil) != (w == nil) || (w != nil && *a.ResolvedAt != *w) {
			t.Errorf("alert %s: resolved_at %v, want %v", a.Key, ptrVal(a.ResolvedAt), ptrVal(w))
		}
	}

	// A missing rule is ErrNotFound, and the transaction resolves nothing.
	seven := int64(7)
	stray := insert(&seven, "rule:7:dev:1:", nil)
	if err := st.DeleteAlertRule(ctx, 7); !errors.Is(err, ErrNotFound) {
		t.Fatalf("delete missing: %v", err)
	}
	if a, _ := st.GetAlert(ctx, stray); a.ResolvedAt != nil {
		t.Fatalf("deleting a missing rule resolved %s", a.Key)
	}
}

func ptrVal(p *int64) any {
	if p == nil {
		return nil
	}
	return *p
}
