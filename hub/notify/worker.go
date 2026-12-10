package notify

import "errors"

// job is one message for one channel.
type job struct {
	msg   Message
	del   *delivery // nil for fallback sends
	retry bool
}

// worker owns one channel's queue.
type worker struct {
	d     *Dispatcher
	id    int64
	queue chan job
}

func (w *worker) run() {
	for {
		select {
		case <-w.d.ctx.Done():
			return
		case j := <-w.queue:
			if w.d.ctx.Err() != nil {
				return // select may pick a queued job after Close; drop it
			}
			w.d.finish(j.del, w.id, w.deliver(j))
		}
	}
}

// deliver makes the first attempt and, for retryable jobs, up to len(backoff) more.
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
