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

// CycleStartMS returns the start (Unix ms) of the billing cycle that contains tMS.
func CycleStartMS(p *store.TrafficPlan, tMS int64) int64 {
	switch p.CycleKind {
	case "monthly":
		loc := location(p.TZ)
		t := time.UnixMilli(tMS).In(loc)
		start := monthBoundary(t.Year(), t.Month(), p.CycleDay, loc)
		if t.Before(start) {
			start = monthBoundary(t.Year(), t.Month()-1, p.CycleDay, loc)
		}
		return start.UnixMilli()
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
		loc := location(p.TZ)
		start := time.UnixMilli(CycleStartMS(p, tMS)).In(loc)
		return monthBoundary(start.Year(), start.Month()+1, p.CycleDay, loc).UnixMilli(), true
	case "days":
		return CycleStartMS(p, tMS) + cycleSpanMS(p), true
	default:
		return 0, false
	}
}
