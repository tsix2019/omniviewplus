package alert

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/tsix2019/omniviewplus/hub/baseline"
	"github.com/tsix2019/omniviewplus/hub/ingest"
	"github.com/tsix2019/omniviewplus/hub/notify"
	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/hub/stream"
	"github.com/tsix2019/omniviewplus/internal/clock"
)

const evalInterval = 10 * time.Second

// rulesErrLogEvery limits how often a failing ListAlertRules is logged.
const rulesErrLogEvery = time.Minute

// sender is the part of notify.Dispatcher the state machine needs.
type sender interface {
	Send(channelIDs []int64, msg notify.Message)
}

// Engine evaluates the alert rules every evalInterval and owns the alert state.
// The alerts table is the source of truth: memory follows the database.
type Engine struct {
	st        *store.Store
	ing       *ingest.Hub
	disp      *notify.Dispatcher
	n         sender
	bus       *stream.Bus
	clk       clock.Clock
	publicURL string

	reportInterval time.Duration
	startedAt      time.Time

	// Indirections so tests can make the database writes fail.
	insertAlert func(ctx context.Context, a *store.Alert) (int64, error)
	// The writes to an existing row go through store.AlertRef, never the bare
	// id: a deleted device's rows cascade and their ids are reused.
	resolveAlert func(ctx context.Context, ref store.AlertRef, atMS int64) error
	setNotified  func(ctx context.Context, ref store.AlertRef, atMS int64) error
	// Indirections so tests can make the reads of a cycle fail.
	listDevices   func(ctx context.Context) ([]store.Device, error)
	listSilences  func(ctx context.Context) ([]store.Silence, error)
	listProbes    func(ctx context.Context, deviceID int64) ([]store.Probe, error)
	recentProbeOK func(ctx context.Context, probeID int64, n int) ([]bool, error)
	// minuteAvgs reads the current value of anomaly rules (store.MinuteAvgs).
	minuteAvgs func(ctx context.Context, deviceID int64, metric, label string, fromMS, toMS int64) ([]float64, error)

	// base holds the anomaly baselines of the current hour. It is safe for
	// concurrent use and read before evalOnce takes mu (prefetchAnomalies).
	base *baseline.Cache

	mu     sync.Mutex
	loaded bool

	// seededV2 is set once SeedRulesV2 has succeeded. Only the goroutine
	// that runs tick reads or writes it.
	seededV2 bool
	// seededV3 is the same for SeedRulesV3 (router default rules).
	seededV3 bool
	// seededV4 is the same for SeedRulesV4 (container default rules).
	seededV4 bool
	// localized is set once the default rules carry the install language's
	// names (maybeLocalize); localizeErrLog rate-limits its failure log.
	// Only the goroutine that runs tick reads or writes them.
	localized      bool
	localizeErrLog time.Time
	states         map[string]*state // keyed by the alert dedup key; absent = ok

	// lastRules is the last rule set ListAlertRules returned successfully.
	// One corrupt row fails the whole list; evaluation then goes on with
	// this set instead of stopping. lastRulesErrLog rate-limits that error log.
	lastRules       []store.AlertRule
	lastRulesErrLog time.Time

	// anomalyErrLog rate-limits the log of failed anomaly reads
	// (logAnomalyErrors). Only the goroutine that runs evalOnce touches it.
	anomalyErrLog time.Time

	// testGates throttles test sends: channel id -> *testGate.
	testGates sync.Map

	// esc escalates long-firing unacknowledged alerts; tick runs it after
	// each evaluation.
	esc *escalator
}

// senderFunc adapts a function to escalationSender.
type senderFunc func(channelIDs []int64, msg notify.Message)

func (f senderFunc) Send(channelIDs []int64, msg notify.Message) { f(channelIDs, msg) }

func NewEngine(st *store.Store, ing *ingest.Hub, n *notify.Dispatcher, bus *stream.Bus, clk clock.Clock, publicURL string) *Engine {
	e := &Engine{
		st: st, ing: ing, disp: n, n: n, bus: bus, clk: clk, publicURL: publicURL,
		reportInterval: 30 * time.Second,
		startedAt:      clk.Now(),
		insertAlert:    st.InsertAlert,
		resolveAlert:   st.ResolveAlert,
		setNotified:    st.SetAlertNotified,
		listDevices:    st.ListDevices,
		listSilences:   st.ListSilences,
		listProbes:     st.ListProbes,
		recentProbeOK:  st.RecentProbeOK,
		minuteAvgs:     st.MinuteAvgs,
		base:           newBaselineCache(st),
		states:         map[string]*state{},
	}
	// The escalator sends through e.n at the time of sending, so a sender
	// replaced after construction (tests) receives escalations too.
	e.esc = newEscalator(st, senderFunc(func(ids []int64, m notify.Message) { e.n.Send(ids, m) }), clk, publicURL)
	e.esc.silenced = e.escalationSilenced
	return e
}

// escalationSilenced is the escalator's silence check, with the same rules as
// evaluation: the device's silences (probeID 0) or those covering one of its
// probes. An alert without a device (a probe the hub runs itself) is checked
// against the same stand-in the engine uses, with ID 0 and no group, so only
// a global silence or one for the probe can match. When the silences or the
// device cannot be read it reports true: the alert stays unmarked and the
// next pass tries again.
func (e *Engine) escalationSilenced(ctx context.Context, deviceID, probeID int64) bool {
	silences, err := e.listSilences(ctx)
	if err != nil {
		slog.Warn("alert: escalation could not load silences", "err", err)
		return true
	}
	dev := &store.Device{Name: hubDeviceName}
	if deviceID != 0 {
		if dev, err = e.st.GetDevice(ctx, deviceID); err != nil {
			slog.Warn("alert: escalation could not load the device", "device", deviceID, "err", err)
			return true
		}
	}
	return silenced(silences, dev, probeID, e.clk.Now())
}

// SetReportInterval sets the agent report interval used to detect missing data
// (a series older than three intervals is ignored) and the floor of the
// offline threshold (three intervals). Call it before Run.
func (e *Engine) SetReportInterval(d time.Duration) {
	if d > 0 {
		e.reportInterval = d
	}
}

// Run seeds the default rules on first start, restores firing alerts from the
// database and then evaluates every evalInterval until ctx ends.
func (e *Engine) Run(ctx context.Context) {
	if err := e.load(ctx); err != nil {
		slog.Error("alert: startup load failed, will retry", "err", err)
	} else {
		e.trySeedV2(ctx)
		e.trySeedV3(ctx)
		e.trySeedV4(ctx)
	}
	t := e.clk.NewTicker(evalInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C():
			e.tick(ctx)
		}
	}
}

// load writes the default rules (first start only) and rebuilds the firing
// states from the unresolved rows of the alerts table: both are needed before
// the first evaluation. Each restored state is stamped with its owner, and a
// row whose rule, device or probe no longer exists is resolved without a
// notification. A failure is returned so the next tick retries; the
// seed is idempotent. The v0.3 default rules are not written here but by
// seedV2, so a seed that keeps failing cannot stop evaluation.
func (e *Engine) load(ctx context.Context) error {
	if err := seedDefaultRules(ctx, e.st, e.clk.Now().UnixMilli()); err != nil {
		return err
	}
	firing, err := e.st.ListFiringAlerts(ctx)
	if err != nil {
		return err
	}
	owners, err := e.readOwners(ctx)
	if err != nil {
		return err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	nowMS := e.clk.Now().UnixMilli()
	for i := range firing {
		a := firing[i]
		s := &state{phase: phaseFiring, alert: &a}
		e.states[a.Key] = s
		// Stamp the state now rather than in the first cycle: an owner
		// deleted and recreated with the same id before that cycle would
		// otherwise inherit it (dropReused).
		own, known, alive := owners.of(a.Key)
		switch {
		case !known: // a key format this version does not parse: the first cycle stamps it
		case !alive:
			e.resolve(ctx, nowMS, a.Key, s, nil, false) // as the sweep would, without a notification
		default:
			s.owner, s.stamped = own, true
		}
	}
	e.loaded = true
	return nil
}

func (e *Engine) tick(ctx context.Context) {
	e.mu.Lock()
	loaded := e.loaded
	e.mu.Unlock()
	if !loaded {
		if err := e.load(ctx); err != nil {
			slog.Error("alert: startup load failed, will retry", "err", err)
			return
		}
	}
	e.trySeedV2(ctx)
	e.trySeedV3(ctx)
	e.trySeedV4(ctx)
	e.maybeLocalize(ctx) // after the seeds, so that new ones are renamed too
	if err := e.evalOnce(ctx); err != nil {
		slog.Error("alert: evaluation failed", "err", err)
	}
	// The escalator reads the database only, so it runs even when this
	// evaluation failed. It runs on this goroutine: Run returns only after
	// its last send.
	if err := e.esc.tick(ctx); err != nil && ctx.Err() == nil {
		slog.Error("alert: escalation pass failed", "err", err)
	}
}

// trySeedV2 runs seedV2 and only logs a failure: the seed is retried on the
// next pass, and evaluation goes on without the v0.3 rules meanwhile.
func (e *Engine) trySeedV2(ctx context.Context) {
	if err := e.seedV2(ctx); err != nil {
		slog.Error("alert: writing the v0.3 default rules failed, will retry", "err", err)
	}
}

// seedV2 writes the v0.3 default rules unless an earlier pass already did.
func (e *Engine) seedV2(ctx context.Context) error {
	if e.seededV2 {
		return nil
	}
	if err := SeedRulesV2(ctx, e.st, e.clk); err != nil {
		return err
	}
	e.seededV2 = true
	return nil
}

// trySeedV3 runs seedV3 and only logs a failure: the seed is retried on the
// next pass, and evaluation goes on without the router rules meanwhile.
func (e *Engine) trySeedV3(ctx context.Context) {
	if err := e.seedV3(ctx); err != nil {
		slog.Error("alert: writing the router default rules failed, will retry", "err", err)
	}
}

// seedV3 writes the router default rules unless an earlier pass already did.
func (e *Engine) seedV3(ctx context.Context) error {
	if e.seededV3 {
		return nil
	}
	if err := SeedRulesV3(ctx, e.st, e.clk); err != nil {
		return err
	}
	e.seededV3 = true
	return nil
}

// trySeedV4 runs seedV4 and only logs a failure: the seed is retried on the
// next pass, and evaluation goes on without the container rules meanwhile.
func (e *Engine) trySeedV4(ctx context.Context) {
	if err := e.seedV4(ctx); err != nil {
		slog.Error("alert: writing the container default rules failed, will retry", "err", err)
	}
}

// seedV4 writes the container default rules unless an earlier pass already did.
func (e *Engine) seedV4(ctx context.Context) error {
	if e.seededV4 {
		return nil
	}
	if err := SeedRulesV4(ctx, e.st, e.clk); err != nil {
		return err
	}
	e.seededV4 = true
	return nil
}
