package notify

import (
	"context"
	"errors"
	"fmt"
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
type worker struct {
	d      *Dispatcher
	id     int64
	queue  chan job
	flushc chan flushReq // capacity 1: Shutdown sends at most one request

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
		select {
		case <-w.d.ctx.Done():
			return
		case req := <-w.flushc:
			if w.d.ctx.Err() == nil {
				w.flush(req.ctx)
			}
			close(req.done)
		case <-w.timer:
			if w.d.ctx.Err() != nil {
				return // select may pick the timer after Close; no summary during shutdown
			}
			w.roll(w.d.clk.Now())
		case <-w.digestDue:
			if w.d.ctx.Err() != nil {
				return // select may pick the timer after Close; the digest is dropped
			}
			now := w.d.clk.Now()
			if !w.openWindow(now) {
				return
			}
			w.send(w.takeDigest(), now)
		case j := <-w.queue:
			if w.d.ctx.Err() != nil {
				return // select may pick a queued job after Close; drop it
			}
			now := w.d.clk.Now()
			if !w.openWindow(now) {
				return // shutdown started while the summaries were sent; drop the job
			}
			if digestible(j) {
				w.fold(j)
				continue
			}
			w.send(j, now)
		}
	}
}

// openWindow rolls the rate-limit window when the current one has expired.
// It reports false when shutdown started while the summaries were sent.
func (w *worker) openWindow(now time.Time) bool {
	if now.Sub(w.windowStart) >= time.Minute {
		w.roll(now)
		return w.d.ctx.Err() == nil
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
	w.d.finish(j.del, w.id, w.deliver(j))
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
		w.digestDue = w.d.clk.After(j.digest)
	}
	w.digest.add(j.msg)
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
// is holding go out too. Each gets one attempt bounded by ctx, whatever the
// rate limit. Other queued messages are dropped, as Close would drop them.
func (w *worker) flush(ctx context.Context) {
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
		w.d.finish(j.del, w.id, w.d.sendOnce(ctx, w.id, j.msg, false))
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
		if w.d.ctx.Err() != nil {
			return // shutdown: the held messages are dropped like queued jobs
		}
		j := w.held[0]
		w.held[0] = job{}
		w.held = w.held[1:]
		w.sent++
		w.d.finish(j.del, w.id, w.deliver(j))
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
// takes one slot. Nothing is sent once shutdown has started.
func (w *worker) sendDigest(msg Message) {
	if w.d.ctx.Err() != nil {
		return
	}
	w.sent++
	msg.At = w.d.clk.Now()
	w.d.finish(nil, w.id, w.deliver(job{msg: msg, retry: true}))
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
// Once the dispatcher is closing it neither waits nor retries.
func (w *worker) deliver(j job) error {
	for attempt := 0; ; attempt++ {
		err := w.d.sendOnce(w.d.ctx, w.id, j.msg, false)
		if err == nil || !j.retry || attempt >= len(w.d.backoff) || errors.Is(err, errPermanent) || w.d.ctx.Err() != nil {
			return err
		}
		select {
		case <-w.d.ctx.Done():
			return err
		case <-w.d.clk.After(w.d.backoff[attempt]):
		}
	}
}
