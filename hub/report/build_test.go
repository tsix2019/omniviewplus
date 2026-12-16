package report

import (
	"context"
	"encoding/json"
	"reflect"
	"strconv"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/store"
)

func f64(v float64) *float64 { return &v }

// wantGlobal is the hand-worked example of Task 9 for the global scope.
func wantGlobal(f fixture) *Doc {
	return &Doc{
		Version: DocVersion, ReportID: 7, Name: "Weekly ops", Period: "weekly", TZ: "UTC", Locale: "en",
		ScopeType: "global", ScopeValue: "",
		PeriodStart: f.start, PeriodEnd: f.end, PrevStart: f.prev, GeneratedAt: f.now.UnixMilli(),
		DeviceCount: 3,
		Availability: []AvailabilityRow{
			{DeviceID: f.web, DeviceName: "web-1", Percent: 96.42}, // floored like the status page (preflight C1)
			{DeviceID: f.db, DeviceName: "db-1", Percent: 100},
		},
		Alerts: AlertSummary{Total: 5, Critical: 1, Warning: 3, Info: 1, TopDevices: []AlertDeviceRow{
			{DeviceID: f.web, DeviceName: "web-1", Total: 3, Critical: 1, Warning: 2},
			{DeviceID: f.db, DeviceName: "db-1", Total: 1, Info: 1},
		}},
		Resources: []ResourceRow{
			{DeviceID: f.db, DeviceName: "db-1", Disk: Stat{Avg: f64(88.48), Peak: f64(89.96)}},
			{DeviceID: f.web, DeviceName: "web-1",
				CPU:  Stat{Avg: f64(25), Peak: f64(50), AvgChange: f64(5), PeakChange: f64(20)},
				Mem:  Stat{Avg: f64(33.37), Peak: f64(36)},
				Disk: Stat{Avg: f64(81), Peak: f64(90), AvgChange: f64(2), PeakChange: f64(10)}},
		},
		DiskForecasts: []ForecastRow{{DeviceID: f.db, DeviceName: "db-1", Mount: "/var", Days: 10}},
		Expiring: []ExpiryRow{
			{ProbeID: 12, Name: "example.com", Kind: "domain", DaysLeft: 3},
			{ProbeID: 13, Name: "edge cert", Kind: "tls", DeviceID: f.edge, DeviceName: "edge-1", DaysLeft: 5},
			{ProbeID: 10, Name: "db cert", Kind: "tls", DeviceID: f.db, DeviceName: "db-1", DaysLeft: 12.3},
		},
		Traffic: []TrafficRow{{DeviceID: f.db, DeviceName: "db-1", CycleStart: f.end, UsedBytes: 429496729600,
			QuotaBytes: 1099511627776, Percent: f64(39.06)}},
	}
}

func weeklyUTC() Schedule {
	return Schedule{Period: "weekly", Weekday: 1, Day: 1, Minute: 540, Loc: time.UTC}
}

func showDoc(d *Doc) string {
	b, _ := json.MarshalIndent(d, "", "  ")
	return string(b)
}

func TestBuildHandWorkedExample(t *testing.T) {
	st := openStore(t)
	f := seedFixture(t, st)
	r := &store.Report{ID: 7, Name: "Weekly ops", Period: "weekly", TZ: "UTC", Locale: "en", ScopeType: "global"}
	p := weeklyUTC().PeriodBefore(f.now)
	if p.Start.UnixMilli() != f.start || p.End.UnixMilli() != f.end || p.PrevStart.UnixMilli() != f.prev {
		t.Fatalf("period = %+v", p)
	}
	got, err := Build(context.Background(), st, r, p, f.now)
	if err != nil {
		t.Fatal(err)
	}
	if want := wantGlobal(f); !reflect.DeepEqual(got, want) {
		t.Fatalf("doc =\n%s\nwant\n%s", showDoc(got), showDoc(want))
	}
}

func TestBuildScopes(t *testing.T) {
	st := openStore(t)
	f := seedFixture(t, st)
	p := weeklyUTC().PeriodBefore(f.now)

	// Group "prod" holds web-1 and db-1: the hub's own alert and probe and
	// edge-1's certificate are left out.
	r := &store.Report{ID: 7, Name: "Weekly ops", Period: "weekly", TZ: "UTC", Locale: "en", ScopeType: "group", ScopeValue: "prod"}
	got, err := Build(context.Background(), st, r, p, f.now)
	if err != nil {
		t.Fatal(err)
	}
	want := wantGlobal(f)
	want.ScopeType, want.ScopeValue, want.ScopeName, want.DeviceCount = "group", "prod", "prod", 2
	want.Alerts.Total, want.Alerts.Warning = 4, 2
	want.Expiring = want.Expiring[2:]
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("group doc =\n%s\nwant\n%s", showDoc(got), showDoc(want))
	}

	// A single device.
	r = &store.Report{ID: 7, Name: "Weekly ops", Period: "weekly", TZ: "UTC", Locale: "en", ScopeType: "device",
		ScopeValue: strconv.FormatInt(f.web, 10)}
	got, err = Build(context.Background(), st, r, p, f.now)
	if err != nil {
		t.Fatal(err)
	}
	if got.DeviceCount != 1 || got.ScopeName != "web-1" || len(got.Availability) != 1 || got.Alerts.Total != 3 || len(got.Resources) != 1 ||
		got.Resources[0].DeviceID != f.web || len(got.DiskForecasts) != 0 || len(got.Expiring) != 0 || len(got.Traffic) != 0 {
		t.Fatalf("device doc =\n%s", showDoc(got))
	}

	// A group without devices still produces a complete, empty document.
	r = &store.Report{ID: 7, Name: "Weekly ops", Period: "weekly", TZ: "UTC", Locale: "en", ScopeType: "group", ScopeValue: "nobody"}
	got, err = Build(context.Background(), st, r, p, f.now)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(got)
	var generic map[string]any
	if err := json.Unmarshal(raw, &generic); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"availability", "resources", "disk_forecasts", "expiring", "traffic"} {
		if list, ok := generic[key].([]any); !ok || len(list) != 0 {
			t.Errorf("%s = %v, want []", key, generic[key])
		}
	}
	if top, ok := generic["alerts"].(map[string]any)["top_devices"].([]any); !ok || len(top) != 0 {
		t.Errorf("alerts.top_devices = %v, want []", generic["alerts"])
	}
}

// TestBuildMonthly checks a calendar-month period: it contains both
// fixture weeks and compares against January, which has no data.
func TestBuildMonthly(t *testing.T) {
	st := openStore(t)
	f := seedFixture(t, st)
	r := &store.Report{ID: 7, Name: "Monthly ops", Period: "monthly", TZ: "UTC", Locale: "en", ScopeType: "global"}
	sch := Schedule{Period: "monthly", Day: 1, Minute: 540, Loc: time.UTC}
	p := sch.PeriodBefore(f.now) // February 2027; both test weeks lie inside it
	got, err := Build(context.Background(), st, r, p, f.now)
	if err != nil {
		t.Fatal(err)
	}
	if got.PeriodStart != time.Date(2027, 2, 1, 0, 0, 0, 0, time.UTC).UnixMilli() || got.PeriodEnd != f.end {
		t.Fatalf("period = [%d, %d)", got.PeriodStart, got.PeriodEnd)
	}
	// web-1's CPU: the six points of both weeks, mean (20+20+10+20+30+40)/6 = 23.33, peak 50, nothing in January.
	var web *ResourceRow
	for i := range got.Resources {
		if got.Resources[i].DeviceID == f.web {
			web = &got.Resources[i]
		}
	}
	if web == nil || *web.CPU.Avg != 23.33 || *web.CPU.Peak != 50 || web.CPU.AvgChange != nil {
		t.Fatalf("monthly resources =\n%s", showDoc(got))
	}
	// The week before also holds one warning of web-1.
	if got.Alerts.Total != 6 || got.Alerts.Warning != 4 {
		t.Fatalf("monthly alerts = %+v", got.Alerts)
	}
}
