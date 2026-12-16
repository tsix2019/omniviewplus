package notify

import (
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
	del   *delivery // nil for fallback and digest sends
	retry bool
}

// maxDigestTitleBytes bounds the latest security event title quoted in the security digest.
const maxDigestTitleBytes = 200

// maxHeldReports bounds the reports one channel holds for a later window.
const maxHeldReports = 50

// worker owns one channel's queue and its rate-limit window.
type worker struct {
	d     *Dispatcher
	id    int64
	queue chan job

	windowStart time.Time
	sent        int              // messages actually sent in the current window, digests included
	suppressed  int              // alerts folded into the next alert digest
	maxSeverity string           // highest severity among the folded alerts
	secFolded   int              // security events folded into the next security digest
	secLatest   string           // title of the most recent folded security event
	held        []job            // reports over the budget, sent in the next windows
	timer       <-chan time.Time // fires at the end of a window that has folded or held messages
}

func (w *worker) run() {
	for {
		select {
		case <-w.d.ctx.Done():
			return
		case <-w.timer:
			if w.d.ctx.Err() != nil {
				return // select may pick the timer after Close; no digest during shutdown
			}
			w.roll(w.d.clk.Now())
		case j := <-w.queue:
			if w.d.ctx.Err() != nil {
				return // select may pick a queued job after Close; drop it
			}
			now := w.d.clk.Now()
			if now.Sub(w.windowStart) >= time.Minute {
				w.roll(now)
				if w.d.ctx.Err() != nil {
					return // shutdown started while the digests were sent; drop the job
				}
			}
			if w.sent >= ratePerMinute {
				if j.msg.Event == EventReport {
					w.hold(j, now)
				} else {
					w.suppress(j, now)
				}
				continue
			}
			w.sent++
			w.d.finish(j.del, w.id, w.deliver(j))
		}
	}
}

// roll opens a new window and, if the previous one overflowed, sends the
// digests first: security events, then alerts. Each digest takes one slot.
// Held reports follow while the new window has room; the rest wait for the
// window after it.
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
		n, sev := w.suppressed, w.maxSeverity
		w.suppressed, w.maxSeverity = 0, ""
		w.sendDigest(Message{
			Event: EventFired, Severity: sev, Title: fmt.Sprintf("%d more alerts", n),
			Body: fmt.Sprintf("This channel is limited to %d notifications per minute. %d notifications were merged into this summary; open the panel for details.", ratePerMinute, n),
		})
	}
	for len(w.held) > 0 && w.sent < ratePerMinute {
		if w.d.ctx.Err() != nil {
			return // shutdown: the held reports are dropped like queued jobs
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

// hold keeps a report that is over the budget for the next window instead of
// folding it into a digest, where its content would be lost (C5). It is not
// finished yet: it succeeds or fails when it is sent. Past maxHeldReports a
// report fails at once like a job on a full queue.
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

// sendDigest sends one digest as a new, retryable send that takes one slot.
// Nothing is sent once shutdown has started.
func (w *worker) sendDigest(msg Message) {
	if w.d.ctx.Err() != nil {
		return
	}
	w.sent++
	msg.At = w.d.clk.Now()
	w.d.finish(nil, w.id, w.deliver(job{msg: msg, retry: true}))
}

// suppress folds a message into the pending digest for its kind. The message
// counts as delivered: it must not trigger the fallback. Security events get
// their own digest so a lockout notice never hides in "N more alerts".
func (w *worker) suppress(j job, now time.Time) {
	if j.msg.Event == EventSecurity {
		w.secFolded++
		w.secLatest = j.msg.Title
	} else {
		w.suppressed++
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
