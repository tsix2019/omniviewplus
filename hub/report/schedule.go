// Package report builds, renders, schedules and serves the periodic reports
// (phase 5 spec, section 5).
package report

import (
	"fmt"
	"time"

	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/hub/tzname" // also links in time/tzdata
)

// localInstant converts "minute minuteOfDay of the local day y-m-d in loc" to
// an instant. A local time that occurs twice (clocks set back) resolves to
// the earlier occurrence; a local time that does not exist (clocks set
// forward) is moved forward by the length of the gap. These are the rules of
// java.time; time.Date does not say which one it picks. d may be out of
// range; it is normalised like time.Date does.
func localInstant(y int, m time.Month, d, minuteOfDay int, loc *time.Location) time.Time {
	// The wall-clock reading, written down as if it were UTC.
	wall := time.Date(y, m, d, 0, minuteOfDay, 0, 0, time.UTC)
	// The zone offsets in effect one day before and one day after it.
	_, before := wall.Add(-24 * time.Hour).In(loc).Zone()
	_, after := wall.Add(24 * time.Hour).In(loc).Zone()
	a := wall.Add(-time.Duration(before) * time.Second)
	if before == after {
		return a
	}
	b := wall.Add(-time.Duration(after) * time.Second)
	aOK, bOK := readsAs(a, loc, wall), readsAs(b, loc, wall)
	switch {
	case aOK && bOK: // the local time occurs twice
		if b.Before(a) {
			return b
		}
		return a
	case bOK:
		return b
	default:
		// Either only a is valid, or neither is: the local time falls into a
		// gap, and the old offset moves it forward by the length of the gap.
		return a
	}
}

// readsAs reports whether t, shown on a clock in loc, reads the same as wall.
func readsAs(t time.Time, loc *time.Location, wall time.Time) bool {
	l := t.In(loc)
	return l.Year() == wall.Year() && l.YearDay() == wall.YearDay() && l.Hour() == wall.Hour() && l.Minute() == wall.Minute()
}

// isoWeekday returns 1 for Monday through 7 for Sunday.
func isoWeekday(t time.Time) int {
	return (int(t.Weekday())+6)%7 + 1
}

// Schedule says when a report is due.
type Schedule struct {
	Period  string // "weekly" | "monthly"
	Weekday int    // weekly: 1-7, Monday is 1
	Day     int    // monthly: 1-28
	Minute  int    // minute of the local day, 0-1439
	Loc     *time.Location
}

// ScheduleOf builds the schedule of a stored report; it fails if the time
// zone is not a valid stored zone name (tzname.Valid: canonical IANA syntax,
// not "" or "Local", which would silently mean UTC or the server's zone).
func ScheduleOf(r *store.Report) (Schedule, error) {
	if !tzname.Valid(r.TZ) {
		return Schedule{}, fmt.Errorf("report %d: time zone %q is not an IANA zone name", r.ID, r.TZ)
	}
	loc, err := tzname.Load(r.TZ)
	if err != nil {
		return Schedule{}, fmt.Errorf("report %d: %w", r.ID, err)
	}
	return Schedule{Period: r.Period, Weekday: r.SendWeekday, Day: r.SendDay, Minute: r.SendMinute, Loc: loc}, nil
}

// valid reports whether the schedule has slots at all. Send days 29-31 are
// refused: they do not exist in every month.
func (s Schedule) valid() bool {
	if s.Loc == nil || s.Minute < 0 || s.Minute > 1439 {
		return false
	}
	switch s.Period {
	case "weekly":
		return s.Weekday >= 1 && s.Weekday <= 7
	case "monthly":
		return s.Day >= 1 && s.Day <= 28
	}
	return false
}

// onDay reports whether the schedule has a slot on the calendar day of day.
func (s Schedule) onDay(day time.Time) bool {
	if s.Period == "monthly" {
		return day.Day() == s.Day
	}
	return isoWeekday(day) == s.Weekday
}

// LastDue returns the latest scheduled send time that is not after now. It
// returns the zero time if the schedule never matches (unknown period,
// weekday outside 1-7, day outside 1-28 or minute outside 0-1439).
func (s Schedule) LastDue(now time.Time) time.Time {
	if !s.valid() {
		return time.Time{}
	}
	y, m, d := now.In(s.Loc).Date()
	// A month has at most 31 days, so 35 local days back always contain a slot.
	for i := 0; i <= 35; i++ {
		day := time.Date(y, m, d-i, 0, 0, 0, 0, time.UTC) // a calendar date, not an instant
		if !s.onDay(day) {
			continue
		}
		if t := localInstant(day.Year(), day.Month(), day.Day(), s.Minute, s.Loc); !t.After(now) {
			return t
		}
	}
	return time.Time{}
}

// Period is the time range a report covers: [Start, End). PrevStart is the
// start of the period right before it, which ends at Start.
type Period struct{ Start, End, PrevStart time.Time }

// periodStart returns the local midnight that starts the calendar week
// (Monday) or calendar month containing t.
func (s Schedule) periodStart(t time.Time) time.Time {
	l := t.In(s.Loc)
	y, m, d := l.Date()
	if s.Period == "monthly" {
		return localInstant(y, m, 1, 0, s.Loc)
	}
	return localInstant(y, m, d-(isoWeekday(l)-1), 0, s.Loc)
}

// PeriodBefore returns the last complete calendar week (Monday to Monday) or
// calendar month in the schedule's zone that ended at or before at. The
// period does not depend on the send weekday, day or minute.
func (s Schedule) PeriodBefore(at time.Time) Period {
	end := s.periodStart(at)
	start := s.periodStart(end.Add(-time.Second))
	return Period{Start: start, End: end, PrevStart: s.periodStart(start.Add(-time.Second))}
}
