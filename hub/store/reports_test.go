package store_test

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/clock"
)

func reportStore(t *testing.T) *store.Store {
	t.Helper()
	st, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "ovp.db"),
		clock.NewFake(time.Date(2027, 6, 1, 0, 0, 0, 0, time.UTC)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return st
}

// The table is checked on a fresh database and on a phase-1 database that
// went through every migration.
func TestReportsTableDefaultsAndChecks(t *testing.T) {
	for name, st := range map[string]*store.Store{"fresh": reportStore(t), "upgraded": openUpgraded(t)} {
		t.Run(name, func(t *testing.T) {
			if err := p502Exec(t, st, `INSERT INTO reports (name, period, scope_type, created_at) VALUES ('Weekly', 'weekly', 'global', 1)`); err != nil {
				t.Fatalf("minimal insert: %v", err)
			}
			var (
				id, weekday, day, minute, enabled int64
				tz, scopeValue, channels, loc     string
				lastSent                          *int64
			)
			if err := st.Reader().QueryRow(`SELECT id, send_weekday, send_day, send_minute, tz, scope_value, channel_ids, locale, enabled, last_sent_at FROM reports`).
				Scan(&id, &weekday, &day, &minute, &tz, &scopeValue, &channels, &loc, &enabled, &lastSent); err != nil {
				t.Fatal(err)
			}
			if id != 1 || weekday != 1 || day != 1 || minute != 540 || tz != "UTC" || scopeValue != "" || channels != "[]" || loc != "en" || enabled != 1 || lastSent != nil {
				t.Fatalf("defaults: id=%d weekday=%d day=%d minute=%d tz=%q scope_value=%q channel_ids=%q locale=%q enabled=%d last_sent_at=%v",
					id, weekday, day, minute, tz, scopeValue, channels, loc, enabled, lastSent)
			}
			for _, q := range []string{
				`INSERT INTO reports (name, period, scope_type, created_at) VALUES ('x', 'daily', 'global', 1)`,
				`INSERT INTO reports (name, period, scope_type, created_at) VALUES ('x', 'weekly', 'everything', 1)`,
			} {
				if err := p502Exec(t, st, q); err == nil {
					t.Errorf("accepted by the CHECK constraints: %s", q)
				}
			}
		})
	}
}

func TestReportCRUD(t *testing.T) {
	st := reportStore(t)
	ctx := context.Background()
	in := store.Report{
		Name: "Weekly ops", Period: "weekly", SendWeekday: 3, SendDay: 1, SendMinute: 510, TZ: "Asia/Shanghai",
		ScopeType: "group", ScopeValue: "prod", ChannelIDs: []int64{4, 2}, Locale: "zh-CN", Enabled: true, CreatedAt: 1000,
	}
	id, err := st.CreateReport(ctx, &in)
	if err != nil || id <= 0 {
		t.Fatalf("create: id=%d err=%v", id, err)
	}
	want := in
	want.ID = id
	got, err := st.GetReport(ctx, id)
	if err != nil || !reflect.DeepEqual(*got, want) {
		t.Fatalf("get = %+v (%v)\nwant %+v", got, err, want)
	}

	if err := st.SetReportSent(ctx, id, 5000, 400, 4000); err != nil {
		t.Fatal(err)
	}
	// Update replaces the editable fields and keeps last_sent_at and created_at.
	upd := store.Report{
		ID: id, Name: "Monthly", Period: "monthly", SendWeekday: 1, SendDay: 28, SendMinute: 0, TZ: "UTC",
		ScopeType: "global", ScopeValue: "", ChannelIDs: nil, Locale: "en", Enabled: false, CreatedAt: 999_999,
	}
	if err := st.UpdateReport(ctx, &upd); err != nil {
		t.Fatal(err)
	}
	got, err = st.GetReport(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != "Monthly" || got.Period != "monthly" || got.SendDay != 28 || got.SendMinute != 0 || got.TZ != "UTC" ||
		got.ScopeType != "global" || len(got.ChannelIDs) != 0 || got.Locale != "en" || got.Enabled ||
		got.CreatedAt != 1000 || got.LastSentAt == nil || *got.LastSentAt != 5000 ||
		got.LastPeriodStart == nil || *got.LastPeriodStart != 400 || got.LastPeriodEnd == nil || *got.LastPeriodEnd != 4000 {
		t.Fatalf("after update: %+v", got)
	}

	second, err := st.CreateReport(ctx, &store.Report{Name: "B", Period: "weekly", SendWeekday: 1, SendDay: 1, SendMinute: 540,
		TZ: "UTC", ScopeType: "global", Locale: "en", Enabled: true, CreatedAt: 2000})
	if err != nil {
		t.Fatal(err)
	}
	list, err := st.ListReports(ctx)
	if err != nil || len(list) != 2 || list[0].ID != id || list[1].ID != second || list[1].LastSentAt != nil || list[1].LastPeriodStart != nil || list[1].LastPeriodEnd != nil {
		t.Fatalf("list = %+v (%v)", list, err)
	}

	if err := st.DeleteReport(ctx, id); err != nil {
		t.Fatal(err)
	}
	for name, err := range map[string]error{
		"get":    func() error { _, err := st.GetReport(ctx, id); return err }(),
		"update": st.UpdateReport(ctx, &upd),
		"delete": st.DeleteReport(ctx, id),
		"sent":   st.SetReportSent(ctx, id, 1, 0, 1),
	} {
		if !errors.Is(err, store.ErrNotFound) {
			t.Errorf("%s of a deleted report: err = %v, want ErrNotFound", name, err)
		}
	}
}

func TestListReportsEmpty(t *testing.T) {
	list, err := reportStore(t).ListReports(context.Background())
	if err != nil || len(list) != 0 {
		t.Fatalf("list = %+v (%v), want empty", list, err)
	}
}

// A corrupt channel list is reported, never read as "every channel".
func TestReportCorruptChannelIDs(t *testing.T) {
	st := reportStore(t)
	if err := p502Exec(t, st, `INSERT INTO reports (id, name, period, scope_type, channel_ids, created_at) VALUES (1, 'x', 'weekly', 'global', '[1,', 1)`); err != nil {
		t.Fatal(err)
	}
	if r, err := st.GetReport(context.Background(), 1); err == nil {
		t.Fatalf("get = %+v, want an error", r)
	}
	if list, err := st.ListReports(context.Background()); err == nil {
		t.Fatalf("list = %+v, want an error", list)
	}
}

func TestReportDocsKeepTwelveNewest(t *testing.T) {
	st := reportStore(t)
	ctx := context.Background()
	// Force the ids 5 and 50: "report:5:" must not match the keys of report 50.
	if err := p502Exec(t, st, `INSERT INTO reports (id, name, period, scope_type, created_at) VALUES (5, 'five', 'weekly', 'global', 1), (50, 'fifty', 'weekly', 'global', 1)`); err != nil {
		t.Fatal(err)
	}

	// 14 periods saved out of order; 999 and 1000 check that the order is numeric, not lexical.
	starts := []int64{1000, 999, 3000, 2000, 5000, 4000, 7000, 6000, 9000, 8000, 11000, 10000, 13000, 12000}
	for _, ps := range starts {
		if err := st.SaveReportDoc(ctx, 5, ps, fmt.Sprintf(`{"period_start":%d}`, ps)); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.SaveReportDoc(ctx, 50, 999, `{"other":true}`); err != nil {
		t.Fatal(err)
	}
	// Saving the same period again replaces the document.
	if err := st.SaveReportDoc(ctx, 5, 13000, `{"period_start":13000,"v":2}`); err != nil {
		t.Fatal(err)
	}

	docs, err := st.ListReportDocs(ctx, 5)
	if err != nil {
		t.Fatal(err)
	}
	var got []int64
	for _, d := range docs {
		got = append(got, d.PeriodStart)
	}
	want := []int64{13000, 12000, 11000, 10000, 9000, 8000, 7000, 6000, 5000, 4000, 3000, 2000}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("kept periods = %v\nwant %v", got, want)
	}
	if docs[0].JSON != `{"period_start":13000,"v":2}` {
		t.Fatalf("newest document = %s", docs[0].JSON)
	}
	if other, err := st.ListReportDocs(ctx, 50); err != nil || len(other) != 1 || other[0].JSON != `{"other":true}` {
		t.Fatalf("report 50 lost its document: %+v (%v)", other, err)
	}
	var keys int
	if err := st.Reader().QueryRow(`SELECT COUNT(*) FROM settings WHERE key LIKE 'report:%'`).Scan(&keys); err != nil || keys != 13 {
		t.Fatalf("%d report keys in settings, want 13 (12 + 1)", keys)
	}

	// Deleting a report removes its history and nothing else.
	if err := st.DeleteReport(ctx, 5); err != nil {
		t.Fatal(err)
	}
	if err := st.Reader().QueryRow(`SELECT COUNT(*) FROM settings WHERE key LIKE 'report:%'`).Scan(&keys); err != nil || keys != 1 {
		t.Fatalf("%d report keys after deleting report 5, want 1", keys)
	}
	if docs, err := st.ListReportDocs(ctx, 5); err != nil || len(docs) != 0 {
		t.Fatalf("history of the deleted report = %+v (%v), want empty", docs, err)
	}
}

func TestAlertCountsFired(t *testing.T) {
	st := reportStore(t)
	ctx := context.Background()
	a, err := st.CreateDevice(ctx, "web-1", "", "hash-a", "")
	if err != nil {
		t.Fatal(err)
	}
	b, err := st.CreateDevice(ctx, "web-2", "", "hash-b", "")
	if err != nil {
		t.Fatal(err)
	}
	rows := []struct {
		dev   any // nil: an alert of a hub-run probe (device_id NULL)
		sev   string
		fired int64
	}{
		{a, "critical", 1000}, // from is inclusive
		{a, "critical", 1500},
		{a, "warning", 1999},
		{a, "warning", 2000}, // to is exclusive
		{a, "info", 999},
		{b, "info", 1200},
		{nil, "warning", 1700},
	}
	for i, r := range rows {
		if err := p502Exec(t, st, `INSERT INTO alerts (device_id, key, kind, severity, title, detail, fired_at, resolved_at)
			VALUES (?, ?, 'metric', ?, 't', 'd', ?, ?)`, r.dev, fmt.Sprintf("k%d", i), r.sev, r.fired, r.fired+1); err != nil {
			t.Fatal(err)
		}
	}
	got, err := st.AlertCountsFired(ctx, 1000, 2000)
	want := []store.AlertCount{
		{DeviceID: 0, Severity: "warning", N: 1},
		{DeviceID: a, Severity: "critical", N: 2},
		{DeviceID: a, Severity: "warning", N: 1},
		{DeviceID: b, Severity: "info", N: 1},
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("AlertCountsFired = %+v (%v)\nwant %+v", got, err, want)
	}
	if got, err := st.AlertCountsFired(ctx, 5000, 6000); err != nil || len(got) != 0 {
		t.Fatalf("empty range = %+v (%v)", got, err)
	}
}

// A document saved after its report was deleted (the scheduler racing an
// operator's delete) is refused, so the next report that reuses the id does
// not inherit it.
func TestSaveReportDocAfterDeleteIsRefused(t *testing.T) {
	st := reportStore(t)
	ctx := context.Background()
	r := store.Report{Name: "A", Period: "weekly", SendWeekday: 1, SendDay: 1, SendMinute: 540, TZ: "UTC",
		ScopeType: "device", ScopeValue: "1", Locale: "en", Enabled: true, CreatedAt: 1}
	id, err := st.CreateReport(ctx, &r)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.DeleteReport(ctx, id); err != nil {
		t.Fatal(err)
	}
	if err := st.SaveReportDoc(ctx, id, 1000, `{"late":true}`); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("save after delete: err = %v, want ErrNotFound", err)
	}
	var keys int
	if err := st.Reader().QueryRow(`SELECT COUNT(*) FROM settings WHERE key LIKE 'report:%'`).Scan(&keys); err != nil || keys != 0 {
		t.Fatalf("%d report keys after the refused save (%v), want 0", keys, err)
	}

	r.Name, r.ScopeValue = "B", "2"
	reused, err := st.CreateReport(ctx, &r)
	if err != nil || reused != id {
		t.Fatalf("new report id = %d (%v), want the reused id %d", reused, err, id)
	}
	if docs, err := st.ListReportDocs(ctx, reused); err != nil || len(docs) != 0 {
		t.Fatalf("history of the new report = %+v (%v), want empty", docs, err)
	}
}

// Pruning deletes the keys as they are stored: a key whose suffix parses as a
// number but is not written the canonical way is pruned too.
func TestReportDocsPruneByStoredKey(t *testing.T) {
	st := reportStore(t)
	ctx := context.Background()
	if err := p502Exec(t, st, `INSERT INTO reports (id, name, period, scope_type, created_at) VALUES (5, 'five', 'weekly', 'global', 1)`); err != nil {
		t.Fatal(err)
	}
	if err := p502Exec(t, st, `INSERT INTO settings (key, value) VALUES ('report:5:007', 'old'), ('report:5:+8', 'old')`); err != nil {
		t.Fatal(err)
	}
	for ps := int64(100); ps < 100+store.ReportHistoryKeep; ps++ {
		if err := st.SaveReportDoc(ctx, 5, ps, `{}`); err != nil {
			t.Fatal(err)
		}
	}
	var keys int
	if err := st.Reader().QueryRow(`SELECT COUNT(*) FROM settings WHERE key IN ('report:5:007', 'report:5:+8')`).Scan(&keys); err != nil || keys != 0 {
		t.Fatalf("%d non-canonical keys left (%v), want 0", keys, err)
	}
	if docs, err := st.ListReportDocs(ctx, 5); err != nil || len(docs) != store.ReportHistoryKeep || docs[len(docs)-1].PeriodStart != 100 {
		t.Fatalf("kept documents = %+v (%v)", docs, err)
	}
}

// Each scheduled send moves the period recorded before it to prev_period_*
// (phase 6 item 13); an edit keeps both periods.
func TestSetReportSentKeepsThePreviousPeriod(t *testing.T) {
	st := reportStore(t)
	ctx := context.Background()
	id, err := st.CreateReport(ctx, &store.Report{Name: "R", Period: "weekly", SendWeekday: 1, SendDay: 1, SendMinute: 540,
		TZ: "UTC", ScopeType: "global", Locale: "en", Enabled: true, CreatedAt: 1000})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SetReportSent(ctx, id, 5000, 400, 4000); err != nil {
		t.Fatal(err)
	}
	r, err := st.GetReport(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if r.PrevPeriodStart != nil || r.PrevPeriodEnd != nil {
		t.Fatalf("after the first send prev = %v, %v; want none", r.PrevPeriodStart, r.PrevPeriodEnd)
	}
	if err := st.SetReportSent(ctx, id, 9000, 4000, 8000); err != nil {
		t.Fatal(err)
	}
	check := func(when string) {
		t.Helper()
		r, err := st.GetReport(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if r.LastSentAt == nil || *r.LastSentAt != 9000 || r.LastPeriodStart == nil || *r.LastPeriodStart != 4000 ||
			r.LastPeriodEnd == nil || *r.LastPeriodEnd != 8000 || r.PrevPeriodStart == nil || *r.PrevPeriodStart != 400 ||
			r.PrevPeriodEnd == nil || *r.PrevPeriodEnd != 4000 {
			t.Fatalf("%s: %+v", when, r)
		}
	}
	check("after the second send")
	upd := store.Report{ID: id, Name: "R2", Period: "monthly", SendWeekday: 1, SendDay: 2, SendMinute: 600, TZ: "UTC",
		ScopeType: "global", Locale: "en", Enabled: true}
	if err := st.UpdateReport(ctx, &upd); err != nil {
		t.Fatal(err)
	}
	check("after an edit")
}
