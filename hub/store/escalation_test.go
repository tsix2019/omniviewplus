package store_test

import (
	"context"
	"database/sql"
	"reflect"
	"testing"

	"github.com/tsix2019/omniviewplus/hub/store"
)

func escExec(t *testing.T, st *store.Store, q string, args ...any) int64 {
	t.Helper()
	var id int64
	err := st.Write(context.Background(), func(tx *sql.Tx) error {
		res, err := tx.Exec(q, args...)
		if err != nil {
			return err
		}
		id, _ = res.LastInsertId()
		return nil
	})
	if err != nil {
		t.Fatalf("exec %q: %v", q, err)
	}
	return id
}

func TestEscalationQueries(t *testing.T) {
	ctx := context.Background()
	st, dev := newTrafficStore(t) // fresh store with one device named "vps-1"
	escExec(t, st, `UPDATE devices SET grp = 'edge' WHERE id = ?`, dev)

	// Remove whatever default rules the store or engine may have seeded.
	escExec(t, st, `DELETE FROM alert_rules`)
	r1 := escExec(t, st, `INSERT INTO alert_rules (name, scope_type, kind, metric, threshold, escalate_after_sec, escalate_channel_ids, created_at)
		VALUES ('a', 'global', 'metric', 'cpu.usage', 90, 600, '[7,8]', 1)`)
	r2 := escExec(t, st, `INSERT INTO alert_rules (name, scope_type, scope_value, kind, threshold, created_at)
		VALUES ('b', 'group', 'edge', 'probe', 3, 1)`)
	escExec(t, st, `INSERT INTO alert_rules (name, scope_type, kind, metric, enabled, escalate_after_sec, created_at)
		VALUES ('disabled', 'global', 'metric', 'mem.usage', 0, 60, 1)`)

	rules, err := st.ListEscalationRules(ctx)
	if err != nil {
		t.Fatal(err)
	}
	want := []store.EscalationRule{
		{ID: r1, ScopeType: "global", Kind: "metric", Metric: "cpu.usage", Threshold: 90, AfterSec: 600, ChannelIDs: []int64{7, 8}},
		{ID: r2, ScopeType: "group", ScopeValue: "edge", Kind: "probe", Threshold: 3, ChannelIDs: []int64{}},
	}
	if !reflect.DeepEqual(rules, want) {
		t.Fatalf("rules = %+v\nwant   %+v", rules, want)
	}

	insertAlert := func(key string, ruleID any, extraCols, extraVals string) int64 {
		return escExec(t, st, `INSERT INTO alerts (rule_id, device_id, "key", kind, severity, title, detail, fired_at`+extraCols+`)
			VALUES (?, ?, ?, 'metric', 'critical', 'CPU high', 'cpu.usage = 97', 1000`+extraVals+`)`, ruleID, dev, key)
	}
	open := insertAlert("k1", r1, "", "")
	noRule := insertAlert("k2", nil, "", "")
	insertAlert("k3", r1, ", resolved_at", ", 2000")
	insertAlert("k4", r1, ", acked_by, acked_at", ", 'op', 2000")
	early := insertAlert("k5", r1, ", escalated_at", ", 2000")
	// An alert without a device (raised for a probe the hub runs itself).
	noDevice := escExec(t, st, `INSERT INTO alerts (rule_id, device_id, "key", kind, severity, title, detail, fired_at)
		VALUES (?, NULL, 'k6', 'probe', 'warning', 'Probe down', 'timeout', 1500)`, r2)

	cands, err := st.ListEscalationCandidates(ctx)
	if err != nil {
		t.Fatal(err)
	}
	wantCands := []store.EscalationCandidate{
		{AlertID: open, RuleID: r1, DeviceID: dev, DeviceName: "vps-1", DeviceGroup: "edge", Key: "k1", Kind: "metric",
			Severity: "critical", Title: "CPU high", Detail: "cpu.usage = 97", FiredAt: 1000},
		{AlertID: noRule, RuleID: 0, DeviceID: dev, DeviceName: "vps-1", DeviceGroup: "edge", Key: "k2", Kind: "metric",
			Severity: "critical", Title: "CPU high", Detail: "cpu.usage = 97", FiredAt: 1000},
		{AlertID: noDevice, RuleID: r2, DeviceID: 0, DeviceName: "", DeviceGroup: "", Key: "k6", Kind: "probe",
			Severity: "warning", Title: "Probe down", Detail: "timeout", FiredAt: 1500},
	}
	if !reflect.DeepEqual(cands, wantCands) {
		t.Fatalf("candidates = %+v\nwant         %+v", cands, wantCands)
	}

	ok, err := st.MarkAlertEscalated(ctx, wantCands[0].Ref(), 5000)
	if err != nil || !ok {
		t.Fatalf("first mark = (%v, %v), want (true, nil)", ok, err)
	}
	ok, err = st.MarkAlertEscalated(ctx, wantCands[0].Ref(), 6000)
	if err != nil || ok {
		t.Fatalf("second mark = (%v, %v), want (false, nil)", ok, err)
	}
	var at int64
	if err := st.Reader().QueryRow(`SELECT escalated_at FROM alerts WHERE id = ?`, open).Scan(&at); err != nil || at != 5000 {
		t.Fatalf("escalated_at = %d (%v), want 5000", at, err)
	}
	// Acknowledged in the meantime: not marked.
	escExec(t, st, `UPDATE alerts SET acked_by = 'op', acked_at = 1 WHERE id = ?`, noRule)
	if ok, err := st.MarkAlertEscalated(ctx, wantCands[1].Ref(), 7000); err != nil || ok {
		t.Fatalf("mark of acked alert = (%v, %v), want (false, nil)", ok, err)
	}

	// escalated_at is read back with every alert.
	got, err := st.ListFiringAlerts(ctx)
	if err != nil {
		t.Fatal(err)
	}
	wantAt := map[int64]int64{open: 5000, early: 2000}
	for _, a := range got {
		want, escalated := wantAt[a.ID]
		switch {
		case escalated && (a.EscalatedAt == nil || *a.EscalatedAt != want):
			t.Errorf("alert %d: EscalatedAt = %v, want %d", a.ID, a.EscalatedAt, want)
		case !escalated && a.EscalatedAt != nil:
			t.Errorf("alert %d: EscalatedAt = %d, want nil", a.ID, *a.EscalatedAt)
		}
	}
}

// The escalation settings are columns of the rule: they are written and read
// with the rest of it, in the same statement.
func TestAlertRuleEscalationColumns(t *testing.T) {
	ctx := context.Background()
	st, _ := newTrafficStore(t)
	r := store.AlertRule{Name: "a", ScopeType: "global", Kind: "offline", Label: "*", Op: ">", Threshold: 60,
		Severity: "warning", Enabled: true, CreatedAt: 1, EscalateAfterSec: 900, EscalateChannelIDs: []int64{3}}
	id, err := st.CreateAlertRule(ctx, &r)
	if err != nil {
		t.Fatal(err)
	}
	got, err := st.GetAlertRule(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if got.EscalateAfterSec != 900 || !reflect.DeepEqual(got.EscalateChannelIDs, []int64{3}) {
		t.Fatalf("created rule escalation = (%d, %v), want (900, [3])", got.EscalateAfterSec, got.EscalateChannelIDs)
	}

	// A nil slice is stored as "[]", never as "null", and reads back as an empty slice.
	r.ID, r.EscalateAfterSec, r.EscalateChannelIDs = id, 0, nil
	if err := st.UpdateAlertRule(ctx, &r); err != nil {
		t.Fatal(err)
	}
	var raw string
	if err := st.Reader().QueryRow(`SELECT escalate_channel_ids FROM alert_rules WHERE id = ?`, id).Scan(&raw); err != nil || raw != "[]" {
		t.Fatalf("stored channel ids = %q (%v), want \"[]\"", raw, err)
	}
	rules, err := st.ListAlertRules(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range rules {
		if x.EscalateChannelIDs == nil {
			t.Errorf("rule %d: EscalateChannelIDs is nil, want an empty slice", x.ID)
		}
		if x.ID == id && (x.EscalateAfterSec != 0 || len(x.EscalateChannelIDs) != 0) {
			t.Errorf("updated rule escalation = (%d, %v), want (0, [])", x.EscalateAfterSec, x.EscalateChannelIDs)
		}
	}

	// A corrupt list must not read back as empty: empty means "all channels".
	escExec(t, st, `UPDATE alert_rules SET escalate_channel_ids = 'oops' WHERE id = ?`, id)
	if _, err := st.GetAlertRule(ctx, id); err == nil {
		t.Fatal("corrupt escalate_channel_ids read back without an error")
	}
}

// A corrupt escalate_channel_ids is reported, never read as "all channels";
// the other rules are listed as usual.
func TestEscalationRulesWithCorruptChannelList(t *testing.T) {
	ctx := context.Background()
	st, _ := newTrafficStore(t)
	escExec(t, st, `DELETE FROM alert_rules`)
	bad := escExec(t, st, `INSERT INTO alert_rules (name, scope_type, kind, escalate_after_sec, escalate_channel_ids, created_at)
		VALUES ('bad', 'global', 'offline', 60, 'not json', 1)`)
	good := escExec(t, st, `INSERT INTO alert_rules (name, scope_type, kind, escalate_after_sec, escalate_channel_ids, created_at)
		VALUES ('good', 'global', 'probe', 60, '[3]', 1)`)

	rules, err := st.ListEscalationRules(ctx)
	if err != nil {
		t.Fatal(err)
	}
	want := []store.EscalationRule{
		{ID: bad, ScopeType: "global", Kind: "offline", AfterSec: 60, ChannelIDs: []int64{}, BadChannelIDs: true},
		{ID: good, ScopeType: "global", Kind: "probe", AfterSec: 60, ChannelIDs: []int64{3}},
	}
	if !reflect.DeepEqual(rules, want) {
		t.Fatalf("rules = %+v\nwant   %+v", rules, want)
	}
}
