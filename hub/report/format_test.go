package report

import (
	"maps"
	"math"
	"reflect"
	"regexp"
	"slices"
	"testing"
	"time"
)

func TestFormatters(t *testing.T) {
	f := func(v float64) *float64 { return &v }
	cases := []struct{ got, want string }{
		{fmtPct(96.4321, 2), "96.43%"},
		{fmtPct(100, 2), "100.00%"},
		{fmtOptPct(f(33.37)), "33.4%"},
		{fmtOptPct(nil), "—"},
		{fmtChange(f(5)), "+5.0"},
		{fmtChange(f(-0.8)), "-0.8"},
		{fmtChange(f(-0.04)), "0.0"},
		{fmtChange(f(0.04)), "0.0"},
		{fmtChange(nil), "—"},
		{fmtBytes(512), "512 B"},
		{fmtBytes(1536), "1.5 KiB"},
		{fmtBytes(429496729600), "400.0 GiB"},
		{fmtBytes(1099511627776), "1.0 TiB"},
		{fmtDays(12.34, textsFor("en")), "12.3 days"},
		{fmtDays(-1, textsFor("zh-CN")), "-1.0 天"},
		{fmtRange(1803254400000, 1803859200000, time.UTC), "2027-02-22 – 2027-02-28"},
		{fmtDateTime(1803891600000, time.UTC), "2027-03-01 09:00 UTC"},
		// Additions: values that round up into the next unit, and negatives.
		{fmtBytes(1048575), "1.0 MiB"},
		{fmtBytes(1023), "1023 B"},
		{fmtBytes(-1536), "-1.5 KiB"},
		{fmtFixed(-0.0001, 2), "0.00"},
		{fmtDate(1803859200000-1, time.UTC), "2027-02-28"},
		// Values that cannot be shown are a dash, without a sign or unit.
		{fmtPct(math.NaN(), 2), "—"},
		{fmtOptPct(f(math.Inf(1))), "—"},
		{fmtChange(f(math.NaN())), "—"},
		{fmtChange(f(math.Inf(1))), "—"},
		{fmtChange(f(math.Inf(-1))), "—"},
		{fmtFixed(1e308, 2), "—"}, // too large to round
		{fmtDays(math.NaN(), textsFor("en")), "—"},
		{fmtLimit(14), "14"},
		{fmtLimit(30), "30"},
	}
	for _, c := range cases {
		if c.got != c.want {
			t.Errorf("got %q, want %q", c.got, c.want)
		}
	}
	sh, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		t.Fatal(err)
	}
	// The same period seen from Shanghai starts and ends eight hours later on the clock.
	if got := fmtRange(1803225600000, 1803830400000, sh); got != "2027-02-22 – 2027-02-28" {
		t.Errorf("Shanghai range = %q", got)
	}
	// A week across the start of daylight saving time in New York (2027-03-14):
	// the period ends at local midnight, an hour earlier in UTC than it began.
	ny, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	start := time.Date(2027, 3, 8, 0, 0, 0, 0, ny).UnixMilli()
	end := time.Date(2027, 3, 15, 0, 0, 0, 0, ny).UnixMilli()
	if end-start != 7*24*hourMS-hourMS {
		t.Fatalf("the DST week is %d ms long", end-start)
	}
	if got := fmtRange(start, end, ny); got != "2027-03-08 – 2027-03-14" {
		t.Errorf("New York DST range = %q", got)
	}
	if got := fmtDateTime(end+9*hourMS, ny); got != "2027-03-15 09:00 EDT" {
		t.Errorf("New York generation time = %q", got)
	}
}

func TestTextsHaveEveryField(t *testing.T) {
	for name, tx := range locales {
		for _, s := range []string{tx.Lang, tx.Weekly, tx.Monthly, tx.TitleFmt, tx.PeriodFmt, tx.ScopeGlobal, tx.ScopeGroupFmt,
			tx.ScopeDevFmt, tx.DevicesFmt, tx.LowestFmt, tx.AllUp, tx.AlertsFmt, tx.ForecastsFmt, tx.ExpiringFmt,
			tx.Availability, tx.AvailabilityNone, tx.Alerts, tx.TopDevices, tx.NoAlerts, tx.Critical, tx.Warning, tx.Info,
			tx.Total, tx.Resources, tx.ResourcesNote, tx.Device, tx.CPU, tx.Mem, tx.Disk, tx.Avg, tx.Peak, tx.Change,
			tx.Forecasts, tx.Mount, tx.DaysLeft, tx.DaysFmt, tx.Expiring, tx.Name, tx.Kind, tx.KindTLS, tx.KindDomain,
			tx.Hub, tx.Traffic, tx.CycleStart, tx.Used, tx.Quota, tx.Share, tx.NoQuota, tx.None, tx.OpenPanel, tx.FooterFmt} {
			if s == "" {
				t.Errorf("locale %s has an empty text", name)
			}
		}
	}
	if textsFor("fr") != locales["en"] {
		t.Error("an unknown locale must fall back to English")
	}
	if got := Locales(); len(got) != len(locales) {
		t.Errorf("Locales() = %v, but %d locales are defined", got, len(locales))
	}
}

// verbs matches the fmt verbs used in the texts.
var verbs = regexp.MustCompile(`%[a-z]`)

// TestLocalesAreComplete guards the languages added later (phase 5 plan 3):
// every text field is filled in, the format strings take the same verbs in
// the same order as English, and Lang is the locale's own name, which
// <html lang> shows.
func TestLocalesAreComplete(t *testing.T) {
	// Locales() is the table's keys, sorted, so adding a language is one
	// entry in the table and nothing here.
	if got, want := Locales(), slices.Sorted(maps.Keys(locales)); !slices.Equal(got, want) {
		t.Errorf("Locales() = %v, want %v", got, want)
	}
	if _, ok := locales["en"]; !ok {
		t.Fatal("English, the fallback, is missing")
	}
	en := reflect.ValueOf(*locales["en"])
	for _, name := range Locales() {
		tx, ok := locales[name]
		if !ok {
			t.Fatalf("Locales() lists %s, which has no texts", name)
		}
		if tx.Lang != name {
			t.Errorf("locale %s: Lang = %q", name, tx.Lang)
		}
		v := reflect.ValueOf(*tx)
		for i := 0; i < v.NumField(); i++ {
			field := v.Type().Field(i).Name
			s := v.Field(i).String()
			if s == "" {
				t.Errorf("locale %s: %s is empty", name, field)
			}
			want := verbs.FindAllString(en.Field(i).String(), -1)
			if got := verbs.FindAllString(s, -1); !slices.Equal(got, want) {
				t.Errorf("locale %s: %s has verbs %v, English has %v", name, field, got, want)
			}
		}
	}
}
