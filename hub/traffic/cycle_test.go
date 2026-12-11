package traffic

import (
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/store"
)

func mustMS(t *testing.T, s string) int64 {
	t.Helper()
	tm, err := time.Parse(time.RFC3339, s)
	if err != nil {
		t.Fatal(err)
	}
	return tm.UnixMilli()
}

func fmtMS(ms int64) string { return time.UnixMilli(ms).UTC().Format(time.RFC3339) }

func TestCycleBounds(t *testing.T) {
	anchor := mustMS(t, "2027-01-01T00:00:00Z")
	monthly := func(day int, tz string) store.TrafficPlan {
		return store.TrafficPlan{CycleKind: "monthly", CycleDay: day, TZ: tz}
	}
	cases := []struct {
		name  string
		plan  store.TrafficPlan
		now   string
		start string
		end   string // "" = no scheduled end
	}{
		{"monthly day 1 utc", monthly(1, "UTC"), "2027-03-15T12:00:00Z", "2027-03-01T00:00:00Z", "2027-04-01T00:00:00Z"},
		{"monthly exactly on boundary", monthly(1, "UTC"), "2027-03-01T00:00:00Z", "2027-03-01T00:00:00Z", "2027-04-01T00:00:00Z"},
		{"monthly one ms before boundary", monthly(1, "UTC"), "2027-02-28T23:59:59.999Z", "2027-02-01T00:00:00Z", "2027-03-01T00:00:00Z"},
		{"day 31 before clamped february start", monthly(31, "UTC"), "2027-02-10T00:00:00Z", "2027-01-31T00:00:00Z", "2027-02-28T00:00:00Z"},
		{"day 31 on clamped february start", monthly(31, "UTC"), "2027-02-28T00:00:00Z", "2027-02-28T00:00:00Z", "2027-03-31T00:00:00Z"},
		{"day 31 leap year", monthly(31, "UTC"), "2028-02-29T10:00:00Z", "2028-02-29T00:00:00Z", "2028-03-31T00:00:00Z"},
		{"day 30 after clamped february", monthly(30, "UTC"), "2027-03-10T00:00:00Z", "2027-02-28T00:00:00Z", "2027-03-30T00:00:00Z"},
		{"year wrap backwards", monthly(15, "UTC"), "2027-01-05T00:00:00Z", "2026-12-15T00:00:00Z", "2027-01-15T00:00:00Z"},
		{"year wrap forwards", monthly(15, "UTC"), "2026-12-20T00:00:00Z", "2026-12-15T00:00:00Z", "2027-01-15T00:00:00Z"},
		{"shanghai after local midnight", monthly(1, "Asia/Shanghai"), "2027-02-28T16:30:00Z", "2027-02-28T16:00:00Z", "2027-03-31T16:00:00Z"},
		{"shanghai before local midnight", monthly(1, "Asia/Shanghai"), "2027-02-28T15:59:00Z", "2027-01-31T16:00:00Z", "2027-02-28T16:00:00Z"},
		{"new york across dst change", monthly(1, "America/New_York"), "2027-03-20T12:00:00Z", "2027-03-01T05:00:00Z", "2027-04-01T04:00:00Z"},
		// DST starts at local midnight on 2023-10-01, so the cycle starts at
		// 23:00 of 30 September (UTC-4); it still ends on 1 November.
		{"asuncion dst skips the boundary midnight", monthly(1, "America/Asuncion"), "2023-10-15T12:00:00Z", "2023-10-01T03:00:00Z", "2023-11-01T03:00:00Z"},
		// 03:30Z is still 30 September locally (23:30 -04), but already after
		// the boundary time.Date chose for 1 October.
		{"asuncion between the boundary and the transition", monthly(1, "America/Asuncion"), "2023-10-01T03:30:00Z", "2023-10-01T03:00:00Z", "2023-11-01T03:00:00Z"},
		{"asuncion cycle before the skipped midnight", monthly(1, "America/Asuncion"), "2023-09-15T12:00:00Z", "2023-09-01T04:00:00Z", "2023-10-01T03:00:00Z"},
		{"unknown tz falls back to utc", monthly(1, "Mars/Olympus"), "2027-03-15T12:00:00Z", "2027-03-01T00:00:00Z", "2027-04-01T00:00:00Z"},
		{"cycle day 0 treated as 1", monthly(0, "UTC"), "2027-03-15T12:00:00Z", "2027-03-01T00:00:00Z", "2027-04-01T00:00:00Z"},
		{"days mid cycle", store.TrafficPlan{CycleKind: "days", CycleDays: 30, AnchorAt: anchor}, "2027-03-05T00:00:00Z", "2027-03-02T00:00:00Z", "2027-04-01T00:00:00Z"},
		{"days exactly on boundary", store.TrafficPlan{CycleKind: "days", CycleDays: 30, AnchorAt: anchor}, "2027-01-31T00:00:00Z", "2027-01-31T00:00:00Z", "2027-03-02T00:00:00Z"},
		{"days before anchor", store.TrafficPlan{CycleKind: "days", CycleDays: 30, AnchorAt: anchor}, "2026-12-25T00:00:00Z", "2027-01-01T00:00:00Z", "2027-01-31T00:00:00Z"},
		{"days zero length treated as 30", store.TrafficPlan{CycleKind: "days", CycleDays: 0, AnchorAt: anchor}, "2027-01-10T00:00:00Z", "2027-01-01T00:00:00Z", "2027-01-31T00:00:00Z"},
		{"manual", store.TrafficPlan{CycleKind: "manual", AnchorAt: anchor}, "2029-06-01T00:00:00Z", "2027-01-01T00:00:00Z", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			now := mustMS(t, c.now)
			if got := fmtMS(CycleStartMS(&c.plan, now)); got != c.start {
				t.Errorf("start = %s, want %s", got, c.start)
			}
			end, ok := CycleEndMS(&c.plan, now)
			if c.end == "" {
				if ok {
					t.Errorf("end = %s, want none", fmtMS(end))
				}
				return
			}
			if !ok || fmtMS(end) != c.end {
				t.Errorf("end = (%s, %v), want %s", fmtMS(end), ok, c.end)
			}
		})
	}
}
