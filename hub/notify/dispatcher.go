package notify

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"sync"
	"time"

	"github.com/tsix2019/omniviewplus/hub/secret"
	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/clock"
)

const queueSize = 200

var (
	errQueueFull = errors.New("queue full")
	errPermanent = errors.New("permanent failure")
	// errChannelGone fails what was waiting for a channel that has been
	// deleted, or deleted and replaced by a new channel with the same id.
	errChannelGone = fmt.Errorf("%w: channel no longer exists", errPermanent)
	// errStopping marks a send or retry wait cut short by Shutdown or
	// Close: the outcome is unknown, so it is neither audited nor resent.
	errStopping = errors.New("dispatcher stopping")
)

// Dispatcher fans messages out to channels. Each channel has its own queue and
// worker goroutine, so a slow or failing channel never delays the others.
type Dispatcher struct {
	st  *store.Store
	box *secret.Box
	clk clock.Clock

	sendTimeout time.Duration
	backoff     []time.Duration

	// afterSuppress, when set, is called each time a worker folds a message
	// into the rate-limit summary or the channel's digest, or holds (or,
	// past the bound, refuses) a report or digest. Tests use it.
	afterSuppress func()

	// publicURL is the panel's address digests link to (SetPublicURL); empty
	// when OVP_PUBLIC_URL is not set.
	publicURL string
	// loc is the time zone of the times listed in a digest; nil means the
	// hub's local time zone. Tests set UTC.
	loc *time.Location

	ctx    context.Context
	cancel context.CancelFunc
	// stopCtx ends when Shutdown starts (or Close): every ordinary send and
	// retry wait is cut short, so only the open digests are still sent.
	stopCtx context.Context
	stop    context.CancelFunc
	wg      sync.WaitGroup

	mu      sync.Mutex
	workers map[int64]*worker
	closed  bool // set by Close; no worker is started afterwards

	// own holds the channel types added with Use: types that need state,
	// such as the app channel, which holds the store. They live in this
	// dispatcher only, never in the global registry.
	ownMu sync.RWMutex
	own   map[string]Channel
}

// sendTimeouter is a channel type that needs a longer budget for one send
// than the dispatcher's default (the app channel waits for the relay). A
// shorter one is ignored.
type sendTimeouter interface {
	SendTimeout() time.Duration
}

// delivery tracks one message across its target channels so that the fallback
// runs only when every target has failed.
type delivery struct {
	mu       sync.Mutex
	msg      Message
	pending  int
	ok       bool
	tried    []int64
	fallback []int64
	// born is the created_at of each fallback channel when the message was
	// queued, so a fallback never reaches a new channel that reuses the id.
	born map[int64]int64
}

func NewDispatcher(st *store.Store, box *secret.Box, clk clock.Clock) *Dispatcher {
	ctx, cancel := context.WithCancel(context.Background())
	stopCtx, stop := context.WithCancel(ctx)
	return &Dispatcher{
		st: st, box: box, clk: clk,
		sendTimeout: 10 * time.Second,
		backoff:     []time.Duration{2 * time.Second, 8 * time.Second, 30 * time.Second},
		ctx:         ctx, cancel: cancel,
		stopCtx: stopCtx, stop: stop,
		workers: map[int64]*worker{},
	}
}

// Use adds a channel type to this dispatcher only. Types that need state
// (the app channel holds the store) use it instead of Register, so each
// dispatcher, and so each test, has its own. Call it before the dispatcher
// is used. It panics when the type is already in this dispatcher or in the
// global registry, like Register.
func (d *Dispatcher) Use(c Channel) {
	typ := c.Type()
	if _, dup := Get(typ); dup {
		panic("notify: Use called for the registered channel type " + typ)
	}
	d.ownMu.Lock()
	defer d.ownMu.Unlock()
	if _, dup := d.own[typ]; dup {
		panic("notify: Use called twice for channel type " + typ)
	}
	if d.own == nil {
		d.own = map[string]Channel{}
	}
	d.own[typ] = c
}

// Channel returns the implementation of a channel type: one added with Use,
// or else one from the global registry.
func (d *Dispatcher) Channel(typ string) (Channel, bool) {
	d.ownMu.RLock()
	c, ok := d.own[typ]
	d.ownMu.RUnlock()
	if ok {
		return c, true
	}
	return Get(typ)
}

// Types lists every channel type this dispatcher can send to, in ascending
// order: the global registry and the types added with Use.
func (d *Dispatcher) Types() []string {
	out := Types()
	d.ownMu.RLock()
	for t := range d.own {
		out = append(out, t)
	}
	d.ownMu.RUnlock()
	sort.Strings(out)
	return out
}

// Close stops every worker, including ones waiting to retry or blocked in a
// send, and waits for them. Queued messages and open digests are discarded;
// Shutdown sends the digests first. Send after Close does nothing. Close may
// be called more than once.
func (d *Dispatcher) Close() {
	d.mu.Lock()
	d.closed = true // under mu, so no worker() call can wg.Add after Wait starts
	d.mu.Unlock()
	d.cancel()
	d.wg.Wait()
}

// Shutdown is the graceful stop (phase 6 spec, section 3.2, decision
// P6-z). It first cuts short every ordinary send and retry wait: those
// messages are dropped as Close would drop them, unaudited. Then every
// worker with an open digest (or a digest held by the rate limit, or one
// whose send or retry was just cut short) sends it at once, one attempt
// each and whatever its rate limit, and the dispatcher closes like Close.
// Workers without a digest are not waited for. ctx bounds the wait for the
// digests; what has not gone out when it ends is dropped by Close. After
// Close, Shutdown returns at once. Send does nothing once Shutdown started.
func (d *Dispatcher) Shutdown(ctx context.Context) {
	var reqs []flushReq
	d.mu.Lock()
	if !d.closed {
		d.stop()
		for _, w := range d.workers {
			if !w.hasDigest() {
				continue
			}
			req := flushReq{ctx: ctx, done: make(chan struct{})}
			select {
			case w.flushc <- req:
				reqs = append(reqs, req)
			default: // a request is already waiting
			}
		}
	}
	d.mu.Unlock()
	for _, req := range reqs {
		select {
		case <-req.done:
		case <-ctx.Done():
		case <-d.ctx.Done(): // Close was called meanwhile
		}
	}
	d.Close()
}

// Forget drops the channel's worker once the channel has been deleted
// (hub I1). Whatever was still waiting for it fails at once, as a send to
// the deleted channel would: the open digest fails once with one
// notify.failed audit entry (P6-q), alerts still queued for it join it
// first, and other queued or held messages, and one being sent or waiting
// to retry, fail with their own delivery (audit and fallback as in phase
// 4). Nothing of it can reach a new channel that SQLite later gives the
// same id: that channel gets a new worker.
func (d *Dispatcher) Forget(channelID int64) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if w, ok := d.workers[channelID]; ok {
		d.retireLocked(w)
	}
}

// retireLocked removes w from the worker map and stops it; the worker then
// fails what it holds (worker.discard). d.mu must be held.
func (d *Dispatcher) retireLocked(w *worker) {
	delete(d.workers, w.id)
	close(w.gone) // before cancel: an interrupted send sees the channel gone
	w.cancel()
}

// SetPublicURL sets the panel address digests link to (OVP_PUBLIC_URL).
// Call it before the dispatcher is used, like Use.
func (d *Dispatcher) SetPublicURL(u string) { d.publicURL = u }

// location is the time zone of the times listed in a digest: the hub's own.
func (d *Dispatcher) location() *time.Location {
	if d.loc != nil {
		return d.loc
	}
	return time.Local
}

// serverLang is the language of digests and rate-limit summaries: the
// install language (user decision 5), English when it is not set or cannot
// be read.
func (d *Dispatcher) serverLang() string {
	v, _, err := d.st.GetSetting(d.ctx, store.InstallLocaleKey)
	if err != nil {
		return "en"
	}
	return langOf(v)
}

// SealConfig encrypts a channel config for storage.
func (d *Dispatcher) SealConfig(cfg json.RawMessage) ([]byte, error) { return d.box.Seal(cfg) }

// OpenConfig decrypts a stored channel config.
func (d *Dispatcher) OpenConfig(enc []byte) (json.RawMessage, error) { return d.box.Unseal(enc) }

// Send queues msg for the given channels; an empty list means every enabled
// channel. It never blocks on the network. Security events and reports go
// out regardless of a channel's minimum severity. Reports skip the app
// (push) channel (P5-f) and never fall back to channels they do not name:
// the operator chose where a report goes.
func (d *Dispatcher) Send(channelIDs []int64, msg Message) {
	if d.stopCtx.Err() != nil {
		return
	}
	if msg.At.IsZero() {
		msg.At = d.clk.Now()
	}
	all, err := d.st.ListChannels(d.ctx)
	if err != nil {
		if d.ctx.Err() == nil {
			slog.Error("notify: list channels failed", "err", err)
		}
		return
	}
	want := make(map[int64]bool, len(channelIDs))
	for _, id := range channelIDs {
		want[id] = true
	}
	var targets []int64
	others := []int64{}
	digest := map[int64]time.Duration{} // digest_sec of each target, read now
	born := map[int64]int64{}           // created_at of each target and fallback
	for _, c := range all {
		if !c.Enabled {
			continue
		}
		if msg.Event != EventSecurity && msg.Event != EventReport && !SeverityAtLeast(msg.Severity, c.MinSeverity) {
			continue
		}
		if msg.Event == EventReport && c.Type == AppType {
			continue
		}
		born[c.ID] = c.CreatedAt
		if len(want) == 0 || want[c.ID] {
			targets = append(targets, c.ID)
			digest[c.ID] = time.Duration(c.DigestSec) * time.Second
		} else {
			others = append(others, c.ID)
		}
	}
	if len(targets) == 0 {
		return
	}
	if msg.Event == EventReport {
		others = []int64{}
	}
	del := &delivery{msg: msg, pending: len(targets), fallback: others, born: born}
	for _, id := range targets {
		d.enqueue(id, job{msg: msg, del: del, retry: true, digest: digest[id], born: born[id]})
	}
}

// Security sends a security event to every enabled channel, ignoring min severity.
func (d *Dispatcher) Security(title, body string) {
	d.Send(nil, Message{Event: EventSecurity, Severity: "critical", Title: title, Body: body})
}

// Test sends one test message synchronously and returns the channel's verdict.
// It works for disabled channels too, so a channel can be tried before enabling it.
func (d *Dispatcher) Test(ctx context.Context, channelID int64) error {
	msg := Message{Event: EventTest, Severity: "info", Title: "Test notification",
		Body: "This is a test message from OmniViewPlus.", At: d.clk.Now()}
	return d.sendOnce(ctx, channelID, 0, msg, true)
}

// enqueue hands j to the channel's worker without blocking. A full queue counts
// as a failed job, and so does a job for a channel that has since been
// replaced by a newer one with the same id; after Close the job is dropped.
// The job is queued under d.mu, so it can never land in a worker that
// Forget has already retired.
func (d *Dispatcher) enqueue(channelID int64, j job) {
	var err error
	d.mu.Lock()
	w, stale := d.workerLocked(channelID, j.born)
	switch {
	case stale:
		err = errChannelGone
	case w != nil:
		dig := digestible(j)
		if dig {
			w.digestJobs.Add(1) // before the send: Shutdown must not miss it
		}
		select {
		case w.queue <- j:
		default:
			if dig {
				w.digestJobs.Add(-1)
			}
			err = errQueueFull
		}
	}
	d.mu.Unlock()
	if err != nil {
		d.finish(j.del, channelID, err)
	}
}

// workerLocked returns the worker of the channel created at born, starting
// it on first use. A worker serves one channel, not one id: when the id now
// belongs to a newer channel (born later than the worker's, the old one was
// deleted without Forget), the old worker is retired and a new one started;
// a job for an older channel than the worker's reports stale. It returns
// nil once the dispatcher is closed. d.mu must be held.
func (d *Dispatcher) workerLocked(channelID, born int64) (w *worker, stale bool) {
	if d.closed {
		return nil, false
	}
	w, ok := d.workers[channelID]
	if ok && born < w.born {
		return nil, true
	}
	if ok && born > w.born {
		d.retireLocked(w)
		ok = false
	}
	if !ok {
		ctx, cancel := context.WithCancel(d.stopCtx)
		w = &worker{
			d: d, id: channelID, born: born, ctx: ctx, cancel: cancel, gone: make(chan struct{}),
			queue: make(chan job, queueSize), flushc: make(chan flushReq, 1),
		}
		d.workers[channelID] = w
		d.wg.Add(1)
		go func() {
			defer d.wg.Done()
			w.run()
		}()
	}
	return w, false
}

// finish records the outcome of one job. When every target of a delivery has
// failed it writes an audit entry and sends once to each fallback channel.
// During shutdown the outcome is unknown, so nothing is logged, audited or resent.
func (d *Dispatcher) finish(del *delivery, channelID int64, err error) {
	if d.ctx.Err() != nil || errors.Is(err, errStopping) {
		return
	}
	if err != nil {
		slog.Warn("notify: send failed", "channel", channelID, "err", err)
	}
	if del == nil {
		return
	}
	del.mu.Lock()
	del.pending--
	del.tried = append(del.tried, channelID)
	if err == nil {
		del.ok = true
	}
	failed := del.pending == 0 && !del.ok
	del.mu.Unlock()
	if !failed {
		return
	}
	detail := map[string]any{
		"event": del.msg.Event, "title": del.msg.Title,
		"failed_channels": del.tried, "fallback_channels": del.fallback,
	}
	if err := d.st.InsertSystemAudit(d.ctx, d.clk.Now().UnixMilli(), "notify.failed", "channels", detail); err != nil {
		slog.Error("notify: audit failed", "err", err)
	}
	for _, id := range del.fallback {
		d.enqueue(id, job{msg: del.msg, retry: false, born: del.born[id]})
	}
}

// sendOnce loads the channel fresh, decrypts its config and makes one
// attempt. born, when not 0, is the created_at of the channel the message
// was meant for: a different one means the channel was deleted and its id
// reused by a new channel, which must not receive it.
func (d *Dispatcher) sendOnce(ctx context.Context, channelID, born int64, msg Message, allowDisabled bool) error {
	c, err := d.st.GetChannel(ctx, channelID)
	if errors.Is(err, store.ErrNotFound) || (err == nil && born != 0 && c.CreatedAt != born) {
		return errChannelGone
	}
	if err != nil {
		return err
	}
	if !c.Enabled && !allowDisabled {
		return fmt.Errorf("%w: channel is disabled", errPermanent)
	}
	impl, ok := d.Channel(c.Type)
	if !ok {
		return fmt.Errorf("%w: unknown channel type %q", errPermanent, c.Type)
	}
	cfg, err := d.box.Unseal(c.ConfigEnc)
	if err != nil {
		return fmt.Errorf("%w: cannot decrypt channel config", errPermanent)
	}
	timeout := d.sendTimeout
	if t, ok := impl.(sendTimeouter); ok && t.SendTimeout() > timeout {
		timeout = t.SendTimeout()
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	msg.attemptAt = d.clk.Now() // signatures use the time of this attempt
	return impl.Send(ctx, cfg, msg)
}
