package store

import (
	"context"
	"database/sql"
	"errors"
	"reflect"
	"testing"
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
