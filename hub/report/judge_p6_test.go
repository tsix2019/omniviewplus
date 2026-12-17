package report

import (
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/store"
)

// Switching weekly -> monthly -> weekly (or back) within a day or two, with a
// send in between, does not send the earlier period again: judge compares a
// slot with the last two reported periods (phase 6 item 13, phase-5 re-review
// M-R2). The period after them is still sent.
func TestDecideAfterSwitchingKindAndBack(t *testing.T) {
	utc := func(m time.Month, d, hh int) time.Time { return time.Date(2026, m, d, hh, 0, 0, 0, time.UTC) }
	weekly := func(wd, minute int) Schedule {
		return Schedule{Period: "weekly", Weekday: wd, Minute: minute, Loc: time.UTC}
	}
	monthly := func(day, minute int) Schedule {
		return Schedule{Period: "monthly", Day: day, Minute: minute, Loc: time.UTC}
	}
	type send struct {
		s  Schedule
		at time.Time // a slot of s, sent on time
	}
	// Weekly on Mondays 09:00: Mon 02-02 reports the week of 01-26.
	// Monthly on the 3rd 09:00: Tue 02-03 reports January.
	wmw := [2]send{{weekly(1, 540), utc(2, 2, 9)}, {monthly(3, 540), utc(2, 3, 9)}}
	// Monthly on the 1st 09:00: Sun 02-01 reports January.
	// Weekly on Mondays 09:00: Mon 02-02 reports the week of 01-26.
	mwm := [2]send{{monthly(1, 540), utc(2, 1, 9)}, {weekly(1, 540), utc(2, 2, 9)}}
	cases := []struct {
		name  string
		sends [2]send // oldest first
		now   Schedule
		at    time.Time
		want  verdict
	}{
		{"weekly, monthly, weekly again: the week already sent", wmw, weekly(2, 720), utc(2, 3, 12), notDue},
		{"weekly, monthly, weekly again: the next week", wmw, weekly(2, 720), utc(2, 10, 12), sendDue},
		{"monthly, weekly, monthly again: the month already sent", mwm, monthly(2, 600), utc(2, 2, 10), notDue},
		{"monthly, weekly, monthly again: the next month", mwm, monthly(2, 600), utc(3, 2, 10), sendDue},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := &store.Report{}
			for i, s := range c.sends {
				if due := s.s.LastDue(s.at); !due.Equal(s.at) {
					t.Fatalf("send %d: the schedule has no slot at %v (last due %v)", i, s.at, due)
				}
				p := s.s.PeriodBefore(s.at)
				at, start, end := s.at.UnixMilli(), p.Start.UnixMilli(), p.End.UnixMilli()
				// What SetReportSent does.
				r.PrevPeriodStart, r.PrevPeriodEnd = r.LastPeriodStart, r.LastPeriodEnd
				r.LastSentAt, r.LastPeriodStart, r.LastPeriodEnd = &at, &start, &end
			}
			due, v := judge(r, c.now, c.at)
			if v != c.want {
				t.Fatalf("judge = (%v, %d) for the period starting %v, want %d", due, v, c.now.PeriodBefore(due).Start, c.want)
			}
		})
	}
}
