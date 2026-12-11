// Package traffic implements the per-device traffic ledger: billing cycles,
// counter accumulation, calibration and the derived traffic.* metrics.
package traffic

import (
	"time"

	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/hub/tzname"
)

const dayMS = int64(24 * time.Hour / time.Millisecond)

// location returns the plan's zone, or UTC when the name does not load. The
// API refuses such names (tzname.Valid); this is only a fallback. tzname
// embeds the zone database and caches loaded zones, since this runs for
// every report of a device with a monthly plan.
func location(tz string) *time.Location {
	if tz == "" {
		return time.UTC
	}
	loc, err := tzname.Load(tz)
	if err != nil {
		return time.UTC
	}
	return loc
}

// monthBoundary returns 00:00 on the given day of the month, clamping the day
// to the last day of short months. month may be 0 or 13; time.Date normalizes it.
func monthBoundary(year int, month time.Month, day int, loc *time.Location) time.Time {
	if day < 1 {
		day = 1
	}
	last := time.Date(year, month+1, 0, 0, 0, 0, 0, loc).Day()
	if day > last {
		day = last
	}
	return time.Date(year, month, day, 0, 0, 0, 0, loc)
}

func cycleSpanMS(p *store.TrafficPlan) int64 {
	if p.CycleDays < 1 {
		return 30 * dayMS
	}
	return int64(p.CycleDays) * dayMS
}

// monthlyCycle returns the nominal year and month in which the monthly
// cycle containing tMS starts. The month is carried instead of re-derived
// from the start time: when a DST change skips local midnight on the cycle
// day, time.Date resolves the boundary to the evening before, which lies in
// the previous month locally (America/Asuncion, 2023-10-01). month may be 0;
// time.Date normalizes it.
func monthlyCycle(p *store.TrafficPlan, tMS int64) (year int, month time.Month, loc *time.Location) {
	loc = location(p.TZ)
	t := time.UnixMilli(tMS).In(loc)
	year, month = t.Year(), t.Month()
	switch {
	case t.Before(monthBoundary(year, month, p.CycleDay, loc)):
		month--
	case !t.Before(monthBoundary(year, month+1, p.CycleDay, loc)):
		// t is locally still in the previous month but already past the
		// next boundary, which a skipped midnight moved before the change.
		month++
	}
	return year, month, loc
}

// CycleStartMS returns the start (Unix ms) of the billing cycle that contains tMS.
func CycleStartMS(p *store.TrafficPlan, tMS int64) int64 {
	switch p.CycleKind {
	case "monthly":
		year, month, loc := monthlyCycle(p, tMS)
		return monthBoundary(year, month, p.CycleDay, loc).UnixMilli()
	case "days":
		if tMS <= p.AnchorAt {
			return p.AnchorAt
		}
		span := cycleSpanMS(p)
		return p.AnchorAt + (tMS-p.AnchorAt)/span*span
	default: // manual
		return p.AnchorAt
	}
}

// CycleEndMS returns the end (exclusive, Unix ms) of the cycle that contains tMS.
// ok is false for manual cycles, which have no scheduled end.
func CycleEndMS(p *store.TrafficPlan, tMS int64) (endMS int64, ok bool) {
	switch p.CycleKind {
	case "monthly":
		year, month, loc := monthlyCycle(p, tMS)
		return monthBoundary(year, month+1, p.CycleDay, loc).UnixMilli(), true
	case "days":
		return CycleStartMS(p, tMS) + cycleSpanMS(p), true
	default:
		return 0, false
	}
}
