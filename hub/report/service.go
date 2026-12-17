package report

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"reflect"
	"strings"
	"sync"
	"time"

	"github.com/tsix2019/omniviewplus/hub/maintenance"
	"github.com/tsix2019/omniviewplus/hub/notify"
	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/clock"
)

// CatchUp is how late a missed scheduled send may still go out (phase 5
// spec, section 5: "within 6 hours after start-up, otherwise skipped").
const CatchUp = 6 * time.Hour

// SettleTime is how long after the end of a period its report waits at
// least (decision P5-h). The maintenance runner redoes the last two complete
// hours of the hourly rollup, so the numbers of a younger period may still
// change after the report was sent.
const SettleTime = 2 * time.Hour

// SendNowInterval is the shortest time between two send-now requests for
// the same report (preflight B7): every request generates the report and
// sends it to every channel of the report.
const SendNowInterval = time.Minute

var (
	// ErrDisabled: a disabled report is never generated or sent, not even on
	// request. A report whose last channel was deleted is disabled with an
	// empty channel list (decision P5-l), which would mean every channel.
	ErrDisabled = errors.New("report is disabled")
	// ErrRollingUp: the latest complete period ended less than SettleTime
	// ago, or the hourly rollup has not yet moved SettleTime past its end
	// (decision P5-h). Send-now is refused until then.
	ErrRollingUp = errors.New("the latest period's data is still being rolled up")
	// ErrRateLimited: the report was sent on request less than
	// SendNowInterval ago (preflight B7).
	ErrRateLimited = errors.New("the report was sent on request less than a minute ago")
	// ErrChanged: the report was edited while it was being generated; the
	// generated document no longer matches it and is neither stored nor sent.
	ErrChanged = errors.New("the report was changed while it was being generated")
	// ErrBadSchedule: the stored schedule cannot be used (for example a time
	// zone the hub can no longer load). The API refuses such values, so this
	// means the row was written some other way; saving the report again
	// fixes it.
	ErrBadSchedule = errors.New("the report's schedule is invalid")
)

// Sender delivers a notification; *notify.Dispatcher satisfies it. Send
// only hands the message over: delivery happens later, in memory.
type Sender interface {
	Send(channelIDs []int64, msg notify.Message)
}

// reportKey identifies one report across id reuse: SQLite hands the id of a
// deleted report to the next one, the creation time tells them apart.
type reportKey struct{ id, createdAt int64 }

func keyOf(r *store.Report) reportKey { return reportKey{r.ID, r.CreatedAt} }

// note is a log line already written for a report's slot, so that a report
// postponed or skipped for a whole slot is logged once, not every minute.
type note struct {
	due  time.Time
	what string
}

// Service generates, stores, delivers and schedules the periodic reports.
//
// Delivery is at most once. A scheduled report is stored in the history and
// recorded as sent (last_sent_at) before it is handed to the Sender. The
// dispatcher queues, retries and, under its rate limit, holds messages in
// memory only, so a report not yet delivered when the hub stops is lost and,
// being recorded, not sent again; the same holds for a crash between the
// record and the hand-over. The panel's history still has the document.
type Service struct {
	st        *store.Store
	send      Sender
	clk       clock.Clock
	publicURL string
	// mu: one generation at a time, so the scheduler and send-now never race
	// on a report. The API's create, update and delete hold it too, so a
	// report cannot be replaced by a new one that reuses its id between the
	// last check of a generation and the writes that follow it.
	mu sync.Mutex

	// Guarded by mu and keyed by reportKey, so a report that reuses the id
	// of a deleted one inherits nothing; Tick drops the entries of reports
	// that no longer exist.
	sentNow map[reportKey]time.Time // time of the last send-now (B7)
	noted   map[reportKey]note

	// testHook, when set (tests only), runs at the named step of a
	// generation: "built" after Build and Render, "saved" after the document
	// was stored. An error from it fails the generation at that step.
	testHook func(step string) error
}

// NewService creates the report service. publicURL is the panel's public
// address (config PublicURL); without it messages carry no panel link.
func NewService(st *store.Store, send Sender, clk clock.Clock, publicURL string) *Service {
	return &Service{st: st, send: send, clk: clk, publicURL: strings.TrimRight(publicURL, "/"),
		sentNow: map[reportKey]time.Time{}, noted: map[reportKey]note{}}
}

// verdict is what the scheduler does with a report's latest slot.
type verdict int

const (
	notDue  verdict = iota // no slot, or its period is already sent
	sendDue                // send the period of the slot now
	missed                 // the slot is more than CatchUp in the past: skipped for good
)

// zoneSlack is how far apart two instants may be and still be the same
// local midnight in different time zones (UTC-12 to UTC+14 is 26 hours). A
// report's last period was computed in the zone it had then; after a time
// zone edit the same calendar week or month starts at another instant.
const zoneSlack = 26 * time.Hour

// judge applies definition 4 of part D to the latest slot not after now. A
// slot is judged by the period it would report, compared with the periods
// the last two scheduled sends reported (last_period_* and prev_period_*,
// decision P5-s and phase 6 item 13), and not only by the time of the last
// send: a send that ran late (hub down, retries within CatchUp) may fall
// into the next period, and that must not make the next period look sent.
//   - nothing to do when the schedule has no slot (zero time) or the slot is
//     not after max(created_at, last_sent_at): a slot at or before the last
//     send was handled by it. This does not undo P5-s: a late send is at
//     most CatchUp after its slot, the next slot days later;
//   - nothing to do when either remembered period covers the slot's period
//     (see reported). Against a period of the same kind (week or month):
//     the slot's period starts no later than it, allowing for a time zone
//     shift (zoneSlack), so it is the same period (the schedule was moved
//     within a period, a DST overlap repeated the local time, or the time
//     zone was edited after the send) or an earlier one (the schedule was
//     moved back);
//   - against a period of the other kind (the report switched between weekly
//     and monthly): the slot's period ends by its start or lies within it (a
//     week of a reported month). A period neither remembered one covers is
//     a different report and is sent. With two periods remembered, switching
//     weekly -> monthly -> weekly (or back) with a send in between does not
//     send the earlier period again either, so no period is sent twice;
//   - missed when the slot is more than CatchUp in the past (exactly CatchUp
//     is still sent).
func judge(r *store.Report, s Schedule, now time.Time) (due time.Time, v verdict) {
	due = s.LastDue(now)
	if due.IsZero() {
		return due, notDue
	}
	ref := r.CreatedAt
	if r.LastSentAt != nil && *r.LastSentAt > ref {
		ref = *r.LastSentAt
	}
	if due.UnixMilli() <= ref {
		return due, notDue
	}
	p := s.PeriodBefore(due)
	if r.LastPeriodStart != nil && reported(p, *r.LastPeriodStart, r.LastPeriodEnd) {
		return due, notDue
	}
	if r.PrevPeriodStart != nil && reported(p, *r.PrevPeriodStart, r.PrevPeriodEnd) {
		return due, notDue
	}
	if now.Sub(due) > CatchUp {
		return due, missed
	}
	return due, sendDue
}

// reported reports whether period p was covered by a reported period
// [start, end) (the last or the previous one, see judge):
//   - p is of the same kind (both weeks or both months; without end the
//     kind is assumed the same): p is that period or an earlier one, compared
//     by start with zoneSlack, since the time zone may have changed;
//   - p is of the other kind (the report switched between weekly and
//     monthly): p ends by the reported one's start, or lies within it.
func reported(p Period, start int64, end *int64) bool {
	ps, pe := p.Start.UnixMilli(), p.End.UnixMilli()
	if end == nil || isWeek(pe-ps) == isWeek(*end-start) {
		return ps <= start+zoneSlack.Milliseconds()
	}
	return pe <= start || (ps >= start && pe <= *end)
}

// isWeek tells a week (7 days, ± an hour of DST) from a month (28 days or more).
func isWeek(ms int64) bool { return ms < 8*24*time.Hour.Milliseconds() }

// decide reports whether the scheduled send of r is due at now and which
// slot it is for (see judge).
func decide(r *store.Report, s Schedule, now time.Time) (due time.Time, send bool) {
	due, v := judge(r, s, now)
	return due, v == sendDue
}

// panelURL links to one stored report in the panel, or "" without a public URL.
func (s *Service) panelURL(reportID, periodStart int64) string {
	if s.publicURL == "" {
		return ""
	}
	return fmt.Sprintf("%s/settings/reports/%d/history?period=%d", s.publicURL, reportID, periodStart)
}

func (s *Service) hook(step string) error {
	if s.testHook == nil {
		return nil
	}
	return s.testHook(step)
}

// rolledUp reports whether period p is ready to be reported at now
// (decision P5-h): SettleTime has passed since its end, and the hourly
// rollup has moved SettleTime past its end, so that no hour of the period
// is rebuilt later (the runner redoes the last two complete hours) and an
// hour bucket that straddles a half-hour zone's period end is complete.
// The rollup progress is the maintenance runner's watermark, read through
// maintenance.HourlyRollupMark; the report never triggers a rollup itself.
func (s *Service) rolledUp(ctx context.Context, p Period, now time.Time) (bool, error) {
	settled := p.End.Add(SettleTime)
	if now.Before(settled) {
		return false, nil
	}
	mark, ok, err := maintenance.HourlyRollupMark(ctx, s.st)
	if err != nil {
		return false, err
	}
	return ok && mark >= settled.UnixMilli(), nil
}

// unchanged reads r again after the (slow) generation: ErrNotFound if it
// was deleted or its id now belongs to another report, ErrDisabled if it
// was disabled, ErrChanged if anything else but last_sent_at and the
// reported periods differs.
func (s *Service) unchanged(ctx context.Context, r *store.Report) error {
	cur, err := s.st.GetReport(ctx, r.ID)
	if err != nil {
		return err
	}
	if cur.CreatedAt != r.CreatedAt {
		return store.ErrNotFound
	}
	if !cur.Enabled {
		return ErrDisabled
	}
	a, b := *cur, *r
	a.LastSentAt, b.LastSentAt = nil, nil
	a.LastPeriodStart, b.LastPeriodStart = nil, nil
	a.LastPeriodEnd, b.LastPeriodEnd = nil, nil
	a.PrevPeriodStart, b.PrevPeriodStart = nil, nil
	a.PrevPeriodEnd, b.PrevPeriodEnd = nil, nil
	if !reflect.DeepEqual(a, b) {
		return ErrChanged
	}
	return nil
}

// prepare builds the report of period p, renders it and stores it in the
// history (replacing the document of the same period). It returns the
// document and the message to deliver. Before storing, it checks that r is
// still the stored report (unchanged); SaveReportDoc itself refuses a report
// deleted after that check. The caller holds s.mu.
func (s *Service) prepare(ctx context.Context, r *store.Report, p Period, now time.Time) (*Doc, notify.Message, error) {
	doc, err := Build(ctx, s.st, r, p, now)
	if err != nil {
		return nil, notify.Message{}, fmt.Errorf("build: %w", err)
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		return nil, notify.Message{}, fmt.Errorf("encode: %w", err)
	}
	link := panelLink(s.panelURL(r.ID, doc.PeriodStart))
	out, err := Render(doc, link)
	if err != nil {
		return nil, notify.Message{}, fmt.Errorf("render: %w", err)
	}
	if err := s.hook("built"); err != nil {
		return nil, notify.Message{}, err
	}
	if err := s.unchanged(ctx, r); err != nil {
		return nil, notify.Message{}, err
	}
	if err := s.st.SaveReportDoc(ctx, r.ID, doc.PeriodStart, string(raw)); err != nil {
		return nil, notify.Message{}, fmt.Errorf("save: %w", err)
	}
	if err := s.hook("saved"); err != nil {
		return nil, notify.Message{}, err
	}
	msg := notify.Message{
		Event: notify.EventReport, Severity: "info", Title: out.Title, Body: out.Text, URL: link, HTML: out.HTML, At: now,
		Lang: r.Locale,
	}
	return doc, msg, nil
}

// noteOnce logs once per report, slot and kind of message.
func (s *Service) noteOnce(key reportKey, due time.Time, what string, log func()) {
	n := note{due, what}
	if s.noted[key] == n {
		return
	}
	s.noted[key] = n
	log()
}

// Tick runs one scheduling pass: every enabled report whose slot is due is
// generated, stored, recorded as sent and handed to the Sender, in that
// order (see Service for the at-most-once consequences). The period is the
// one before the slot, not the one before now: a late send may already be
// in the next period.
//
// A report is postponed while its period is not rolled up (P5-h) and retried
// after a failed generation, every minute until the CatchUp window of the
// slot closes. Nothing is sent when last_sent_at cannot be recorded, or when
// the report was deleted, disabled or edited during the generation.
func (s *Service) Tick(ctx context.Context) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.clk.Now()
	reports, err := s.st.ListReports(ctx)
	if err != nil {
		if ctx.Err() == nil {
			slog.Error("report: list reports", "err", err)
		}
		return
	}
	live := make(map[reportKey]bool, len(reports))
	for i := range reports {
		r := &reports[i]
		key := keyOf(r)
		live[key] = true
		if !r.Enabled {
			continue
		}
		sch, err := ScheduleOf(r)
		if err != nil {
			s.noteOnce(key, time.Time{}, "schedule", func() { slog.Error("report: bad schedule", "report", r.ID, "err", err) })
			continue
		}
		due, v := judge(r, sch, now)
		if v == missed {
			s.noteOnce(key, due, "missed", func() { s.logMissed(ctx, r.ID, sch.PeriodBefore(due), due, now) })
		}
		if v != sendDue {
			continue
		}
		p := sch.PeriodBefore(due)
		ready, err := s.rolledUp(ctx, p, now)
		if err != nil {
			if ctx.Err() == nil {
				slog.Error("report: read rollup progress", "report", r.ID, "err", err)
			}
			continue
		}
		if !ready {
			s.noteOnce(key, due, "postponed", func() {
				slog.Info("report: postponed until the period's data is rolled up", "report", r.ID, "slot", due,
					"period_end", p.End)
			})
			continue
		}
		if err := s.sendScheduled(ctx, r, p, now); err != nil && ctx.Err() == nil {
			switch {
			case errors.Is(err, store.ErrNotFound), errors.Is(err, ErrDisabled):
				slog.Info("report: deleted or disabled while it was generated, not sent", "report", r.ID)
			case errors.Is(err, ErrChanged):
				slog.Info("report: changed while it was generated, retrying next minute", "report", r.ID)
			default:
				slog.Error("report: scheduled report failed, retrying next minute", "report", r.ID, "err", err)
			}
		}
	}
	for k := range s.noted {
		if !live[k] {
			delete(s.noted, k)
		}
	}
	for k, at := range s.sentNow {
		if !live[k] || now.Sub(at) >= SendNowInterval {
			delete(s.sentNow, k)
		}
	}
}

// logMissed logs a slot skipped for good. When the period is still not
// rolled up, the skip is (at least partly) the rollup's fault: the log says
// so, with the maintenance runner's watermark, because a stalled runner
// otherwise only shows up as reports that are never sent.
func (s *Service) logMissed(ctx context.Context, id int64, p Period, due, now time.Time) {
	attrs := []any{"report", id, "slot", due, "catch_up", CatchUp}
	if ready, err := s.rolledUp(ctx, p, now); err == nil && !ready {
		mark, ok, _ := maintenance.HourlyRollupMark(ctx, s.st)
		var markAt any = "none"
		if ok {
			markAt = time.UnixMilli(mark).UTC()
		}
		attrs = append(attrs, "cause", "the hourly rollup has not reached the period end + 2h; check the maintenance runner",
			"period_end", p.End, "rollup_mark", markAt)
	}
	slog.Warn("report: scheduled send skipped, more than the catch-up window late", attrs...)
}

// sendScheduled generates, stores, records and hands over the scheduled
// report of period p.
func (s *Service) sendScheduled(ctx context.Context, r *store.Report, p Period, now time.Time) error {
	_, msg, err := s.prepare(ctx, r, p, now)
	if err != nil {
		return err
	}
	// Recorded before the hand-over: a crash between the two loses one
	// report instead of sending it twice. If the record fails (the report
	// was deleted meanwhile, or the store is failing) nothing is sent. The
	// period is recorded with the time, and the store keeps the one before:
	// judge compares periods (P5-s, phase 6 item 13).
	if err := s.st.SetReportSent(ctx, r.ID, now.UnixMilli(), p.Start.UnixMilli(), p.End.UnixMilli()); err != nil {
		return fmt.Errorf("record send: %w", err)
	}
	s.send.Send(r.ChannelIDs, msg)
	return nil
}

// SendNow generates the report of the last complete period, stores it in
// the history and hands it to the Sender right away. It does not change
// last_sent_at, so the next scheduled send still happens. Errors:
// store.ErrNotFound (no such report, or deleted meanwhile), ErrDisabled,
// ErrRateLimited (SendNowInterval), ErrRollingUp (P5-h), ErrChanged and
// ErrBadSchedule (wrapping the cause).
func (s *Service) SendNow(ctx context.Context, id int64) (*Doc, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, err := s.st.GetReport(ctx, id)
	if err != nil {
		return nil, err
	}
	if !r.Enabled {
		return nil, ErrDisabled
	}
	now := s.clk.Now()
	key := keyOf(r)
	if last, ok := s.sentNow[key]; ok {
		if d := now.Sub(last); d >= 0 && d < SendNowInterval {
			return nil, ErrRateLimited
		}
	}
	sch, err := ScheduleOf(r)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrBadSchedule, err)
	}
	p := sch.PeriodBefore(now)
	ready, err := s.rolledUp(ctx, p, now)
	if err != nil {
		return nil, err
	}
	if !ready {
		return nil, ErrRollingUp
	}
	doc, msg, err := s.prepare(ctx, r, p, now)
	if err != nil {
		return nil, err
	}
	s.sentNow[key] = now
	s.send.Send(r.ChannelIDs, msg)
	return doc, nil
}

// Run checks the schedules once right away (this is what sends the reports
// missed while the hub was down) and then every minute until ctx ends.
func (s *Service) Run(ctx context.Context) {
	s.Tick(ctx)
	t := s.clk.NewTicker(time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C():
			s.Tick(ctx)
		}
	}
}
