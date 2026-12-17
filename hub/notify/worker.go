package notify

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"time"
)

// ratePerMinute is the per-channel send budget. WeCom and DingTalk both cap
// bots at 20 messages per minute, so this must not be raised.
const ratePerMinute = 20

// job is one message for one channel.
type job struct {
	msg   Message
	del   *delivery // nil for fallback and rate-limit summary sends
	retry bool
	// digest is the channel's digest_sec when the message was queued; 0
	// means the channel sends every message at once.
	digest time.Duration
	// born is the channel's created_at when the message was queued: it
	// picks the worker of that channel, not of a later one with its id.
	born int64
}

// maxDigestTitleBytes bounds each title quoted in a digest or a summary.
const maxDigestTitleBytes = 200

// maxHeldReports bounds the reports and digests one channel holds for a later window.
const maxHeldReports = 50

// flushReq asks a worker to send its open digest at once (Dispatcher.Shutdown).
type flushReq struct {
	ctx  context.Context
	done chan struct{}
}

// worker owns one channel's queue, its rate-limit window and its open digest.
// It serves one channel: the id and the channel's created_at (born). A
// channel deleted and replaced by a new one with the same id gets a new
// worker (Dispatcher.Forget, workerLocked).
type worker struct {
	d      *Dispatcher
	id     int64
	born   int64
	queue  chan job
	flushc chan flushReq // capacity 1: Shutdown sends at most one request

	// ctx bounds every ordinary send and retry wait. It ends at Shutdown,
	// Close, or when the worker is retired; gone is closed (first) only in
	// the last case.
	ctx    context.Context
	cancel context.CancelFunc
	gone   chan struct{}

	// Read by Shutdown to pick the workers it waits for. withDigest is set
	// while a digest is open, held, or being sent; digestJobs counts the
	// queued messages that will join a digest.
	withDigest atomic.Bool
	digestJobs atomic.Int64

	windowStart  time.Time
	sent         int              // messages actually sent in the current window, summaries and digests included
	suppressed   int              // alerts folded into the next rate-limit summary
	maxSeverity  string           // highest severity among the folded alerts
	foldedTitles []string         // titles of the first digestLines folded alerts
	secFolded    int              // security events folded into the next security summary
	secLatest    string           // title of the most recent folded security event
	held         []job            // reports and digests over the budget, sent in the next windows
	timer        <-chan time.Time // fires at the end of a window that has folded or held messages

	digest    *openDigest      // alerts waiting for this channel's digest; nil when none is open
	digestDue <-chan time.Time // fires when the open digest is due
}

func (w *worker) run() {
	for {
		// Updated between events only: a digest being sent keeps the flag
		// until its outcome is known (a send cut short by Shutdown holds it
		// again for the flush).
		w.withDigest.Store(w.digest != nil || w.holdsDigest())
		select {
		case <-w.d.ctx.Done():
			return
		case <-w.gone:
			w.discard()
			return
		case req := <-w.flushc:
			if w.d.ctx.Err() == nil {
				w.flush(req.ctx)
			}
			close(req.done)
		case <-w.timer:
			if w.halted() {
				w.timer = nil // no summary once stopping; Close or discard follows
				continue
			}
			w.roll(w.d.clk.Now())
		case <-w.digestDue:
			if w.halted() {
				w.digestDue = nil // the digest stays open for Shutdown's flush or discard
				continue
			}
			now := w.d.clk.Now()
			if w.openWindow(now) {
				w.send(w.takeDigest(), now)
			}
		case j := <-w.queue:
			now := w.d.clk.Now()
			if w.halted() || !w.openWindow(now) {
				w.park(j)
				continue
			}
			if digestible(j) {
				w.fold(j)
				continue
			}
			w.send(j, now)
		}
	}
}

// halted reports whether Shutdown or Close started or the worker was
// retired: no ordinary message is sent any more.
func (w *worker) halted() bool { return w.ctx.Err() != nil }

// retired reports whether the worker's channel was deleted (Forget) or
// replaced by a newer channel with the same id.
func (w *worker) retired() bool {
	select {
	case <-w.gone:
		return true
	default:
		return false
	}
}

// hasDigest reports, for Shutdown, whether the worker has a digest to send
// or alerts queued for one. Safe from any goroutine.
func (w *worker) hasDigest() bool { return w.withDigest.Load() || w.digestJobs.Load() > 0 }

// holdsDigest reports whether the rate limit holds a digest.
func (w *worker) holdsDigest() bool {
	for _, j := range w.held {
		if j.msg.Event == EventDigest {
			return true
		}
	}
	return false
}

// park handles a job taken from the queue once the worker has halted. An
// alert for the digest joins it, for Shutdown's flush or discard to send or
// fail. Any other job fails after Forget, as everything else waiting for
// the deleted channel does, and is dropped after Shutdown or Close, as Close
// drops queued jobs.
func (w *worker) park(j job) {
	switch {
	case digestible(j):
		w.fold(j)
	case w.retired():
		w.d.finish(j.del, w.id, errChannelGone)
	}
}

// openWindow rolls the rate-limit window when the current one has expired.
// It reports false when the worker halted while the summaries were sent.
func (w *worker) openWindow(now time.Time) bool {
	if now.Sub(w.windowStart) >= time.Minute {
		w.roll(now)
		return !w.halted()
	}
	return true
}

// send delivers j within the rate limit. Over the budget, reports and
// digests wait for the next window and everything else is folded into the
// rate-limit summary.
func (w *worker) send(j job, now time.Time) {
	if w.sent >= ratePerMinute {
		if j.msg.Event == EventReport || j.msg.Event == EventDigest {
			w.hold(j, now)
		} else {
			w.suppress(j, now)
		}
		return
	}
	w.sent++
	w.attempt(j)
}

// attempt delivers j and records the outcome. When Shutdown cuts a digest's
// send or retry wait short, the digest is held again so that the flush gives
// it its one attempt; any other message cut short is dropped unaudited.
func (w *worker) attempt(j job) {
	err := w.deliver(j)
	if errors.Is(err, errStopping) && j.msg.Event == EventDigest && w.d.ctx.Err() == nil {
		w.held = append(w.held, j)
		return
	}
	w.d.finish(j.del, w.id, err)
}

// digestible reports whether j waits in the channel's digest: an alert
// notification below critical on a channel with digest_sec set. Critical
// alerts, with their recovery and escalation, are sent at once (user
// decision 4); security events, reports and tests are never merged.
func digestible(j job) bool {
	if j.digest <= 0 || j.msg.Severity == "critical" {
		return false
	}
	switch j.msg.Event {
	case EventFired, EventResolved, EventRepeat, EventEscalated:
		return true
	}
	return false
}

// fold adds j to the open digest, opening one and starting its timer when
// there is none. An open digest keeps the period it started with: a changed
// digest_sec applies from the next digest. Like a message folded by the rate
// limit, a merged one counts as delivered and never triggers the fallback.
func (w *worker) fold(j job) {
	if w.digest == nil {
		w.digest = &openDigest{period: j.digest}
		if !w.halted() { // once halted, the flush or discard takes the digest
			w.digestDue = w.d.clk.After(j.digest)
		}
	}
	w.digest.add(j.msg)
	w.withDigest.Store(true)
	w.digestJobs.Add(-1) // after the flag: Shutdown sees one or the other
	w.d.finish(j.del, w.id, nil)
	if w.d.afterSuppress != nil {
		w.d.afterSuppress()
	}
}

// takeDigest closes the open digest and returns it as a retryable job. Its
// delivery has no fallback channels: when every attempt fails, the failure
// is written to the audit log and nothing is resent.
func (w *worker) takeDigest() job {
	p := w.digest
	w.digest, w.digestDue = nil, nil
	msg := buildDigest(p, w.d.serverLang(), w.d.location(), w.d.publicURL)
	msg.At = w.d.clk.Now()
	return job{msg: msg, del: &delivery{msg: msg, pending: 1, fallback: []int64{}}, retry: true}
}

// flush sends the open digest now, for a graceful shutdown. Alerts still in
// the queue that belong in it are merged first, and digests the rate limit
// is holding (or whose send Shutdown cut short) go out too. Each gets one
// attempt bounded by ctx, or by Close, whatever the rate limit. Other queued
// messages are dropped, as Close would drop them.
func (w *worker) flush(ctx context.Context) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	defer context.AfterFunc(w.d.ctx, cancel)()
	for drained := false; !drained; {
		select {
		case j := <-w.queue:
			if digestible(j) {
				w.fold(j)
			}
		default:
			drained = true
		}
	}
	var jobs []job
	kept := w.held[:0]
	for _, j := range w.held {
		if j.msg.Event == EventDigest {
			jobs = append(jobs, j)
		} else {
			kept = append(kept, j)
		}
	}
	clear(w.held[len(kept):])
	w.held = kept
	if w.digest != nil {
		jobs = append(jobs, w.takeDigest())
	}
	for _, j := range jobs {
		w.d.finish(j.del, w.id, w.d.sendOnce(ctx, w.id, w.born, j.msg, false))
	}
}

// discard runs once the worker is retired (Dispatcher.Forget, or its id now
// belongs to a newer channel). Everything still waiting for the old channel
// fails as a send to it would (errChannelGone): alerts queued for the digest
// join it and the digest fails once, with one notify.failed audit entry and
// no fallback (P6-q); other queued messages and held reports or digests
// fail with their own delivery. The pending rate-limit summaries are
// dropped: the alerts in them already counted as delivered.
func (w *worker) discard() {
	var jobs []job
	for drained := false; !drained; {
		select {
		case j := <-w.queue:
			if digestible(j) {
				w.fold(j)
			} else {
				jobs = append(jobs, j)
			}
		default:
			drained = true
		}
	}
	jobs = append(jobs, w.held...)
	w.held = nil
	if w.digest != nil {
		jobs = append(jobs, w.takeDigest())
	}
	w.suppressed, w.secFolded, w.foldedTitles = 0, 0, nil
	w.withDigest.Store(false)
	for _, j := range jobs {
		w.d.finish(j.del, w.id, errChannelGone)
	}
}

// roll opens a new window and, if the previous one overflowed, sends the
// summaries first: security events, then alerts. Each summary takes one
// slot. Held reports and digests follow while the new window has room; the
// rest wait for the window after it.
func (w *worker) roll(now time.Time) {
	w.windowStart, w.sent, w.timer = now, 0, nil
	if w.secFolded > 0 {
		n, latest := w.secFolded, w.secLatest
		w.secFolded, w.secLatest = 0, ""
		w.sendDigest(Message{
			Event: EventSecurity, Severity: "critical", Title: fmt.Sprintf("%d more security events", n),
			Body: fmt.Sprintf("This channel is limited to %d notifications per minute. %d security events were merged into this summary. Most recent: %s. Open the panel for details.",
				ratePerMinute, n, truncateBytes(latest, maxDigestTitleBytes)),
		})
	}
	if w.suppressed > 0 {
		n, sev, titles := w.suppressed, w.maxSeverity, w.foldedTitles
		w.suppressed, w.maxSeverity, w.foldedTitles = 0, "", nil
		title, body := rateSummary(n, titles, w.d.serverLang())
		w.sendDigest(Message{Event: EventFired, Severity: sev, Title: title, Body: body})
	}
	for len(w.held) > 0 && w.sent < ratePerMinute {
		if w.halted() {
			return // Shutdown flushes the held digests; discard fails the rest
		}
		j := w.held[0]
		w.held[0] = job{}
		w.held = w.held[1:]
		w.sent++
		w.attempt(j)
	}
	if len(w.held) > 0 && w.timer == nil {
		w.timer = w.d.clk.After(w.windowStart.Add(time.Minute).Sub(w.d.clk.Now()))
	}
}

// hold keeps a report or digest that is over the budget for the next window
// instead of folding it into the rate-limit summary, where its content would
// be lost (C5). It is not finished yet: it succeeds or fails when it is
// sent. Past maxHeldReports it fails at once like a job on a full queue.
func (w *worker) hold(j job, now time.Time) {
	if len(w.held) < maxHeldReports {
		w.held = append(w.held, j)
		if w.timer == nil {
			w.timer = w.d.clk.After(w.windowStart.Add(time.Minute).Sub(now))
		}
	} else {
		w.d.finish(j.del, w.id, errQueueFull)
	}
	if w.d.afterSuppress != nil {
		w.d.afterSuppress()
	}
}

// sendDigest sends one rate-limit summary as a new, retryable send that
// takes one slot. Nothing is sent once the worker has halted.
func (w *worker) sendDigest(msg Message) {
	if w.halted() {
		return
	}
	w.sent++
	msg.At = w.d.clk.Now()
	w.attempt(job{msg: msg, retry: true})
}

// suppress folds a message into the pending rate-limit summary for its
// kind. The message counts as delivered: it must not trigger the fallback.
// Security events get their own summary so a lockout notice never hides in
// "N more alerts". The alert summary lists the first digestLines titles.
func (w *worker) suppress(j job, now time.Time) {
	if j.msg.Event == EventSecurity {
		w.secFolded++
		w.secLatest = j.msg.Title
	} else {
		w.suppressed++
		if len(w.foldedTitles) < digestLines {
			w.foldedTitles = append(w.foldedTitles, truncateBytes(j.msg.Title, maxDigestTitleBytes))
		}
		if severityRank(j.msg.Severity) > severityRank(w.maxSeverity) {
			w.maxSeverity = j.msg.Severity
		}
	}
	if w.timer == nil {
		w.timer = w.d.clk.After(w.windowStart.Add(time.Minute).Sub(now))
	}
	w.d.finish(j.del, w.id, nil)
	if w.d.afterSuppress != nil {
		w.d.afterSuppress()
	}
}

// deliver makes the first attempt and, for retryable jobs, up to len(backoff) more.
// Shutdown, Close and Forget cut a send or a retry wait short: it then
// returns errStopping, or errChannelGone once the channel was deleted.
func (w *worker) deliver(j job) error {
	for attempt := 0; ; attempt++ {
		if err := w.interrupted(); err != nil {
			return err
		}
		err := w.d.sendOnce(w.ctx, w.id, w.born, j.msg, false)
		if err != nil {
			if ierr := w.interrupted(); ierr != nil {
				return ierr
			}
		}
		if err == nil || !j.retry || attempt >= len(w.d.backoff) || errors.Is(err, errPermanent) {
			return err
		}
		select {
		case <-w.ctx.Done():
			return w.interrupted()
		case <-w.d.clk.After(w.d.backoff[attempt]):
		}
	}
}

// interrupted is nil while the worker may send, errChannelGone once it is
// retired and errStopping once Shutdown or Close started.
func (w *worker) interrupted() error {
	switch {
	case w.ctx.Err() == nil:
		return nil
	case w.retired():
		return errChannelGone
	default:
		return errStopping
	}
}
