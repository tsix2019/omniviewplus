package alert

import (
	"context"
	"log/slog"
	"sync"
	"time"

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
	insertAlert  func(ctx context.Context, a *store.Alert) (int64, error)
	resolveAlert func(ctx context.Context, id, atMS int64) error
	setNotified  func(ctx context.Context, id, atMS int64) error
	// Indirections so tests can make the reads of a cycle fail.
	listDevices   func(ctx context.Context) ([]store.Device, error)
	listSilences  func(ctx context.Context) ([]store.Silence, error)
	listProbes    func(ctx context.Context, deviceID int64) ([]store.Probe, error)
	recentProbeOK func(ctx context.Context, probeID int64, n int) ([]bool, error)

	mu     sync.Mutex
	loaded bool

	// seededV2 is set once SeedRulesV2 has succeeded. Only the goroutine
	// that runs tick reads or writes it.
	seededV2 bool
	states   map[string]*state // keyed by the alert dedup key; absent = ok

	// lastRules is the last rule set ListAlertRules returned successfully.
	// One corrupt row fails the whole list; evaluation then goes on with
	// this set instead of stopping. lastRulesErrLog rate-limits that error log.
	lastRules       []store.AlertRule
	lastRulesErrLog time.Time

	// testGates throttles test sends: channel id -> *testGate.
	testGates sync.Map
}

func NewEngine(st *store.Store, ing *ingest.Hub, n *notify.Dispatcher, bus *stream.Bus, clk clock.Clock, publicURL string) *Engine {
	return &Engine{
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
		states:         map[string]*state{},
	}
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
// the first evaluation. A failure is returned so the next tick retries; the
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
	e.mu.Lock()
	defer e.mu.Unlock()
	for i := range firing {
		a := firing[i]
		e.states[a.Key] = &state{phase: phaseFiring, alert: &a}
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
	if err := e.evalOnce(ctx); err != nil {
		slog.Error("alert: evaluation failed", "err", err)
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
