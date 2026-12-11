package alert

import (
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/clock"
)

func mustLoc(t *testing.T, name string) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation(name)
	if err != nil {
		t.Fatal(err)
	}
	return loc
}

const (
	mon = 1 << iota
	tue
	wed
	thu
	fri
	sat
	sun
)

func TestSilenceActive(t *testing.T) {
	sh := mustLoc(t, "Asia/Shanghai")
	ny := mustLoc(t, "America/New_York")
	// 2027-03-01 is a Monday.
	at := func(loc *time.Location, day, hour, min int) time.Time {
		return time.Date(2027, 3, day, hour, min, 0, 0, loc)
	}
	daily := func(start, dur int, tz string) store.Silence {
		return store.Silence{Recur: "daily", StartMinute: start, DurationMin: dur, TZ: tz}
	}
	weekly := func(days, start, dur int, tz string) store.Silence {
		return store.Silence{Recur: "weekly", Weekdays: days, StartMinute: start, DurationMin: dur, TZ: tz}
	}
	tests := []struct {
		name string
		sl   store.Silence
		now  time.Time
		want bool
	}{
		{"one-shot inside", store.Silence{StartsAt: 1000, EndsAt: 2000}, time.UnixMilli(1500), true},
		{"one-shot start is inclusive", store.Silence{StartsAt: 1000, EndsAt: 2000}, time.UnixMilli(1000), true},
		{"one-shot end is exclusive", store.Silence{StartsAt: 1000, EndsAt: 2000}, time.UnixMilli(2000), false},
		{"one-shot before", store.Silence{StartsAt: 1000, EndsAt: 2000}, time.UnixMilli(999), false},

		{"daily inside", daily(2*60, 60, "UTC"), at(time.UTC, 3, 2, 30), true},
		{"daily start is inclusive", daily(2*60, 60, "UTC"), at(time.UTC, 3, 2, 0), true},
		{"daily end is exclusive", daily(2*60, 60, "UTC"), at(time.UTC, 3, 3, 0), false},
		{"daily before", daily(2*60, 60, "UTC"), at(time.UTC, 3, 1, 59), false},
		{"daily whole day", daily(0, 1440, "UTC"), at(time.UTC, 3, 23, 59), true},
		{"daily zero duration", daily(2*60, 0, "UTC"), at(time.UTC, 3, 2, 0), false},

		{"daily in Shanghai, inside", daily(2*60, 60, "Asia/Shanghai"), at(sh, 3, 2, 30), true},
		{"daily in Shanghai, same instant read as UTC is outside", daily(2*60, 60, "UTC"), at(sh, 3, 2, 30), false},
		{"daily in Shanghai given a UTC instant", daily(2*60, 60, "Asia/Shanghai"), at(time.UTC, 2, 18, 30), true},

		{"crosses midnight, evening part", daily(23*60, 120, "UTC"), at(time.UTC, 3, 23, 30), true},
		{"crosses midnight, morning part", daily(23*60, 120, "UTC"), at(time.UTC, 4, 0, 59), true},
		{"crosses midnight, end is exclusive", daily(23*60, 120, "UTC"), at(time.UTC, 4, 1, 0), false},
		{"crosses midnight, before", daily(23*60, 120, "UTC"), at(time.UTC, 3, 22, 59), false},

		{"weekly on a listed day", weekly(mon|wed, 2*60, 60, "UTC"), at(time.UTC, 1, 2, 30), true},
		{"weekly on another day", weekly(mon|wed, 2*60, 60, "UTC"), at(time.UTC, 2, 2, 30), false},
		{"weekly Sunday is bit 6", weekly(sun, 2*60, 60, "UTC"), at(time.UTC, 7, 2, 30), true},
		{"weekly Saturday is not Sunday", weekly(sun, 2*60, 60, "UTC"), at(time.UTC, 6, 2, 30), false},
		{"weekly without days never applies", weekly(0, 2*60, 60, "UTC"), at(time.UTC, 1, 2, 30), false},
		{"weekly day is taken in the zone", weekly(tue, 2*60, 60, "Asia/Shanghai"), at(time.UTC, 1, 18, 30), true}, // Tuesday 02:30 in Shanghai
		{"weekly crossing midnight belongs to its start day", weekly(mon, 23*60, 120, "UTC"), at(time.UTC, 2, 0, 30), true},
		{"weekly crossing midnight, start day only", weekly(tue, 23*60, 120, "UTC"), at(time.UTC, 2, 0, 30), false},
		{"weekly Sunday night into Monday", weekly(sun, 23*60, 120, "UTC"), at(time.UTC, 8, 0, 30), true},

		{"New York, winter", daily(2*60, 60, "America/New_York"), at(ny, 1, 2, 30), true},
		{"New York, after the DST change", daily(3*60, 60, "America/New_York"), at(ny, 15, 3, 30), true},

		{"recurring before its start date", store.Silence{Recur: "daily", StartMinute: 0, DurationMin: 1440, TZ: "UTC",
			StartsAt: at(time.UTC, 5, 0, 0).UnixMilli()}, at(time.UTC, 4, 12, 0), false},
		{"recurring after its end date", store.Silence{Recur: "daily", StartMinute: 0, DurationMin: 1440, TZ: "UTC",
			EndsAt: at(time.UTC, 5, 0, 0).UnixMilli()}, at(time.UTC, 5, 0, 0), false},
		{"recurring within its dates", store.Silence{Recur: "daily", StartMinute: 0, DurationMin: 1440, TZ: "UTC",
			StartsAt: at(time.UTC, 2, 0, 0).UnixMilli(), EndsAt: at(time.UTC, 5, 0, 0).UnixMilli()}, at(time.UTC, 4, 12, 0), true},
		{"recurring without an end date", store.Silence{Recur: "daily", StartMinute: 0, DurationMin: 1440, TZ: "UTC"}, at(time.UTC, 20, 12, 0), true},

		{"unknown time zone", daily(0, 1440, "Mars/Olympus"), at(time.UTC, 3, 12, 0), false},
		{"empty time zone means UTC", daily(2*60, 60, ""), at(time.UTC, 3, 2, 30), true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := SilenceActive(&tt.sl, tt.now); got != tt.want {
				t.Errorf("SilenceActive(%+v, %s) = %v, want %v", tt.sl, tt.now.UTC().Format(time.RFC3339), got, tt.want)
			}
		})
	}
}

// A nightly window observed through a fake clock moving across two days.
func TestSilenceActiveFollowsTheClock(t *testing.T) {
	sl := store.Silence{Recur: "daily", StartMinute: 23*60 + 30, DurationMin: 60, TZ: "Asia/Shanghai"}
	sh := mustLoc(t, "Asia/Shanghai")
	clk := clock.NewFake(time.Date(2027, 3, 1, 23, 0, 0, 0, sh))
	steps := []struct {
		advance time.Duration
		want    bool
	}{
		{0, false},                // 23:00
		{30 * time.Minute, true},  // 23:30
		{45 * time.Minute, true},  // 00:15 the next day
		{15 * time.Minute, false}, // 00:30
		{23 * time.Hour, true},    // 23:30 again
		{60 * time.Minute, false}, // 00:30
	}
	for i, st := range steps {
		clk.Advance(st.advance)
		if got := SilenceActive(&sl, clk.Now()); got != st.want {
			t.Errorf("step %d at %s: active = %v, want %v", i, clk.Now().In(sh).Format("Jan 2 15:04"), got, st.want)
		}
	}
}

func TestSilenceMatches(t *testing.T) {
	dev := &store.Device{ID: 7, Name: "web-1", Group: "edge"}
	ungrouped := &store.Device{ID: 8, Name: "nas"}
	tests := []struct {
		name    string
		sl      store.Silence
		dev     *store.Device
		probeID int64
		want    bool
	}{
		{"global covers a device", store.Silence{ScopeType: "global"}, dev, 0, true},
		{"global covers a hub probe", store.Silence{ScopeType: "global"}, nil, 3, true},
		{"group match", store.Silence{ScopeType: "group", ScopeValue: "edge"}, dev, 0, true},
		{"group covers the device's probes", store.Silence{ScopeType: "group", ScopeValue: "edge"}, dev, 3, true},
		{"group mismatch", store.Silence{ScopeType: "group", ScopeValue: "core"}, dev, 0, false},
		{"empty group never matches", store.Silence{ScopeType: "group", ScopeValue: ""}, ungrouped, 0, false},
		{"group does not cover a hub probe", store.Silence{ScopeType: "group", ScopeValue: "edge"}, nil, 3, false},
		{"device match", store.Silence{ScopeType: "device", ScopeValue: "7"}, dev, 0, true},
		{"device covers its probes", store.Silence{ScopeType: "device", ScopeValue: "7"}, dev, 3, true},
		{"device mismatch", store.Silence{ScopeType: "device", ScopeValue: "70"}, dev, 0, false},
		{"device scope 0 does not cover hub probes", store.Silence{ScopeType: "device", ScopeValue: "0"}, &store.Device{}, 3, false},
		{"probe match", store.Silence{ScopeType: "probe", ScopeValue: "3"}, dev, 3, true},
		{"probe match on the hub", store.Silence{ScopeType: "probe", ScopeValue: "3"}, nil, 3, true},
		{"probe mismatch", store.Silence{ScopeType: "probe", ScopeValue: "30"}, dev, 3, false},
		{"probe scope does not silence the device", store.Silence{ScopeType: "probe", ScopeValue: "3"}, dev, 0, false},
		{"unknown scope", store.Silence{ScopeType: "rule", ScopeValue: "1"}, dev, 3, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := SilenceMatches(&tt.sl, tt.dev, tt.probeID); got != tt.want {
				t.Errorf("SilenceMatches = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestSilencedCombinesTimeAndScope(t *testing.T) {
	dev := &store.Device{ID: 7, Group: "edge"}
	now := time.Date(2027, 3, 1, 2, 30, 0, 0, time.UTC)
	list := []store.Silence{
		{ScopeType: "device", ScopeValue: "7", StartsAt: 1, EndsAt: 2},                                      // expired
		{ScopeType: "probe", ScopeValue: "3", Recur: "daily", StartMinute: 120, DurationMin: 60, TZ: "UTC"}, // active, probe 3 only
	}
	if silenced(list, dev, 0, now) {
		t.Error("the device itself must not be silenced")
	}
	if !silenced(list, dev, 3, now) {
		t.Error("probe 3 must be silenced inside its window")
	}
	if silenced(list, dev, 4, now) {
		t.Error("probe 4 must not be silenced")
	}
	if silenced(list, dev, 3, now.Add(time.Hour)) {
		t.Error("probe 3 must not be silenced after its window")
	}
}

// Windows are wall-clock times in their zone, so on a DST change day the
// window is an hour shorter or longer in real time (spec clarification 5).
func TestSilenceActiveAcrossDSTChanges(t *testing.T) {
	utcAt := func(month time.Month, day, hour, min int) time.Time {
		return time.Date(2027, month, day, hour, min, 0, 0, time.UTC)
	}
	daily := func(start, dur int, tz string) store.Silence {
		return store.Silence{Recur: "daily", StartMinute: start, DurationMin: dur, TZ: tz}
	}
	tests := []struct {
		name string
		sl   store.Silence
		now  time.Time
		want bool
	}{
		// New York springs forward on 2027-03-14: 02:00 EST becomes 03:00 EDT (07:00Z).
		{"spring forward, 01:00 EST", daily(60, 120, "America/New_York"), utcAt(3, 14, 6, 0), true},
		{"spring forward, 01:59 EST", daily(60, 120, "America/New_York"), utcAt(3, 14, 6, 59), true},
		{"spring forward, 03:00 EDT ends the window after one hour", daily(60, 120, "America/New_York"), utcAt(3, 14, 7, 0), false},
		{"window inside the skipped hour never opens", daily(2*60, 30, "America/New_York"), utcAt(3, 14, 7, 0), false},
		{"window inside the skipped hour opens the next day", daily(2*60, 30, "America/New_York"), utcAt(3, 15, 6, 15), true},
		// New York falls back on 2027-11-07: 02:00 EDT becomes 01:00 EST (06:00Z).
		{"fall back, first 01:00 (EDT)", daily(60, 60, "America/New_York"), utcAt(11, 7, 5, 0), true},
		{"fall back, second 01:00 (EST)", daily(60, 60, "America/New_York"), utcAt(11, 7, 6, 0), true},
		{"fall back, second 01:59 (EST)", daily(60, 60, "America/New_York"), utcAt(11, 7, 6, 59), true},
		{"fall back, 02:00 EST", daily(60, 60, "America/New_York"), utcAt(11, 7, 7, 0), false},
		// London springs forward on 2027-03-28 at 01:00Z: a Saturday-night
		// window running into Sunday keeps belonging to Saturday.
		{"Saturday night window, Sunday 00:59 GMT", store.Silence{Recur: "weekly", Weekdays: sat, StartMinute: 23*60 + 30,
			DurationMin: 180, TZ: "Europe/London"}, utcAt(3, 28, 0, 59), true},
		{"Saturday night window, Sunday 02:00 BST", store.Silence{Recur: "weekly", Weekdays: sat, StartMinute: 23*60 + 30,
			DurationMin: 180, TZ: "Europe/London"}, utcAt(3, 28, 1, 0), true},
		{"Saturday night window, Sunday 02:30 BST", store.Silence{Recur: "weekly", Weekdays: sat, StartMinute: 23*60 + 30,
			DurationMin: 180, TZ: "Europe/London"}, utcAt(3, 28, 1, 30), false},
		{"Sunday-only window does not take Saturday's overflow", store.Silence{Recur: "weekly", Weekdays: sun, StartMinute: 23*60 + 30,
			DurationMin: 180, TZ: "Europe/London"}, utcAt(3, 28, 1, 0), false},
		// Santiago springs forward at midnight on Sunday 2027-09-05 (00:00 does
		// not exist). On Monday 00:30, "yesterday 00:30" does not exist either;
		// the overflow of Sunday's 23:00 window must still count as Sunday's.
		{"midnight DST change, Sunday window overflows into Monday", store.Silence{Recur: "weekly", Weekdays: sun,
			StartMinute: 23 * 60, DurationMin: 120, TZ: "America/Santiago"}, utcAt(9, 6, 3, 30), true},
		{"midnight DST change, Saturday window does not reach Monday", store.Silence{Recur: "weekly", Weekdays: sat,
			StartMinute: 23 * 60, DurationMin: 120, TZ: "America/Santiago"}, utcAt(9, 6, 3, 30), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := SilenceActive(&tt.sl, tt.now); got != tt.want {
				t.Errorf("SilenceActive(%+v, %s) = %v, want %v", tt.sl, tt.now.Format(time.RFC3339), got, tt.want)
			}
		})
	}
}

// Walking a fake clock minute by minute over a whole DST change day: a
// two-hour wall-clock window lasts one real hour when the clocks spring
// forward, and a one-hour window lasts two real hours when they fall back.
func TestSilenceActiveMinutesOnDSTDays(t *testing.T) {
	ny := mustLoc(t, "America/New_York")
	tests := []struct {
		name string
		day  time.Time
		sl   store.Silence
		want int
	}{
		{"spring forward", time.Date(2027, 3, 14, 0, 0, 0, 0, ny),
			store.Silence{Recur: "daily", StartMinute: 60, DurationMin: 120, TZ: "America/New_York"}, 60},
		{"fall back", time.Date(2027, 11, 7, 0, 0, 0, 0, ny),
			store.Silence{Recur: "daily", StartMinute: 60, DurationMin: 60, TZ: "America/New_York"}, 120},
		{"ordinary day", time.Date(2027, 3, 15, 0, 0, 0, 0, ny),
			store.Silence{Recur: "daily", StartMinute: 60, DurationMin: 120, TZ: "America/New_York"}, 120},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			clk := clock.NewFake(tt.day)
			end := tt.day.AddDate(0, 0, 1)
			active := 0
			for clk.Now().Before(end) {
				if SilenceActive(&tt.sl, clk.Now()) {
					active++
				}
				clk.Advance(time.Minute)
			}
			if active != tt.want {
				t.Errorf("active for %d real minutes, want %d", active, tt.want)
			}
		})
	}
}
