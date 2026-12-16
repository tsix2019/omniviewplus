package report

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/notify"
	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/clock"
)

func TestDecide(t *testing.T) {
	const (
		slot     = int64(1803862800000) // Monday 2027-03-01 09:00 Asia/Shanghai (01:00 UTC)
		lastWeek = slot - 7*24*hourMS
		minute   = int64(60_000)
	)
	i64 := func(v int64) *int64 { return &v }
	utc := func(y int, m time.Month, d, hh, mm int) int64 {
		return time.Date(y, m, d, hh, mm, 0, 0, time.UTC).UnixMilli()
	}
	// lastSlot is the slot of the last scheduled send: the report records the
	// period that slot reported (last_period_start), whenever the send ran.
	cases := []struct {
		name      string
		s         Schedule
		tz        string
		created   int64
		lastSlot  *int64
		now       int64
		wantSend  bool
		wantDueMS int64
	}{
		{"on time", Schedule{Period: "weekly", Weekday: 1, Minute: 540}, "Asia/Shanghai", 0, nil, slot, true, slot},
		{"a minute early: last week's slot is too old", Schedule{Period: "weekly", Weekday: 1, Minute: 540}, "Asia/Shanghai", 0, nil, slot - minute, false, lastWeek},
		{"created after the slot", Schedule{Period: "weekly", Weekday: 1, Minute: 540}, "Asia/Shanghai", slot + 1, nil, slot + 2*minute, false, slot},
		{"already sent", Schedule{Period: "weekly", Weekday: 1, Minute: 540}, "Asia/Shanghai", 0, i64(slot), slot + 5*minute, false, slot},
		{"sent last week", Schedule{Period: "weekly", Weekday: 1, Minute: 540}, "Asia/Shanghai", 0, i64(lastWeek), slot, true, slot},
		{"catch-up after 5h59m", Schedule{Period: "weekly", Weekday: 1, Minute: 540}, "Asia/Shanghai", 0, i64(lastWeek), slot + 359*minute, true, slot},
		{"catch-up after exactly 6h", Schedule{Period: "weekly", Weekday: 1, Minute: 540}, "Asia/Shanghai", 0, i64(lastWeek), slot + 360*minute, true, slot},
		{"skipped after 6h01m", Schedule{Period: "weekly", Weekday: 1, Minute: 540}, "Asia/Shanghai", 0, i64(lastWeek), slot + 361*minute, false, slot},
		// Sent at 09:00, then the schedule was moved to 10:00 the same Monday:
		// the 10:00 slot covers the same week and is not sent again.
		{"schedule moved within the period", Schedule{Period: "weekly", Weekday: 1, Minute: 600}, "Asia/Shanghai", 0, i64(slot), slot + 60*minute, false, slot + 60*minute},
		// Sent at Monday 00:30 (the week before), then moved to Sundays 23:00:
		// Sunday's slot reports the week before that one, already sent a week
		// ago; it is never sent twice.
		{"schedule moved back after a send", Schedule{Period: "weekly", Weekday: 7, Minute: 1380}, "UTC", 0,
			i64(utc(2026, 1, 12, 0, 30)), utc(2026, 1, 12, 1, 0), false, utc(2026, 1, 11, 23, 0)},
		// Decision P5-s: the Sunday 2026-01-11 23:30 slot (the week of
		// 2025-12-29) went out late, on Monday 01:00. The next slot reports
		// the week of 2026-01-05 and is due, although the late send fell into
		// that week's successor.
		{"late send crossed the period boundary", Schedule{Period: "weekly", Weekday: 7, Minute: 1410}, "UTC", 0,
			i64(utc(2026, 1, 11, 23, 30)), utc(2026, 1, 18, 23, 30), true, utc(2026, 1, 18, 23, 30)},
		// The same for months: the 2027-02-28 slot (January) went out on
		// March 1; the March 28 slot reports February.
		{"monthly late send crossed the period boundary", Schedule{Period: "monthly", Day: 28, Minute: 1410}, "UTC", 0,
			i64(utc(2027, 2, 28, 23, 30)), utc(2027, 3, 28, 23, 31), true, utc(2027, 3, 28, 23, 30)},
		// New York, Sundays 02:30: on 2027-03-14 the slot moves to 03:30 EDT.
		{"spring gap", Schedule{Period: "weekly", Weekday: 7, Minute: 150}, "America/New_York", 0, nil, 1805009400000, true, 1805009400000},
		// New York, Sundays 01:30 on 2027-11-07: sent at the first 01:30, not again at the second.
		{"autumn overlap", Schedule{Period: "weekly", Weekday: 7, Minute: 90}, "America/New_York", 0, i64(1825565400000), 1825569000000, false, 1825565400000},
		{"monthly on the 28th", Schedule{Period: "monthly", Day: 28, Minute: 540}, "America/New_York", 0, nil, 1803823200000, true, 1803823200000},
		// A schedule without slots (weekday 0): LastDue is the zero time, never due.
		{"no slot", Schedule{Period: "weekly", Weekday: 0, Minute: 540}, "UTC", 0, nil, slot, false, time.Time{}.UnixMilli()},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			c.s.Loc = mustLoc(t, c.tz)
			r := &store.Report{CreatedAt: c.created}
			if c.lastSlot != nil {
				p := c.s.PeriodBefore(time.UnixMilli(*c.lastSlot))
				r.LastSentAt, r.LastPeriodStart, r.LastPeriodEnd = c.lastSlot, i64(p.Start.UnixMilli()), i64(p.End.UnixMilli())
			}
			due, send := decide(r, c.s, time.UnixMilli(c.now))
			if send != c.wantSend || due.UnixMilli() != c.wantDueMS {
				t.Fatalf("decide = (%d, %v), want (%d, %v)", due.UnixMilli(), send, c.wantDueMS, c.wantSend)
			}
		})
	}
}

// TestDecideAfterScheduleEdit: a report sent on its slot, then edited (time
// zone, or weekly against monthly). The last reported period was computed
// in the old schedule; the edit must neither send that period again nor log
// it as missed, and the next period is still sent.
func TestDecideAfterScheduleEdit(t *testing.T) {
	utc := func(y int, m time.Month, d, hh, mm int) time.Time { return time.Date(y, m, d, hh, mm, 0, 0, time.UTC) }
	weekly := func(tz string, wd, minute int) Schedule {
		return Schedule{Period: "weekly", Weekday: wd, Minute: minute, Loc: mustLoc(t, tz)}
	}
	monthly := func(tz string, day, minute int) Schedule {
		return Schedule{Period: "monthly", Day: day, Minute: minute, Loc: mustLoc(t, tz)}
	}
	cases := []struct {
		name     string
		old, new Schedule
		sent     time.Time // the old schedule's slot, sent on time
		now      time.Time
		want     verdict
	}{
		// Monday 09:00 UTC, sent 2026-01-12 09:00 for the week of 2026-01-05.
		{"to Europe/Berlin", weekly("UTC", 1, 540), weekly("Europe/Berlin", 1, 540),
			utc(2026, 1, 12, 9, 0), utc(2026, 1, 12, 10, 0), notDue},
		{"to America/New_York, at its 09:00", weekly("UTC", 1, 540), weekly("America/New_York", 1, 540),
			utc(2026, 1, 12, 9, 0), utc(2026, 1, 12, 14, 0), notDue},
		{"to America/New_York, an hour later", weekly("UTC", 1, 540), weekly("America/New_York", 1, 540),
			utc(2026, 1, 12, 9, 0), utc(2026, 1, 12, 15, 0), notDue},
		{"to Asia/Tokyo", weekly("UTC", 1, 540), weekly("Asia/Tokyo", 1, 540),
			utc(2026, 1, 12, 9, 0), utc(2026, 1, 12, 10, 0), notDue},
		{"to Pacific/Kiritimati (UTC+14)", weekly("UTC", 1, 540), weekly("Pacific/Kiritimati", 1, 540),
			utc(2026, 1, 12, 9, 0), utc(2026, 1, 12, 10, 0), notDue},
		{"to Etc/GMT+12 (UTC-12)", weekly("UTC", 1, 540), weekly("Etc/GMT+12", 1, 540),
			utc(2026, 1, 12, 9, 0), utc(2026, 1, 12, 21, 0), notDue},
		// UTC+14 to UTC-12: the same local Monday starts exactly 26 h later.
		{"from Pacific/Kiritimati to Etc/GMT+12", weekly("Pacific/Kiritimati", 1, 540), weekly("Etc/GMT+12", 1, 540),
			utc(2026, 1, 11, 19, 0), utc(2026, 1, 12, 21, 30), notDue},
		// The week after the edit is reported, in the new zone.
		{"to Europe/Berlin, next week", weekly("UTC", 1, 540), weekly("Europe/Berlin", 1, 540),
			utc(2026, 1, 12, 9, 0), utc(2026, 1, 19, 8, 0), sendDue},
		{"to America/New_York, next week", weekly("UTC", 1, 540), weekly("America/New_York", 1, 540),
			utc(2026, 1, 12, 9, 0), utc(2026, 1, 19, 14, 0), sendDue},
		{"from Asia/Tokyo to America/Los_Angeles", weekly("Asia/Tokyo", 1, 540), weekly("America/Los_Angeles", 1, 540),
			utc(2026, 1, 12, 0, 0), utc(2026, 1, 12, 17, 0), notDue},
		{"monthly to America/New_York", monthly("Asia/Shanghai", 1, 540), monthly("America/New_York", 1, 540),
			utc(2026, 2, 1, 1, 0), utc(2026, 2, 1, 14, 0), notDue},
		{"monthly to America/New_York, next month", monthly("Asia/Shanghai", 1, 540), monthly("America/New_York", 1, 540),
			utc(2026, 2, 1, 1, 0), utc(2026, 3, 1, 14, 0), sendDue},
		// Monthly on the 1st, sent Sunday 2026-02-01 09:00 for January, then
		// weekly on Sundays 08:00: that slot is before the send.
		{"monthly to weekly, slot before the send", monthly("UTC", 1, 540), weekly("UTC", 7, 480),
			utc(2026, 2, 1, 9, 0), utc(2026, 2, 1, 10, 0), notDue},
		// Weekly on Sundays 10:00 a little later: the week of 2026-01-19
		// lies inside January, which was reported.
		{"monthly to weekly, a week the month covered", monthly("UTC", 1, 540), weekly("UTC", 7, 600),
			utc(2026, 2, 1, 9, 0), utc(2026, 2, 1, 10, 0), notDue},
		// The next Sunday reports the week of 2026-01-26, which reaches into February.
		{"monthly to weekly, next week", monthly("UTC", 1, 540), weekly("UTC", 7, 600),
			utc(2026, 2, 1, 9, 0), utc(2026, 2, 8, 10, 0), sendDue},
		// Weekly, sent Monday 2026-02-02 09:00; then monthly on the 1st 08:00:
		// the slot of Feb 1 is before the send.
		{"weekly to monthly, slot before the send", weekly("UTC", 1, 540), monthly("UTC", 1, 480),
			utc(2026, 2, 2, 9, 0), utc(2026, 2, 2, 10, 0), notDue},
		// Then monthly on the 2nd 10:00: January is not inside the last week
		// (2026-01-26 to 02-02); a month is a different report and is sent.
		{"weekly to monthly, a month around the last week", weekly("UTC", 1, 540), monthly("UTC", 2, 600),
			utc(2026, 2, 2, 9, 0), utc(2026, 2, 2, 10, 0), sendDue},
		{"weekly to monthly, next month", weekly("UTC", 1, 540), monthly("UTC", 1, 480),
			utc(2026, 2, 2, 9, 0), utc(2026, 3, 1, 8, 0), sendDue},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if due := c.old.LastDue(c.sent); !due.Equal(c.sent) {
				t.Fatalf("the old schedule has no slot at %v (last due %v)", c.sent, due)
			}
			p := c.old.PeriodBefore(c.sent)
			sent, start, end := c.sent.UnixMilli(), p.Start.UnixMilli(), p.End.UnixMilli()
			r := &store.Report{LastSentAt: &sent, LastPeriodStart: &start, LastPeriodEnd: &end}
			due, v := judge(r, c.new, c.now)
			if v != c.want {
				t.Fatalf("judge = (%v, %d) for the period starting %v, want %d (last reported %v - %v)",
					due, v, c.new.PeriodBefore(due).Start, c.want, p.Start, p.End)
			}
		})
	}
}

// TestDecideWeeklyToMonthly: a period of another length that overlaps the
// last reported one is a different report and is sent.
func TestDecideWeeklyToMonthly(t *testing.T) {
	week := time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC).UnixMilli() // last weekly report: Dec 7-14
	weekEnd := week + 7*24*hourMS
	r := &store.Report{LastPeriodStart: &week, LastPeriodEnd: &weekEnd}
	s := Schedule{Period: "monthly", Day: 1, Minute: 540, Loc: time.UTC}
	now := time.Date(2027, 1, 1, 9, 0, 0, 0, time.UTC)
	if due, send := decide(r, s, now); !send || !due.Equal(now) {
		t.Fatalf("decide = (%v, %v), want (%v, true)", due, send, now)
	}
}

type sentMsg struct {
	ids []int64
	msg notify.Message
}

// fakeSender records deliveries. Tick and SendNow call Send synchronously,
// so after they return every message is already in the channel.
type fakeSender struct{ ch chan sentMsg }

func newFakeSender() *fakeSender { return &fakeSender{ch: make(chan sentMsg, 16)} }

func (f *fakeSender) Send(ids []int64, msg notify.Message) { f.ch <- sentMsg{ids, msg} }

func (f *fakeSender) none(t *testing.T) {
	t.Helper()
	select {
	case m := <-f.ch:
		t.Fatalf("unexpected message: %+v", m.msg.Title)
	default:
	}
}

func (f *fakeSender) one(t *testing.T) sentMsg {
	t.Helper()
	select {
	case m := <-f.ch:
		return m
	case <-time.After(5 * time.Second):
		t.Fatal("no message was sent")
		return sentMsg{}
	}
}

// schedEnv is a store with the fixture data, one weekly report (Mondays
// 09:00 UTC, zh-CN, channels 4 and 2) and a service on a fake clock. The
// service's log goes to logs instead of the test output.
type schedEnv struct {
	logs *syncBuffer
	st   *store.Store
	f    fixture
	clk  *clock.Fake
	out  *fakeSender
	svc  *Service
	id   int64
	slot time.Time // Monday 2027-03-01 09:00 UTC
}

func newSchedEnv(t *testing.T) *schedEnv {
	t.Helper()
	st := openStore(t)
	f := seedFixture(t, st)
	e := &schedEnv{logs: captureLog(t), st: st, f: f, out: newFakeSender(), slot: f.now}
	e.clk = clock.NewFake(e.slot.Add(-time.Minute))
	e.svc = NewService(st, e.out, e.clk, "https://ovp.example.com/")
	id, err := st.CreateReport(context.Background(), &store.Report{Name: "Weekly ops", Period: "weekly", SendWeekday: 1,
		SendDay: 1, SendMinute: 540, TZ: "UTC", ScopeType: "global", ChannelIDs: []int64{4, 2}, Locale: "zh-CN",
		Enabled: true, CreatedAt: f.end - 14*24*hourMS})
	if err != nil {
		t.Fatal(err)
	}
	e.id = id
	// The maintenance runner is caught up far beyond every period used here;
	// the P5-h tests move the mark back.
	e.setRollupMark(t, f.end+365*24*hourMS)
	return e
}

// syncBuffer is a bytes.Buffer safe for the concurrent writes of a logger.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.String()
}

// captureLog sends the default slog logger to a buffer until the test ends
// (no test of this package runs in parallel).
func captureLog(t *testing.T) *syncBuffer {
	t.Helper()
	buf := &syncBuffer{}
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(buf, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })
	return buf
}

// setRollupMark stores the hourly rollup watermark the maintenance runner
// would record (maintenance.HourlyRollupMark reads it back).
func (e *schedEnv) setRollupMark(t *testing.T, ms int64) {
	t.Helper()
	if err := e.st.SetSetting(context.Background(), "maint.rollup_1h", strconv.FormatInt(ms, 10)); err != nil {
		t.Fatal(err)
	}
}

// restart replaces the service (and its in-memory state) with one whose
// fake clock starts at start.
func (e *schedEnv) restart(start time.Time) {
	e.clk = clock.NewFake(start)
	e.svc = NewService(e.st, e.out, e.clk, "https://ovp.example.com/")
}

// update changes the stored report.
func (e *schedEnv) update(t *testing.T, change func(r *store.Report)) {
	t.Helper()
	r, err := e.st.GetReport(context.Background(), e.id)
	if err != nil {
		t.Fatal(err)
	}
	change(r)
	if err := e.st.UpdateReport(context.Background(), r); err != nil {
		t.Fatal(err)
	}
}

func (e *schedEnv) history(t *testing.T) []store.ReportDoc {
	t.Helper()
	docs, err := e.st.ListReportDocs(context.Background(), e.id)
	if err != nil {
		t.Fatal(err)
	}
	return docs
}

func (e *schedEnv) lastSent(t *testing.T) *int64 {
	t.Helper()
	r, err := e.st.GetReport(context.Background(), e.id)
	if err != nil {
		t.Fatal(err)
	}
	return r.LastSentAt
}

func TestTickSendsOnSchedule(t *testing.T) {
	e := newSchedEnv(t)
	ctx := context.Background()

	e.svc.Tick(ctx) // 08:59
	e.out.none(t)

	e.clk.Advance(time.Minute) // 09:00
	e.svc.Tick(ctx)
	m := e.out.one(t)
	if !reflect.DeepEqual(m.ids, []int64{4, 2}) {
		t.Errorf("channels = %v", m.ids)
	}
	wantURL := "https://ovp.example.com/settings/reports/" + strconv.FormatInt(e.id, 10) + "/history?period=" + strconv.FormatInt(e.f.start, 10)
	if m.msg.Event != notify.EventReport || m.msg.Severity != "info" || m.msg.URL != wantURL ||
		m.msg.Title != "周报：Weekly ops（2027-02-22 – 2027-02-28）" || !m.msg.At.Equal(e.slot) ||
		!strings.Contains(m.msg.HTML, `<html lang="zh-CN">`) || !strings.HasPrefix(m.msg.Body, "设备数：3") {
		t.Fatalf("message = %+v", m.msg)
	}
	if got := e.lastSent(t); got == nil || *got != e.slot.UnixMilli() {
		t.Fatalf("last_sent_at = %v", got)
	}
	docs, err := e.st.ListReportDocs(ctx, e.id)
	if err != nil || len(docs) != 1 || docs[0].PeriodStart != e.f.start {
		t.Fatalf("history = %+v (%v)", docs, err)
	}
	var doc Doc
	if err := json.Unmarshal([]byte(docs[0].JSON), &doc); err != nil || doc.Alerts.Total != 5 || doc.Locale != "zh-CN" {
		t.Fatalf("stored doc = %+v (%v)", doc, err)
	}

	e.clk.Advance(time.Minute) // 09:01: already sent
	e.svc.Tick(ctx)
	e.out.none(t)
}

func TestTickCatchUpAndSkip(t *testing.T) {
	e := newSchedEnv(t)
	ctx := context.Background()
	e.clk.Advance(time.Minute)
	e.svc.Tick(ctx)
	e.out.one(t)

	// The hub was down over the next Monday 09:00 and comes back at 14:00: sent late.
	e.clk.Advance(7*24*time.Hour + 5*time.Hour)
	e.svc.Tick(ctx)
	m := e.out.one(t)
	if !strings.Contains(m.msg.URL, "period="+strconv.FormatInt(e.f.end, 10)) {
		t.Fatalf("catch-up covers the wrong week: %s", m.msg.URL)
	}
	sentLate := e.clk.Now().UnixMilli()

	// The week after, it comes back at 16:01, seven hours late: skipped for good.
	e.clk.Advance(7*24*time.Hour + 2*time.Hour + time.Minute)
	e.svc.Tick(ctx)
	e.out.none(t)
	if got := e.lastSent(t); got == nil || *got != sentLate {
		t.Fatalf("last_sent_at = %v, want %d", got, sentLate)
	}
	docs, _ := e.st.ListReportDocs(ctx, e.id)
	if len(docs) != 2 {
		t.Fatalf("%d documents in the history, want 2", len(docs))
	}
}

// TestTickLateSendAcrossPeriodBoundary: decision P5-s. A weekly report due
// Sundays 23:30 UTC goes out late, after midnight, so the send falls into
// the next period. Ticking every ten minutes for four weeks after that, every
// week is reported exactly once and in order: the late send neither makes
// the next week look sent nor sends a week twice.
func TestTickLateSendAcrossPeriodBoundary(t *testing.T) {
	e := newSchedEnv(t)
	ctx := context.Background()
	e.update(t, func(r *store.Report) { r.SendWeekday, r.SendMinute = 7, 23*60+30 })
	// The hub was down over the Sunday 2027-02-28 23:30 slot (the week of
	// 2027-02-15) and comes back at Monday 01:00.
	e.restart(time.UnixMilli(e.f.end + hourMS))
	weeks := e.runFor(t, 4*7*24*time.Hour, 10*time.Minute)
	week := 7 * 24 * hourMS
	want := []int64{e.f.prev, e.f.start, e.f.end, e.f.end + week, e.f.end + 2*week}
	if !reflect.DeepEqual(weeks, want) {
		t.Fatalf("reported weeks %v, want %v", weeks, want)
	}
	r, err := e.st.GetReport(ctx, e.id)
	if err != nil || r.LastPeriodStart == nil || *r.LastPeriodStart != e.f.end+2*week {
		t.Fatalf("last_period_start = %v (%v), want %d", r.LastPeriodStart, err, e.f.end+2*week)
	}
}

// runFor ticks every step for d (both ends included) and returns the start
// of the period of every report sent, in order. Nothing may be logged as
// skipped meanwhile.
func (e *schedEnv) runFor(t *testing.T, d, step time.Duration) []int64 {
	t.Helper()
	var periods []int64
	for end := e.clk.Now().Add(d); !e.clk.Now().After(end); e.clk.Advance(step) {
		e.svc.Tick(context.Background())
		select {
		case m := <-e.out.ch:
			i := strings.LastIndex(m.msg.URL, "period=")
			if i < 0 {
				t.Fatalf("no period in %q", m.msg.URL)
			}
			ms, err := strconv.ParseInt(m.msg.URL[i+len("period="):], 10, 64)
			if err != nil {
				t.Fatalf("no period in %q", m.msg.URL)
			}
			periods = append(periods, ms)
		default:
		}
	}
	if logs := e.logs.String(); strings.Contains(logs, "skipped") {
		t.Fatalf("a send was logged as skipped:\n%s", logs)
	}
	return periods
}

// TestTickMonthlyLateSendAcrossPeriodBoundary: decision P5-s for a monthly
// report due on the 28th at 23:30 UTC. The February 28 slot (January) goes
// out late, on March 1; every month after it is still reported exactly once.
func TestTickMonthlyLateSendAcrossPeriodBoundary(t *testing.T) {
	e := newSchedEnv(t)
	e.update(t, func(r *store.Report) { r.Period, r.SendDay, r.SendMinute = "monthly", 28, 23*60+30 })
	e.restart(time.UnixMilli(e.f.end + hourMS)) // Monday 2027-03-01 01:00
	got := e.runFor(t, (31+30+31)*24*time.Hour, 30*time.Minute)
	month := func(m time.Month) int64 { return time.Date(2027, m, 1, 0, 0, 0, 0, time.UTC).UnixMilli() }
	if want := []int64{month(1), month(2), month(3), month(4)}; !reflect.DeepEqual(got, want) {
		t.Fatalf("reported months %v, want %v", got, want)
	}
}

// TestTickScheduleEditAfterSend: the time zone is edited right after a
// scheduled send, twice. The week just reported is not sent again in the
// new zone (and not logged as skipped), and the next week goes out once, at
// the new zone's time.
func TestTickScheduleEditAfterSend(t *testing.T) {
	e := newSchedEnv(t)        // weekly, Mondays 09:00 UTC
	e.clk.Advance(time.Minute) // 2027-03-01 09:00 (at 08:59 the slot of a week before is logged as missed)
	if got := e.runFor(t, 0, time.Minute); !reflect.DeepEqual(got, []int64{e.f.start}) {
		t.Fatalf("reported %v, want the week of %d", got, e.f.start)
	}
	berlin, ny := mustLoc(t, "Europe/Berlin"), mustLoc(t, "America/New_York")

	e.update(t, func(r *store.Report) { r.TZ = "Europe/Berlin" }) // 09:01 UTC is 10:01 in Berlin
	// For a week: one send, at 09:00 Berlin (08:00 UTC) on Monday 2027-03-08.
	got := e.runFor(t, 7*24*time.Hour-10*time.Minute, 10*time.Minute)
	if want := []int64{time.Date(2027, 3, 1, 0, 0, 0, 0, berlin).UnixMilli()}; !reflect.DeepEqual(got, want) {
		t.Fatalf("after the edit to Berlin reported %v, want %v", got, want)
	}
	slot := time.Date(2027, 3, 8, 8, 0, 0, 0, time.UTC).UnixMilli() // the ticks run at 09:01 + n*10min
	if at := e.lastSent(t); at == nil || *at < slot || *at >= slot+10*60_000 {
		t.Fatalf("last_sent_at = %v, want the first tick after Monday 08:00 UTC", at)
	}

	// New York is five hours behind UTC: its Monday 09:00 (14:00 UTC) would
	// report the same week again.
	e.update(t, func(r *store.Report) { r.TZ = "America/New_York" })
	got = e.runFor(t, 7*24*time.Hour, 10*time.Minute) // until about 2027-03-15 09:00 UTC
	if len(got) != 0 {
		t.Fatalf("after the edit to New York reported %v, want nothing this week", got)
	}
	got = e.runFor(t, 6*time.Hour, 10*time.Minute) // DST began on March 14: 09:00 EDT is 13:00 UTC
	if want := []int64{time.Date(2027, 3, 8, 0, 0, 0, 0, ny).UnixMilli()}; !reflect.DeepEqual(got, want) {
		t.Fatalf("the next week in New York: reported %v, want %v", got, want)
	}
}

func TestTickSkipsDisabled(t *testing.T) {
	e := newSchedEnv(t)
	r, err := e.st.GetReport(context.Background(), e.id)
	if err != nil {
		t.Fatal(err)
	}
	r.Enabled = false
	if err := e.st.UpdateReport(context.Background(), r); err != nil {
		t.Fatal(err)
	}
	e.clk.Advance(time.Minute)
	e.svc.Tick(context.Background())
	e.out.none(t)
}

func TestSendNowKeepsSchedule(t *testing.T) {
	e := newSchedEnv(t)
	// Saturday 08:59: the last complete week is the one before the fixture week.
	e.clk = clock.NewFake(e.slot.Add(-2*24*time.Hour - time.Minute))
	e.svc = NewService(e.st, e.out, e.clk, "https://ovp.example.com/")
	doc, err := e.svc.SendNow(context.Background(), e.id)
	if err != nil {
		t.Fatal(err)
	}
	if doc.PeriodStart != e.f.prev {
		t.Fatalf("send-now covered [%d, %d), want the week starting %d", doc.PeriodStart, doc.PeriodEnd, e.f.prev)
	}
	e.out.one(t)
	if got := e.lastSent(t); got != nil {
		t.Fatalf("send-now changed last_sent_at to %d", *got)
	}
	// The scheduled send still happens on Monday.
	e.clk.Advance(2*24*time.Hour + time.Minute)
	e.svc.Tick(context.Background())
	e.out.one(t)

	if _, err := e.svc.SendNow(context.Background(), e.id+100); err == nil {
		t.Fatal("send-now of a missing report succeeded")
	}
}

func TestRunChecksEveryMinute(t *testing.T) {
	e := newSchedEnv(t)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { e.svc.Run(ctx); close(done) }()

	e.clk.BlockUntil(1) // the first check ran and the ticker is waiting
	e.out.none(t)
	e.clk.Advance(time.Minute)
	e.out.one(t)

	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not stop")
	}
}

// TestTickWaitsForTheRollup: decision P5-h. A slot shortly after the period
// end is postponed until two hours have passed and the hourly rollup has
// moved two hours past the period end, then sent.
func TestTickWaitsForTheRollup(t *testing.T) {
	e := newSchedEnv(t)
	ctx := context.Background()
	e.update(t, func(r *store.Report) { r.SendMinute = 30 }) // Mondays 00:30 UTC
	end := time.UnixMilli(e.f.end)
	e.restart(end.Add(30 * time.Minute))

	e.svc.Tick(ctx) // 00:30: the rollup is (impossibly) ready, but the period ended only 30 minutes ago
	e.out.none(t)

	e.setRollupMark(t, e.f.end+hourMS)
	e.clk.Advance(90 * time.Minute) // 02:00, but the rollup is behind
	e.svc.Tick(ctx)
	e.out.none(t)
	if got := e.lastSent(t); got != nil || len(e.history(t)) != 0 {
		t.Fatalf("a postponed report was recorded: last_sent_at %v, %d documents", got, len(e.history(t)))
	}

	e.setRollupMark(t, e.f.end+2*hourMS)
	e.svc.Tick(ctx)
	m := e.out.one(t)
	if !m.msg.At.Equal(e.clk.Now()) || !strings.HasSuffix(m.msg.URL, "period="+strconv.FormatInt(e.f.start, 10)) {
		t.Fatalf("message = %v %s", m.msg.At, m.msg.URL)
	}
	if got := e.lastSent(t); got == nil || *got != e.clk.Now().UnixMilli() {
		t.Fatalf("last_sent_at = %v", got)
	}
	e.clk.Advance(time.Minute)
	e.svc.Tick(ctx)
	e.out.none(t)
}

// TestTickPostponedPastCatchUpIsSkipped: a report still waiting for the
// rollup when its catch-up window closes is not sent for that period.
func TestTickPostponedPastCatchUpIsSkipped(t *testing.T) {
	e := newSchedEnv(t)
	ctx := context.Background()
	e.setRollupMark(t, e.f.end+hourMS) // stuck
	e.clk.Advance(time.Minute)         // 09:00
	e.svc.Tick(ctx)
	e.out.none(t)
	e.clk.Advance(CatchUp) // 15:00: still inside the window, still postponed
	e.svc.Tick(ctx)
	e.out.none(t)

	e.clk.Advance(time.Minute) // 15:01: the window has closed, the rollup is still stuck
	e.svc.Tick(ctx)
	e.out.none(t)
	if got := e.lastSent(t); got != nil || len(e.history(t)) != 0 {
		t.Fatalf("a skipped report was recorded: last_sent_at %v, %d documents", got, len(e.history(t)))
	}
	// The skip names the rollup as its cause, so that a stalled maintenance
	// runner can be found from the log.
	if logs := e.logs.String(); !strings.Contains(logs, "scheduled send skipped") ||
		!strings.Contains(logs, "check the maintenance runner") || !strings.Contains(logs, "rollup_mark=") {
		t.Fatalf("the skip does not name the rollup:\n%s", logs)
	}

	e.setRollupMark(t, e.f.end+15*hourMS)
	e.clk.Advance(time.Minute) // 15:02: rolled up now, but too late
	e.svc.Tick(ctx)
	e.out.none(t)
	if got := e.lastSent(t); got != nil || len(e.history(t)) != 0 {
		t.Fatalf("a skipped report was recorded: last_sent_at %v, %d documents", got, len(e.history(t)))
	}
}

// TestTickSkipWithoutRollupCause: a slot missed while the hub was down,
// with the rollup caught up, is logged without blaming the rollup.
func TestTickSkipWithoutRollupCause(t *testing.T) {
	e := newSchedEnv(t)
	e.restart(e.slot.Add(CatchUp + time.Minute))
	e.svc.Tick(context.Background())
	e.out.none(t)
	logs := e.logs.String()
	if !strings.Contains(logs, "scheduled send skipped") || strings.Contains(logs, "maintenance runner") {
		t.Fatalf("log:\n%s", logs)
	}
}

// TestTickRecordsBeforeDelivering: at most once. last_sent_at is already
// stored when the report is handed to the dispatcher, so a crash after the
// hand-over loses the report instead of sending it twice.
func TestTickRecordsBeforeDelivering(t *testing.T) {
	e := newSchedEnv(t)
	rec := &recordingSender{st: e.st, id: e.id}
	e.svc = NewService(e.st, rec, e.clk, "")
	e.clk.Advance(time.Minute)
	e.svc.Tick(context.Background())
	if rec.calls != 1 || rec.lastSent == nil || *rec.lastSent != e.slot.UnixMilli() {
		t.Fatalf("Send called %d times; last_sent_at at the hand-over = %v, want %d", rec.calls, rec.lastSent, e.slot.UnixMilli())
	}
	if rec.msg.URL != "" || strings.Contains(rec.msg.HTML, "<a ") {
		t.Fatalf("a panel link without a public URL: %q", rec.msg.URL)
	}
}

// recordingSender reads the report's last_sent_at when it is handed a message.
type recordingSender struct {
	st       *store.Store
	id       int64
	calls    int
	lastSent *int64
	msg      notify.Message
}

func (s *recordingSender) Send(_ []int64, msg notify.Message) {
	s.calls++
	s.msg = msg
	if r, err := s.st.GetReport(context.Background(), s.id); err == nil {
		s.lastSent = r.LastSentAt
	}
}

// TestTickRetriesAFailedGeneration: nothing is recorded or sent when the
// report cannot be generated; the next pass tries again.
func TestTickRetriesAFailedGeneration(t *testing.T) {
	e := newSchedEnv(t)
	ctx := context.Background()
	fail := true
	e.svc.testHook = func(step string) error {
		if step == "built" && fail {
			return errors.New("injected failure")
		}
		return nil
	}
	e.clk.Advance(time.Minute)
	e.svc.Tick(ctx)
	e.out.none(t)
	if got := e.lastSent(t); got != nil || len(e.history(t)) != 0 {
		t.Fatalf("a failed generation was recorded: last_sent_at %v, %d documents", got, len(e.history(t)))
	}
	fail = false
	e.clk.Advance(time.Minute)
	e.svc.Tick(ctx)
	e.out.one(t)
	if got := e.lastSent(t); got == nil || *got != e.clk.Now().UnixMilli() {
		t.Fatalf("last_sent_at = %v", got)
	}
}

// TestTickReportChangedWhileGenerating: the report is read again after the
// (slow) generation. A report deleted, replaced by a new report with the
// same id, disabled or edited meanwhile is neither stored, recorded nor sent.
func TestTickReportChangedWhileGenerating(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		name   string
		change func(t *testing.T, e *schedEnv)
		retry  bool // the next pass sends the (changed) report
	}{
		{"deleted", func(t *testing.T, e *schedEnv) {
			if err := e.st.DeleteReport(ctx, e.id); err != nil {
				t.Fatal(err)
			}
		}, false},
		{"id reused", func(t *testing.T, e *schedEnv) {
			if err := e.st.DeleteReport(ctx, e.id); err != nil {
				t.Fatal(err)
			}
			id, err := e.st.CreateReport(ctx, &store.Report{Name: "Someone else's", Period: "weekly", SendWeekday: 3,
				SendDay: 1, SendMinute: 540, TZ: "UTC", ScopeType: "global", ChannelIDs: []int64{9}, Locale: "en",
				Enabled: true, CreatedAt: e.clk.Now().UnixMilli()})
			if err != nil || id != e.id {
				t.Fatalf("new report id %d (%v), want the reused id %d", id, err, e.id)
			}
		}, false},
		{"disabled", func(t *testing.T, e *schedEnv) { e.update(t, func(r *store.Report) { r.Enabled = false }) }, false},
		{"edited", func(t *testing.T, e *schedEnv) { e.update(t, func(r *store.Report) { r.ChannelIDs = []int64{7} }) }, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := newSchedEnv(t)
			e.svc.testHook = func(step string) error {
				if step == "built" {
					e.svc.testHook = nil
					c.change(t, e)
				}
				return nil
			}
			e.clk.Advance(time.Minute)
			e.svc.Tick(ctx)
			e.out.none(t)
			if docs, err := e.st.ListReportDocs(ctx, e.id); err != nil || len(docs) != 0 {
				t.Fatalf("history = %d documents (%v), want none", len(docs), err)
			}
			if r, err := e.st.GetReport(ctx, e.id); err == nil && r.LastSentAt != nil {
				t.Fatalf("last_sent_at = %d", *r.LastSentAt)
			}

			e.clk.Advance(time.Minute)
			e.svc.Tick(ctx)
			if !c.retry {
				e.out.none(t)
				return
			}
			if m := e.out.one(t); !reflect.DeepEqual(m.ids, []int64{7}) {
				t.Fatalf("retry went to %v", m.ids)
			}
		})
	}
}

// TestTickDeletedBeforeRecording: when last_sent_at cannot be recorded
// (here: the report was deleted after its document was stored), nothing is
// sent.
func TestTickDeletedBeforeRecording(t *testing.T) {
	e := newSchedEnv(t)
	ctx := context.Background()
	e.svc.testHook = func(step string) error {
		if step == "saved" {
			if err := e.st.DeleteReport(ctx, e.id); err != nil {
				t.Fatal(err)
			}
		}
		return nil
	}
	e.clk.Advance(time.Minute)
	e.svc.Tick(ctx)
	e.out.none(t)
	if _, err := e.st.GetReport(ctx, e.id); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("GetReport: %v", err)
	}
}

// TestSendNowWaitsForTheRollup: decision P5-h for send-now. While the
// latest period is still being rolled up, send-now refuses with
// ErrRollingUp and sends nothing.
func TestSendNowWaitsForTheRollup(t *testing.T) {
	e := newSchedEnv(t)
	ctx := context.Background()
	e.restart(time.UnixMilli(e.f.end + hourMS)) // Monday 01:00: the week ended an hour ago
	if _, err := e.svc.SendNow(ctx, e.id); !errors.Is(err, ErrRollingUp) {
		t.Fatalf("send-now one hour after the period: %v, want ErrRollingUp", err)
	}
	e.setRollupMark(t, e.f.end+hourMS)
	e.clk.Advance(time.Hour) // 02:00, the rollup is behind
	if _, err := e.svc.SendNow(ctx, e.id); !errors.Is(err, ErrRollingUp) {
		t.Fatalf("send-now with the rollup behind: %v, want ErrRollingUp", err)
	}
	e.out.none(t)
	if n := len(e.history(t)); n != 0 {
		t.Fatalf("%d documents stored", n)
	}

	e.setRollupMark(t, e.f.end+2*hourMS)
	doc, err := e.svc.SendNow(ctx, e.id)
	if err != nil || doc.PeriodStart != e.f.start {
		t.Fatalf("send-now = %v, %v", doc, err)
	}
	e.out.one(t)
}

// TestSendNowRateLimited: preflight B7. One send-now per report per
// SendNowInterval; the limit belongs to the report, not to its id.
func TestSendNowRateLimited(t *testing.T) {
	e := newSchedEnv(t)
	ctx := context.Background()
	e.restart(e.slot)
	if _, err := e.svc.SendNow(ctx, e.id); err != nil {
		t.Fatal(err)
	}
	e.out.one(t)
	if _, err := e.svc.SendNow(ctx, e.id); !errors.Is(err, ErrRateLimited) {
		t.Fatalf("second send-now: %v, want ErrRateLimited", err)
	}
	e.clk.Advance(SendNowInterval - time.Second)
	if _, err := e.svc.SendNow(ctx, e.id); !errors.Is(err, ErrRateLimited) {
		t.Fatalf("send-now after %v: %v, want ErrRateLimited", SendNowInterval-time.Second, err)
	}
	e.out.none(t)
	e.clk.Advance(time.Second)
	if _, err := e.svc.SendNow(ctx, e.id); err != nil {
		t.Fatalf("send-now after %v: %v", SendNowInterval, err)
	}
	e.out.one(t)

	// A new report that takes the id of a deleted one is not limited by it.
	if err := e.st.DeleteReport(ctx, e.id); err != nil {
		t.Fatal(err)
	}
	id, err := e.st.CreateReport(ctx, &store.Report{Name: "New", Period: "weekly", SendWeekday: 1, SendDay: 1,
		SendMinute: 540, TZ: "UTC", ScopeType: "global", Locale: "en", Enabled: true, CreatedAt: e.clk.Now().UnixMilli()})
	if err != nil || id != e.id {
		t.Fatalf("new report id %d (%v), want the reused id %d", id, err, e.id)
	}
	if _, err := e.svc.SendNow(ctx, id); err != nil {
		t.Fatalf("send-now of the new report: %v", err)
	}
	e.out.one(t)
}

// TestSendNowRefusesDisabled: a disabled report is never generated or sent,
// not even on request (decision P5-l: a report whose last channel was
// deleted is disabled with an empty list, which would mean every channel).
func TestSendNowRefusesDisabled(t *testing.T) {
	e := newSchedEnv(t)
	e.update(t, func(r *store.Report) { r.Enabled = false; r.ChannelIDs = nil })
	if _, err := e.svc.SendNow(context.Background(), e.id); !errors.Is(err, ErrDisabled) {
		t.Fatalf("send-now of a disabled report: %v, want ErrDisabled", err)
	}
	e.out.none(t)
	if n := len(e.history(t)); n != 0 {
		t.Fatalf("%d documents stored", n)
	}
}

// TestSendNowAndTickConcurrently runs the scheduler and send-now at the same
// time (for the race detector): s.mu serialises them.
func TestSendNowAndTickConcurrently(t *testing.T) {
	e := newSchedEnv(t)
	ctx := context.Background()
	e.clk.Advance(time.Minute) // 09:00
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(2)
		go func() { defer wg.Done(); e.svc.Tick(ctx) }()
		go func() { defer wg.Done(); _, _ = e.svc.SendNow(ctx, e.id) }()
	}
	wg.Wait()
	// One scheduled send and one send-now; the other send-nows are rate limited.
	if n := len(e.out.ch); n != 2 {
		t.Fatalf("%d messages sent, want 2", n)
	}
	if got := e.lastSent(t); got == nil || *got != e.slot.UnixMilli() {
		t.Fatalf("last_sent_at = %v", got)
	}
}
