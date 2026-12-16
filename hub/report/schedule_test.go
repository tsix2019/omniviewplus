package report

import (
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/store"
)

func mustLoc(t *testing.T, name string) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation(name)
	if err != nil {
		t.Fatalf("load %s: %v (time/tzdata must be linked in)", name, err)
	}
	return loc
}

func TestLastDue(t *testing.T) {
	cases := []struct {
		name string
		s    Schedule
		tz   string
		now  int64 // Unix ms
		want int64
	}{
		// Shanghai, Mondays 09:00. 2027-03-01 is a Monday; 09:00 CST is 01:00 UTC.
		{"one minute early: last week's slot", Schedule{Period: "weekly", Weekday: 1, Minute: 540}, "Asia/Shanghai", 1803862800000 - 60_000, 1803258000000},
		{"exactly on time", Schedule{Period: "weekly", Weekday: 1, Minute: 540}, "Asia/Shanghai", 1803862800000, 1803862800000},
		{"three days later", Schedule{Period: "weekly", Weekday: 1, Minute: 540}, "Asia/Shanghai", 1803862800000 + 3*86_400_000, 1803862800000},

		// New York, Sundays 02:30. On 2027-03-14 the clocks jump from 02:00 to
		// 03:00: 02:30 does not exist and the slot moves to 03:30 EDT (07:30 UTC).
		{"spring gap: one second before the shifted slot", Schedule{Period: "weekly", Weekday: 7, Minute: 150}, "America/New_York", 1805009399000, 1804404600000},
		{"spring gap: at the shifted slot", Schedule{Period: "weekly", Weekday: 7, Minute: 150}, "America/New_York", 1805009400000, 1805009400000},

		// New York, Sundays 01:30. On 2027-11-07 01:30 happens twice; the first
		// one (EDT, 05:30 UTC) is the slot, and the second one does not produce another.
		{"autumn overlap: before the first 01:30", Schedule{Period: "weekly", Weekday: 7, Minute: 90}, "America/New_York", 1825565400000 - 1000, 1824960600000},
		{"autumn overlap: first 01:30", Schedule{Period: "weekly", Weekday: 7, Minute: 90}, "America/New_York", 1825565400000, 1825565400000},
		{"autumn overlap: second 01:30", Schedule{Period: "weekly", Weekday: 7, Minute: 90}, "America/New_York", 1825569000000, 1825565400000},

		// Berlin, Sundays 02:30: gap on 2027-03-28, overlap on 2027-10-31.
		{"Berlin gap", Schedule{Period: "weekly", Weekday: 7, Minute: 150}, "Europe/Berlin", 1806197400000, 1806197400000},
		{"Berlin overlap: second 02:30", Schedule{Period: "weekly", Weekday: 7, Minute: 150}, "Europe/Berlin", 1824946200000, 1824942600000},

		// Lord Howe Island moves its clocks by 30 minutes: 02:05 on 2027-10-03
		// does not exist and becomes 02:35 (+11:00).
		{"half-hour gap", Schedule{Period: "weekly", Weekday: 7, Minute: 125}, "Australia/Lord_Howe", 1822491300000, 1822491300000},
		{"half-hour gap: one second earlier", Schedule{Period: "weekly", Weekday: 7, Minute: 125}, "Australia/Lord_Howe", 1822491300000 - 1000, 1821886500000},

		// Monthly, New York.
		{"monthly: on the 1st", Schedule{Period: "monthly", Day: 1, Minute: 540}, "America/New_York", 1825074000000, 1825074000000},
		{"monthly: the 28th of February", Schedule{Period: "monthly", Day: 28, Minute: 540}, "America/New_York", 1803823200000, 1803823200000},
		{"monthly: one second before the 28th", Schedule{Period: "monthly", Day: 28, Minute: 540}, "America/New_York", 1803823200000 - 1000, 1801144800000},

		// UTC, Mondays 09:00, asked on Monday 2026-09-21 14:13:20 UTC.
		{"UTC", Schedule{Period: "weekly", Weekday: 1, Minute: 540}, "UTC", 1790000000000, 1789981200000},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			c.s.Loc = mustLoc(t, c.tz)
			got := c.s.LastDue(time.UnixMilli(c.now)).UnixMilli()
			if got != c.want {
				t.Fatalf("LastDue = %d (%s), want %d (%s)", got, time.UnixMilli(got).In(c.s.Loc),
					c.want, time.UnixMilli(c.want).In(c.s.Loc))
			}
		})
	}
}

func TestPeriodBefore(t *testing.T) {
	cases := []struct {
		name                 string
		period, tz           string
		at                   int64
		start, end, prevFrom int64
	}{
		// Sent Monday 2027-03-01 09:00 CST: covers Mon 02-22 00:00 to Mon 03-01 00:00 CST.
		{"weekly Shanghai", "weekly", "Asia/Shanghai", 1803862800000, 1803225600000, 1803830400000, 1802620800000},
		// A report sent on a Wednesday covers the same calendar week.
		{"weekly Shanghai, sent mid-week", "weekly", "Asia/Shanghai", 1803862800000 + 2*86_400_000, 1803225600000, 1803830400000, 1802620800000},
		// Sent Monday 2027-03-15 09:00 EDT: the week of 03-08 contains the
		// spring-forward night and is 167 hours long.
		{"weekly New York across the spring change", "weekly", "America/New_York", 1805115600000, 1804482000000, 1805083200000, 1803877200000},
		// Half-hour zone: periods start at 18:30 UTC.
		{"weekly Kolkata", "weekly", "Asia/Kolkata", 1803871800000, 1803234600000, 1803839400000, 1802629800000},
		// Sent 2027-11-01 09:00 EDT: covers October, measured in local midnights.
		{"monthly New York", "monthly", "America/New_York", 1825074000000, 1822363200000, 1825041600000, 1819771200000},
		// Sent 2027-02-28: still covers January, not February.
		{"monthly New York, sent on the 28th", "monthly", "America/New_York", 1803823200000, 1798779600000, 1801458000000, 1796101200000},
		// The harness clock of the route tests: Monday 2026-09-21 14:13:20 UTC.
		{"weekly UTC", "weekly", "UTC", 1790000000000, 1789344000000, 1789948800000, 1788739200000},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := Schedule{Period: c.period, Weekday: 1, Day: 1, Minute: 540, Loc: mustLoc(t, c.tz)}
			p := s.PeriodBefore(time.UnixMilli(c.at))
			if p.Start.UnixMilli() != c.start || p.End.UnixMilli() != c.end || p.PrevStart.UnixMilli() != c.prevFrom {
				t.Fatalf("period = [%d, %d) prev %d\n   want [%d, %d) prev %d",
					p.Start.UnixMilli(), p.End.UnixMilli(), p.PrevStart.UnixMilli(), c.start, c.end, c.prevFrom)
			}
		})
	}
	// The week with the spring change really is one hour short.
	s := Schedule{Period: "weekly", Weekday: 1, Minute: 540, Loc: mustLoc(t, "America/New_York")}
	if p := s.PeriodBefore(time.UnixMilli(1805115600000)); p.End.Sub(p.Start) != 167*time.Hour {
		t.Fatalf("week length = %s, want 167h", p.End.Sub(p.Start))
	}
	// November in New York has the autumn change: 30 days and one hour.
	s = Schedule{Period: "monthly", Day: 1, Minute: 540, Loc: mustLoc(t, "America/New_York")}
	if p := s.PeriodBefore(time.UnixMilli(1827637200000)); p.Start.UnixMilli() != 1825041600000 || p.End.Sub(p.Start) != 30*24*time.Hour+time.Hour {
		t.Fatalf("November = [%d, +%s)", p.Start.UnixMilli(), p.End.Sub(p.Start))
	}
}

func TestScheduleOf(t *testing.T) {
	s, err := ScheduleOf(&store.Report{Period: "weekly", SendWeekday: 3, SendDay: 9, SendMinute: 61, TZ: "Asia/Shanghai"})
	if err != nil || s.Period != "weekly" || s.Weekday != 3 || s.Day != 9 || s.Minute != 61 || s.Loc.String() != "Asia/Shanghai" {
		t.Fatalf("ScheduleOf = %+v (%v)", s, err)
	}
	for _, tz := range []string{"Mars/Olympus_Mons", "", "Local"} {
		if _, err := ScheduleOf(&store.Report{Period: "weekly", SendWeekday: 1, TZ: tz}); err == nil {
			t.Errorf("time zone %q was accepted", tz)
		}
	}
}

// The expected values below were computed with Python's zoneinfo (fold=0,
// which follows the same rules as java.time: the earlier of two readings, and
// a skipped reading moved forward by the length of the gap).
func TestLocalInstant(t *testing.T) {
	cases := []struct {
		name      string
		tz        string
		y         int
		m         time.Month
		d, minute int
		want      int64
	}{
		{"plain", "Asia/Shanghai", 2027, 3, 1, 540, 1803862800000},
		{"day out of range is normalised", "Asia/Shanghai", 2027, 2, 31, 540, 1804035600000},   // 2027-03-03
		{"New York gap", "America/New_York", 2027, 3, 14, 150, 1805009400000},                  // 03:30 EDT
		{"New York overlap", "America/New_York", 2027, 11, 7, 90, 1825565400000},               // 01:30 EDT
		{"Berlin gap", "Europe/Berlin", 2027, 3, 28, 150, 1806197400000},                       // 03:30 CEST
		{"Berlin overlap", "Europe/Berlin", 2027, 10, 31, 150, 1824942600000},                  // 02:30 CEST
		{"Lord Howe 30-minute gap", "Australia/Lord_Howe", 2027, 10, 3, 125, 1822491300000},    // 02:35 +11:00
		{"Lord Howe 30-minute overlap", "Australia/Lord_Howe", 2027, 4, 4, 105, 1806763500000}, // 01:45 +11:00
		// Midnight itself skipped (00:00 -> 01:00) or repeated (01:00 -> 00:00).
		// Past years only: Cuba's future rules differ between zone database
		// versions (Go 1.26's embedded 2025c and Debian's 2026f disagree on 2027).
		{"Asuncion skipped midnight", "America/Asuncion", 2023, 10, 1, 0, 1696132800000}, // 01:00 -03
		{"Havana skipped midnight", "America/Havana", 2023, 3, 12, 0, 1678597200000},     // 01:00 CDT
		{"Havana repeated midnight", "America/Havana", 2023, 11, 5, 0, 1699156800000},    // 00:00 CDT
		{"last minute of the day", "UTC", 2026, 9, 20, 1439, 1789948740000},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			loc := mustLoc(t, c.tz)
			if got := localInstant(c.y, c.m, c.d, c.minute, loc).UnixMilli(); got != c.want {
				t.Fatalf("localInstant = %d (%s), want %d (%s)", got, time.UnixMilli(got).In(loc),
					c.want, time.UnixMilli(c.want).In(loc))
			}
		})
	}
}

func TestLastDueMore(t *testing.T) {
	cases := []struct {
		name string
		s    Schedule
		tz   string
		now  int64
		want int64
	}{
		// Shanghai, the 28th at 09:00, asked on 2027-01-05 12:00: December 2026.
		{"monthly across the year boundary", Schedule{Period: "monthly", Day: 28, Minute: 540}, "Asia/Shanghai", 1799121600000, 1798419600000},
		// Lord Howe sets its clocks back 30 minutes at 02:00 on 2027-04-04: 01:45
		// happens at +11:00 and again at +10:30. The second one is no new slot.
		{"half-hour overlap: second 01:45", Schedule{Period: "weekly", Weekday: 7, Minute: 105}, "Australia/Lord_Howe", 1806765300000, 1806763500000},
		{"half-hour overlap: before the first 01:45", Schedule{Period: "weekly", Weekday: 7, Minute: 105}, "Australia/Lord_Howe", 1806763500000 - 1000, 1806158700000},
		{"minute 0", Schedule{Period: "weekly", Weekday: 1, Minute: 0}, "UTC", 1790000000000, 1789948800000},
		{"minute 1439", Schedule{Period: "weekly", Weekday: 7, Minute: 1439}, "UTC", 1790000000000, 1789948740000},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			c.s.Loc = mustLoc(t, c.tz)
			if got := c.s.LastDue(time.UnixMilli(c.now)).UnixMilli(); got != c.want {
				t.Fatalf("LastDue = %d (%s), want %d (%s)", got, time.UnixMilli(got).In(c.s.Loc),
					c.want, time.UnixMilli(c.want).In(c.s.Loc))
			}
		})
	}
}

// Send days 29-31 would be skipped in short months, so a monthly schedule
// would silently miss February; the API accepts 1-28 only, and a schedule
// outside the ranges never comes due rather than coming due on another day.
func TestLastDueInvalidScheduleNeverDue(t *testing.T) {
	now := time.UnixMilli(1790000000000)
	for _, s := range []Schedule{
		{Period: "monthly", Day: 29, Minute: 540},
		{Period: "monthly", Day: 30, Minute: 540},
		{Period: "monthly", Day: 31, Minute: 540},
		{Period: "monthly", Day: 0, Minute: 540},
		{Period: "weekly", Weekday: 0, Minute: 540},
		{Period: "weekly", Weekday: 8, Minute: 540},
		{Period: "weekly", Weekday: 1, Minute: -1},
		{Period: "weekly", Weekday: 1, Minute: 1440},
		{Period: "daily", Weekday: 1, Day: 1, Minute: 540},
	} {
		s.Loc = time.UTC
		if got := s.LastDue(now); !got.IsZero() {
			t.Errorf("%+v: LastDue = %s, want the zero time", s, got)
		}
	}
}

func TestPeriodBeforeMore(t *testing.T) {
	cases := []struct {
		name                 string
		period, tz           string
		at                   int64
		start, end, prevFrom int64
		length               time.Duration
	}{
		// The month starts at a skipped midnight: 2023-10-01 00:00 became 01:00.
		{"monthly Asuncion, October starts at 01:00", "monthly", "America/Asuncion", 1698850800000, 1696132800000, 1698807600000, 1693540800000, 31*24*time.Hour - time.Hour},
		{"monthly Shanghai, February of a leap year", "monthly", "Asia/Shanghai", 1835485200000, 1832947200000, 1835452800000, 1830268800000, 29 * 24 * time.Hour},
		{"monthly Shanghai, January with December before it", "monthly", "Asia/Shanghai", 1801443600000, 1798732800000, 1801411200000, 1796054400000, 31 * 24 * time.Hour},
		{"monthly Berlin, October with the autumn change", "monthly", "Europe/Berlin", 1825056000000, 1822341600000, 1825023600000, 1819749600000, 31*24*time.Hour + time.Hour},
		{"weekly Lord Howe, half-hour spring change", "weekly", "Australia/Lord_Howe", 1822600800000, 1821965400000, 1822568400000, 1821360600000, 7*24*time.Hour - 30*time.Minute},
		// Exactly at Monday 00:00 the week that just ended is complete.
		{"weekly New York, at the boundary, across the year", "weekly", "America/New_York", 1799038800000, 1798434000000, 1799038800000, 1797829200000, 7 * 24 * time.Hour},
		{"weekly New York, one ms before the boundary", "weekly", "America/New_York", 1799038800000 - 1, 1797829200000, 1798434000000, 1797224400000, 7 * 24 * time.Hour},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := Schedule{Period: c.period, Weekday: 1, Day: 1, Minute: 540, Loc: mustLoc(t, c.tz)}
			p := s.PeriodBefore(time.UnixMilli(c.at))
			if p.Start.UnixMilli() != c.start || p.End.UnixMilli() != c.end || p.PrevStart.UnixMilli() != c.prevFrom {
				t.Fatalf("period = [%d, %d) prev %d\n   want [%d, %d) prev %d",
					p.Start.UnixMilli(), p.End.UnixMilli(), p.PrevStart.UnixMilli(), c.start, c.end, c.prevFrom)
			}
			if got := p.End.Sub(p.Start); got != c.length {
				t.Fatalf("length = %s, want %s", got, c.length)
			}
		})
	}
}

// TestLastDueSweep walks through a whole year in 37-minute steps (so it hits
// every minute of the hour) and checks the invariants of LastDue in zones
// with hour, half-hour and midnight changes.
func TestLastDueSweep(t *testing.T) {
	zones := []string{"America/New_York", "Europe/Berlin", "Australia/Lord_Howe", "America/Havana", "Asia/Kolkata", "UTC"}
	schedules := []Schedule{
		{Period: "weekly", Weekday: 7, Minute: 0},
		{Period: "weekly", Weekday: 7, Minute: 90},
		{Period: "weekly", Weekday: 7, Minute: 125},
		{Period: "weekly", Weekday: 7, Minute: 150},
		{Period: "weekly", Weekday: 1, Minute: 1439},
		{Period: "monthly", Day: 1, Minute: 0},
		{Period: "monthly", Day: 28, Minute: 540},
	}
	from := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	to := from.AddDate(1, 0, 0)
	for _, tz := range zones {
		loc := mustLoc(t, tz)
		for _, s := range schedules {
			s.Loc = loc
			var prev time.Time
			for now := from; now.Before(to); now = now.Add(37 * time.Minute) {
				due := s.LastDue(now)
				l := due.In(loc)
				switch {
				case due.IsZero() || due.After(now):
					t.Fatalf("%s %+v: LastDue(%s) = %s", tz, s, now, due)
				case due.Before(prev):
					t.Fatalf("%s %+v: LastDue went back from %s to %s at %s", tz, s, prev, due, now)
				case s.Period == "weekly" && (isoWeekday(l) != s.Weekday || now.Sub(due) >= 7*24*time.Hour+time.Hour):
					t.Fatalf("%s %+v: LastDue(%s) = %s", tz, s, now, l)
				case s.Period == "monthly" && (l.Day() != s.Day || now.Sub(due) > 31*24*time.Hour+time.Hour):
					t.Fatalf("%s %+v: LastDue(%s) = %s", tz, s, now, l)
				case !s.LastDue(due).Equal(due) || !s.LastDue(due.Add(-time.Millisecond)).Before(due):
					t.Fatalf("%s %+v: %s is not a slot of its own", tz, s, l)
				}
				// The slot reads as the scheduled minute unless that minute was skipped.
				if m := l.Hour()*60 + l.Minute(); m != s.Minute {
					y, mo, d := l.Date()
					if first := time.Date(y, mo, d, 0, s.Minute, 0, 0, loc); first.In(loc).Hour()*60+first.In(loc).Minute() == s.Minute {
						t.Fatalf("%s %+v: slot %s reads %d, but minute %d exists that day", tz, s, l, m, s.Minute)
					}
				}
				prev = due
			}
		}
	}
}
