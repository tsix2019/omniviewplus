package report

import (
	"context"
	"testing"

	"github.com/tsix2019/omniviewplus/hub/store"
)

// TestBuildFollowsThePanel covers the cases where the report has to follow
// the panel rather than the stored rows: traffic of a cycle that has no
// usage row yet, disks that stopped reporting, unknown severities and
// uncleaned names.
func TestBuildFollowsThePanel(t *testing.T) {
	st := openStore(t)
	f := seedFixture(t, st)
	h := hourMS

	// web-1's latest usage row belongs to February; the panel shows March
	// (the cycle containing now) with nothing used. edge-1 has a plan but no
	// usage row at all.
	fxExec(t, st, `INSERT INTO traffic_plans (device_id, cycle_kind, anchor_at, quota_bytes, direction, updated_at)
		VALUES (?, 'monthly', 0, 1000, 'rx', 1)`, f.web)
	fxExec(t, st, `INSERT INTO traffic_usage (device_id, cycle_start, rx, tx) VALUES (?, ?, 500, 0)`, f.web, f.end-28*24*h)
	fxExec(t, st, `INSERT INTO traffic_plans (device_id, cycle_kind, anchor_at, quota_bytes, direction, updated_at)
		VALUES (?, 'monthly', 0, 0, 'both', 1)`, f.edge)

	// A disk that grows by one point a day but stopped reporting 25 hours
	// before the end of the period: the attention list skips it as stale.
	// old-1 never connected (last_seen 0), so, as on the status page, it has
	// no availability although it existed during the whole period.
	old, err := st.CreateDevice(context.Background(), "old-1", "prod", "hash-old-1", "")
	if err != nil {
		t.Fatal(err)
	}
	fxExec(t, st, `UPDATE devices SET created_at = ? WHERE id = ?`, f.start-28*24*h, old)
	sid := fxExec(t, st, `INSERT INTO series (device_id, metric, label, last_ts) VALUES (?, 'disk.usage', '/', ?)`, old, f.end-25*h)
	for k := int64(96); k >= 25; k-- {
		v := 90 - float64(k)/24
		fxExec(t, st, `INSERT INTO samples_1h (series_id, ts, avg, max, n) VALUES (?, ?, ?, ?, 60)`, sid, f.end-k*h, v, v)
	}

	// An alert with a severity the report does not know is left out.
	fxExec(t, st, `INSERT INTO alerts (device_id, "key", kind, severity, title, detail, fired_at, resolved_at)
		VALUES (?, 'odd', 'metric', 'page', 'title', 'detail', ?, ?)`, f.web, f.start+h, f.start+2*h)

	// A name with a bidi override is shown cleaned.
	fxExec(t, st, "UPDATE devices SET name = ? WHERE id = ?", "edge-\u202e1", f.edge)

	r := &store.Report{ID: 7, Name: "Weekly ops", Period: "weekly", TZ: "UTC", Locale: "en", ScopeType: "global"}
	got, err := Build(context.Background(), st, r, weeklyUTC().PeriodBefore(f.now), f.now)
	if err != nil {
		t.Fatal(err)
	}

	want := []TrafficRow{
		{DeviceID: f.db, DeviceName: "db-1", CycleStart: f.end, UsedBytes: 429496729600, QuotaBytes: 1099511627776, Percent: f64(39.06)},
		{DeviceID: f.edge, DeviceName: "edge-1", CycleStart: f.end},
		{DeviceID: f.web, DeviceName: "web-1", CycleStart: f.end, QuotaBytes: 1000, Percent: f64(0)},
	}
	if len(got.Traffic) != len(want) {
		t.Fatalf("traffic =\n%s", showDoc(got))
	}
	for i, w := range want {
		g := got.Traffic[i]
		if g.DeviceID != w.DeviceID || g.DeviceName != w.DeviceName || g.CycleStart != w.CycleStart || g.UsedBytes != w.UsedBytes ||
			g.QuotaBytes != w.QuotaBytes || (g.Percent == nil) != (w.Percent == nil) || (g.Percent != nil && *g.Percent != *w.Percent) {
			t.Fatalf("traffic[%d] = %+v, want %+v\n%s", i, g, w, showDoc(got))
		}
	}

	for _, row := range got.Availability {
		if row.DeviceID == old {
			t.Errorf("availability = %+v, want no row for the never-connected old-1", got.Availability)
		}
	}
	if len(got.Availability) != 2 {
		t.Errorf("availability = %+v, want web-1 and db-1", got.Availability)
	}
	if len(got.DiskForecasts) != 1 || got.DiskForecasts[0].DeviceID != f.db {
		t.Errorf("disk forecasts = %+v, want only db-1", got.DiskForecasts)
	}
	if got.Alerts.Total != 5 || got.Alerts.TopDevices[0].DeviceID != f.web || got.Alerts.TopDevices[0].Total != 3 {
		t.Errorf("alerts = %+v, want the unknown severity left out", got.Alerts)
	}
	if got.Expiring[1].DeviceName != "edge-1" {
		t.Errorf("expiring = %+v, want the cleaned name edge-1", got.Expiring)
	}
}
