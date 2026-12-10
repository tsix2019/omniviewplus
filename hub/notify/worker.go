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

// worker owns one channel's queue and its rate-limit window.
type worker struct {
	d     *Dispatcher
	id    int64
	queue chan job

	windowStart time.Time
	sent        int              // messages actually sent in the current window
	suppressed  int              // messages folded into the next digest
	maxSeverity string           // highest severity among the suppressed messages
	timer       <-chan time.Time // fires at the end of a window that has suppressed messages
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
			}
			// Security events are never merged into the digest: a lockout or
			// password-reset notice must not hide in "N more alerts". They
			// still use up the window's budget.
			if w.sent >= ratePerMinute && j.msg.Event != EventSecurity {
				w.suppress(j, now)
				continue
			}
			w.sent++
			w.d.finish(j.del, w.id, w.deliver(j))
		}
	}
}

// roll opens a new window and, if the previous one overflowed, sends the digest first.
func (w *worker) roll(now time.Time) {
	w.windowStart, w.sent, w.timer = now, 0, nil
	if w.suppressed == 0 {
		return
	}
	n, sev := w.suppressed, w.maxSeverity
	w.suppressed, w.maxSeverity = 0, ""
	w.sent = 1
	digest := Message{
		Event: EventFired, Severity: sev, Title: fmt.Sprintf("%d more alerts", n),
		Body: fmt.Sprintf("This channel is limited to %d notifications per minute. %d notifications were merged into this summary; open the panel for details.", ratePerMinute, n),
		At:   now,
	}
	w.d.finish(nil, w.id, w.deliver(job{msg: digest, retry: true}))
}

// suppress folds a message into the pending digest. The message counts as
// delivered: it must not trigger the fallback.
func (w *worker) suppress(j job, now time.Time) {
	w.suppressed++
	if severityRank(j.msg.Severity) > severityRank(w.maxSeverity) {
		w.maxSeverity = j.msg.Severity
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
