package traffic

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"math"
	"slices"
	"sync"
	"time"

	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/clock"
	"github.com/tsix2019/omniviewplus/proto/metrics"
	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
)

const (
	// maxCounter is the largest counter value the ledger accepts: 2^53, the
	// largest float64 below which every integer is exact. Agents report
	// bytes since their start, so a real value never comes near it; a larger
	// one is treated like a missing sample.
	maxCounter = 1 << 53
	// maxCycleBytes caps the bytes counted per direction in one cycle (1 EiB).
	// Every accepted delta is at most maxCounter, so an agent that keeps
	// "restarting" at maxCounter saturates here instead of overflowing, and
	// rx + tx plus adjustments still fit in an int64.
	maxCycleBytes = 1 << 60
	// recordTimeout is the context deadline of one batch. store.Write
	// honours it only while the batch waits to be queued for the writer;
	// once queued, the recorder waits until the writer runs it, however long
	// that takes, and a batch whose deadline passed meanwhile fails to begin
	// its transaction and is dropped. Observe never waits for any of this
	// (it only queues). A dropped batch loses nothing: the stored baseline
	// stays, so the next report's delta contains its bytes.
	recordTimeout = time.Minute
)

// ErrInvalidAnchor is returned by SetPlan for a negative anchor or one in the future.
var ErrInvalidAnchor = errors.New("traffic: anchor_at must not be negative or in the future")

// ErrNotResettable is returned by Reset for monthly plans, whose cycles follow the calendar.
var ErrNotResettable = errors.New("traffic: monthly cycles cannot be reset manually")

// Ledger accumulates per-device traffic into billing cycles.
type Ledger struct {
	st  *store.Store
	clk clock.Clock

	// mu serializes plan mutations and cache reloads, and is held across
	// their store writes. plans is changed only with mu held, so a holder of
	// mu may read it freely. The recorder re-reads the plan in its write
	// transaction, so a stale cache can never corrupt data.
	mu    sync.RWMutex
	plans map[int64]store.TrafficPlan
	// cacheMu guards plans for Observe, which must not wait behind mu: a plan
	// edit holds mu while the store's writer may be busy for minutes.
	// Changes of plans take it too, briefly, and never across I/O.
	cacheMu sync.RWMutex

	// pending holds, per device, the newest counter values Observe queued
	// and the recorder has not written yet. wake (capacity 1) tells the
	// recorder there is work.
	pmu     sync.Mutex
	pending map[int64]pendingReport
	wake    chan struct{}
	// drainMu lets one flush run at a time, which keeps each device's
	// reports in order.
	drainMu sync.Mutex
}

// pendingReport is the newest unrecorded counter values of one device.
type pendingReport struct {
	iface  string // the plan interface the values were picked for
	tsMS   int64
	rx, tx *float64
}

// NewLedger loads all existing plans.
func NewLedger(ctx context.Context, st *store.Store, clk clock.Clock) (*Ledger, error) {
	l := &Ledger{
		st: st, clk: clk, plans: map[int64]store.TrafficPlan{},
		pending: map[int64]pendingReport{}, wake: make(chan struct{}, 1),
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if err := l.reloadLocked(ctx); err != nil {
		return nil, err
	}
	return l, nil
}

// reloadLocked replaces the plan cache with the database content. The caller holds l.mu.
func (l *Ledger) reloadLocked(ctx context.Context) error {
	list, err := l.st.ListTrafficPlans(ctx)
	if err != nil {
		return err
	}
	m := make(map[int64]store.TrafficPlan, len(list))
	for _, p := range list {
		m[p.DeviceID] = p
	}
	l.cacheMu.Lock()
	l.plans = m
	l.cacheMu.Unlock()
	return nil
}

// pickCounters returns the plan interface's two cumulative counters from a
// report. A value that is negative, NaN or above maxCounter counts as missing.
func pickCounters(samples []*ovpv1.Sample, iface string) (rx, tx *float64) {
	for _, s := range samples {
		if s.GetLabel() != iface {
			continue
		}
		v := s.GetValue()
		if !(v >= 0 && v <= maxCounter) {
			continue
		}
		switch s.GetMetric() {
		case metrics.NetRxTotal:
			rx = &v
		case metrics.NetTxTotal:
			tx = &v
		}
	}
	return rx, tx
}

// applyCounter adds the growth of one cumulative counter to acc and remembers the new value.
// The first value only sets the baseline; a value below the previous one means the
// counter restarted from zero (the agent restarted), so the value itself is the growth.
// acc saturates at maxCycleBytes.
func applyCounter(acc *int64, last **float64, cur *float64) {
	if cur == nil {
		return
	}
	v := *cur
	if *last != nil {
		var d int64
		if prev := **last; v >= prev {
			d = int64(math.Round(v - prev))
		} else {
			d = int64(math.Round(v))
		}
		*acc = min(*acc+d, maxCycleBytes)
	}
	*last = &v
}

// currentUsageTx returns the usage row a report stamped tsMS belongs to. The row is
// not saved. A cycle never moves backwards: reports older than the newest cycle are
// counted in the newest cycle.
func currentUsageTx(ctx context.Context, tx *sql.Tx, p *store.TrafficPlan, tsMS int64) (*store.TrafficUsage, error) {
	latest, err := store.LatestTrafficUsageTx(ctx, tx, p.DeviceID)
	if err != nil {
		return nil, err
	}
	start := CycleStartMS(p, tsMS)
	if latest == nil {
		return &store.TrafficUsage{DeviceID: p.DeviceID, CycleStart: start}, nil
	}
	if latest.CycleStart >= start {
		return latest, nil
	}
	return &store.TrafficUsage{
		DeviceID: p.DeviceID, CycleStart: start,
		LastRXTotal: latest.LastRXTotal, LastTXTotal: latest.LastTXTotal,
	}, nil
}

// Observe feeds one agent report into the ledger. It has the signature of
// ingest.Options.OnReport; tsMS is the hub-side storage time of the report.
//
// Observe runs on the agent connection's read loop, which must keep reading
// (pongs included) even while the store's writer is busy for minutes with a
// backup. So it never writes: it queues the plan interface's counter values
// and wakes the recorder (RunRecorder). Reports queued before the recorder
// gets to them are merged, the newest value of each counter winning; that
// loses nothing, because the counters are cumulative and the next recorded
// delta contains the skipped reports' bytes.
func (l *Ledger) Observe(deviceID int64, tsMS int64, samples []*ovpv1.Sample) {
	l.cacheMu.RLock()
	p, ok := l.plans[deviceID]
	l.cacheMu.RUnlock()
	if !ok {
		return
	}
	rx, tx := pickCounters(samples, p.Iface)
	if rx == nil && tx == nil {
		return
	}
	l.pmu.Lock()
	if old, ok := l.pending[deviceID]; ok && old.iface == p.Iface {
		if rx == nil {
			rx = old.rx
		}
		if tx == nil {
			tx = old.tx
		}
		tsMS = max(tsMS, old.tsMS)
	}
	l.pending[deviceID] = pendingReport{iface: p.Iface, tsMS: tsMS, rx: rx, tx: tx}
	l.pmu.Unlock()
	select {
	case l.wake <- struct{}{}:
	default: // a wake-up is already pending
	}
}

// RunRecorder writes the reports Observe queued until ctx is cancelled.
// Reports still queued then are dropped, which loses nothing (see Observe).
func (l *Ledger) RunRecorder(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-l.wake:
			wctx, cancel := context.WithTimeout(ctx, recordTimeout)
			err := l.flush(wctx)
			cancel()
			if err != nil && ctx.Err() == nil {
				slog.Warn("traffic: record usage failed", "err", err)
			}
		}
	}
}

// flush writes every queued report in one transaction. On an error the
// batch is dropped; the stored baselines stay, so nothing is lost.
func (l *Ledger) flush(ctx context.Context) error {
	l.drainMu.Lock()
	defer l.drainMu.Unlock()
	l.pmu.Lock()
	batch := l.pending
	l.pending = make(map[int64]pendingReport, len(batch))
	l.pmu.Unlock()
	if len(batch) == 0 {
		return nil
	}
	ids := make([]int64, 0, len(batch))
	for id := range batch {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	return l.st.Write(ctx, func(tx *sql.Tx) error {
		for _, id := range ids {
			if err := recordTx(ctx, tx, id, batch[id]); err != nil {
				return err
			}
		}
		return nil
	})
}

// recordTx adds one queued report to the device's current cycle.
func recordTx(ctx context.Context, tx *sql.Tx, deviceID int64, r pendingReport) error {
	p, err := store.GetTrafficPlanTx(ctx, tx, deviceID)
	if err != nil || p == nil {
		return err
	}
	if p.Iface != r.iface {
		// The plan's interface changed after the report was queued; its
		// counters are unrelated to the new interface.
		return nil
	}
	if r.tsMS < p.AnchorAt {
		// The report predates the plan's current start. Plan changes record
		// the queued report first (writeAfterQueued), so this is a backstop
		// for a report stamped before the change but queued after it began
		// (or an agent's buffered report). Its growth belongs to no cycle of
		// this plan. It only moves the
		// baseline of an existing cycle, so that the next report counts
		// from here, and it starts no cycle of its own.
		u, err := store.LatestTrafficUsageTx(ctx, tx, deviceID)
		if err != nil || u == nil {
			return err
		}
		if r.rx != nil {
			v := *r.rx
			u.LastRXTotal = &v
		}
		if r.tx != nil {
			v := *r.tx
			u.LastTXTotal = &v
		}
		return store.SaveTrafficUsageTx(ctx, tx, u)
	}
	u, err := currentUsageTx(ctx, tx, p, r.tsMS)
	if err != nil {
		return err
	}
	applyCounter(&u.RX, &u.LastRXTotal, r.rx)
	applyCounter(&u.TX, &u.LastTXTotal, r.tx)
	return store.SaveTrafficUsageTx(ctx, tx, u)
}

// takePending removes and returns the queued report of one device. The
// caller holds drainMu, so no flush is writing an older report of the
// device at the same time.
func (l *Ledger) takePending(deviceID int64) (pendingReport, bool) {
	l.pmu.Lock()
	defer l.pmu.Unlock()
	r, ok := l.pending[deviceID]
	delete(l.pending, deviceID)
	return r, ok
}

// requeue puts back a report taken by takePending whose write failed. A
// report queued since then is newer and wins; it only borrows the missing
// counters of the same interface.
func (l *Ledger) requeue(deviceID int64, r pendingReport) {
	l.pmu.Lock()
	if newer, ok := l.pending[deviceID]; ok {
		if newer.iface == r.iface {
			if newer.rx == nil {
				newer.rx = r.rx
			}
			if newer.tx == nil {
				newer.tx = r.tx
			}
			newer.tsMS = max(newer.tsMS, r.tsMS)
			l.pending[deviceID] = newer
		}
	} else {
		l.pending[deviceID] = r
	}
	l.pmu.Unlock()
	select {
	case l.wake <- struct{}{}:
	default:
	}
}

// writeAfterQueued runs a change of one device's plan or usage in a write
// transaction that first records the device's queued report under the plan
// as it was. A report from before the change therefore counts in the cycle
// it belongs to: it can neither be merged with a later report into one
// stamped after the change, nor be added on top of a calibration. drainMu
// also waits for a flush that already took the report. nowMS is read after
// the queue was drained.
func (l *Ledger) writeAfterQueued(ctx context.Context, deviceID int64, fn func(tx *sql.Tx, nowMS int64) error) error {
	l.drainMu.Lock()
	defer l.drainMu.Unlock()
	r, queued := l.takePending(deviceID)
	now := l.clk.Now().UnixMilli()
	err := l.st.Write(ctx, func(tx *sql.Tx) error {
		if queued {
			if err := recordTx(ctx, tx, deviceID, r); err != nil {
				return err
			}
		}
		return fn(tx, now)
	})
	if err != nil && queued {
		l.requeue(deviceID, r)
	}
	return err
}

// SetPlan creates or replaces the plan of a device. Changing the interface drops
// the counter baseline, because the old interface's counters are unrelated.
//
// AnchorAt 0 is resolved against the plan as stored when the transaction
// runs: an existing plan of the same cycle kind keeps its anchor, otherwise
// the anchor is the current time. A negative or future anchor is
// ErrInvalidAnchor.
func (l *Ledger) SetPlan(ctx context.Context, p store.TrafficPlan) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	err := l.writeAfterQueued(ctx, p.DeviceID, func(tx *sql.Tx, now int64) error {
		old, err := store.GetTrafficPlanTx(ctx, tx, p.DeviceID)
		if err != nil {
			return err
		}
		if p.AnchorAt == 0 {
			if old != nil && old.CycleKind == p.CycleKind {
				p.AnchorAt = old.AnchorAt
			} else {
				p.AnchorAt = now
			}
		}
		if p.AnchorAt < 0 || p.AnchorAt > now {
			return ErrInvalidAnchor
		}
		if err := store.UpsertTrafficPlanTx(ctx, tx, &p); err != nil {
			return err
		}
		if old != nil && old.Iface != p.Iface {
			return store.ClearTrafficBaselineTx(ctx, tx, p.DeviceID)
		}
		return nil
	})
	if err != nil {
		return err
	}
	l.cacheMu.Lock()
	l.plans[p.DeviceID] = p
	l.cacheMu.Unlock()
	return nil
}

// DeletePlan removes the plan and its usage history.
func (l *Ledger) DeletePlan(ctx context.Context, deviceID int64) (existed bool, err error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	err = l.writeAfterQueued(ctx, deviceID, func(tx *sql.Tx, _ int64) error {
		var err error
		existed, err = store.DeleteTrafficPlanTx(ctx, tx, deviceID)
		return err
	})
	if err != nil {
		return false, err
	}
	l.cacheMu.Lock()
	delete(l.plans, deviceID)
	l.cacheMu.Unlock()
	return existed, nil
}

// Calibrate sets the adjustment so that the current cycle's merged usage equals usedBytes.
func (l *Ledger) Calibrate(ctx context.Context, deviceID, usedBytes int64) error {
	return l.writeAfterQueued(ctx, deviceID, func(tx *sql.Tx, now int64) error {
		p, err := store.GetTrafficPlanTx(ctx, tx, deviceID)
		if err != nil {
			return err
		}
		if p == nil {
			return store.ErrNotFound
		}
		u, err := currentUsageTx(ctx, tx, p, now)
		if err != nil {
			return err
		}
		u.AdjRX, u.AdjTX = SplitCalibration(p.Direction, u.RX, u.TX, u.AdjRX, u.AdjTX, usedBytes)
		return store.SaveTrafficUsageTx(ctx, tx, u)
	})
}

// Reset starts a new cycle now. Only manual and fixed-days plans can be reset.
func (l *Ledger) Reset(ctx context.Context, deviceID int64) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	var updated store.TrafficPlan
	err := l.writeAfterQueued(ctx, deviceID, func(tx *sql.Tx, now int64) error {
		p, err := store.GetTrafficPlanTx(ctx, tx, deviceID)
		if err != nil {
			return err
		}
		if p == nil {
			return store.ErrNotFound
		}
		if p.CycleKind == "monthly" {
			return ErrNotResettable
		}
		p.AnchorAt, p.UpdatedAt = now, now
		if err := store.UpsertTrafficPlanTx(ctx, tx, p); err != nil {
			return err
		}
		u, err := currentUsageTx(ctx, tx, p, now)
		if err != nil {
			return err
		}
		updated = *p
		return store.SaveTrafficUsageTx(ctx, tx, u)
	})
	if err != nil {
		return err
	}
	l.cacheMu.Lock()
	l.plans[deviceID] = updated
	l.cacheMu.Unlock()
	return nil
}

// Status is the plan of a device together with its current-cycle usage.
type Status struct {
	Plan     store.TrafficPlan
	Usage    store.TrafficUsage // current cycle; zero counters when nothing was recorded yet
	CycleEnd *int64             // nil for manual cycles
	Used     int64              // merged by Plan.Direction
	QuotaPct *float64           // nil when QuotaBytes == 0
	DaysLeft *float64           // nil when ExpiresAt == nil
}

// Status returns store.ErrNotFound when the device has no plan.
func (l *Ledger) Status(ctx context.Context, deviceID int64) (*Status, error) {
	p, err := l.st.GetTrafficPlan(ctx, deviceID)
	if err != nil {
		return nil, err
	}
	latest, err := l.st.LatestTrafficUsage(ctx, deviceID)
	if err != nil {
		return nil, err
	}
	return buildStatus(p, latest, l.clk.Now().UnixMilli()), nil
}

func buildStatus(p *store.TrafficPlan, latest *store.TrafficUsage, nowMS int64) *Status {
	start := CycleStartMS(p, nowMS)
	u := store.TrafficUsage{DeviceID: p.DeviceID, CycleStart: start}
	if latest != nil && latest.CycleStart >= start {
		u = *latest
	}
	s := &Status{Plan: *p, Usage: u, Used: Used(p.Direction, &u)}
	if end, ok := CycleEndMS(p, nowMS); ok {
		s.CycleEnd = &end
	}
	if p.QuotaBytes > 0 {
		pct := float64(s.Used) / float64(p.QuotaBytes) * 100
		s.QuotaPct = &pct
	}
	if p.ExpiresAt != nil {
		days := float64(*p.ExpiresAt-nowMS) / float64(dayMS)
		s.DaysLeft = &days
	}
	return s
}

// Used merges both directions of a usage row according to the plan's direction.
func Used(direction string, u *store.TrafficUsage) int64 {
	rx := max(u.RX+u.AdjRX, 0)
	tx := max(u.TX+u.AdjTX, 0)
	switch direction {
	case "rx":
		return rx
	case "tx":
		return tx
	case "max":
		return max(rx, tx)
	default: // both
		return rx + tx
	}
}

// SplitCalibration converts "the provider says `used` bytes were consumed in this
// cycle" into per-direction adjustments, such that Used() returns exactly `used`:
//   - rx / tx: only that direction is adjusted, the other adjustment is kept;
//   - both: the total is split in the measured rx:tx ratio (half and half when nothing was measured);
//   - max: both directions are scaled by the same factor so the larger one equals `used`.
func SplitCalibration(direction string, rx, tx, adjRX, adjTX, used int64) (newAdjRX, newAdjTX int64) {
	switch direction {
	case "rx":
		return used - rx, adjTX
	case "tx":
		return adjRX, used - tx
	case "max":
		m := max(rx, tx)
		if m == 0 {
			return used, 0
		}
		scale := float64(used) / float64(m)
		return int64(math.Round(float64(rx)*scale)) - rx, int64(math.Round(float64(tx)*scale)) - tx
	default: // both
		sum := rx + tx
		if sum == 0 {
			half := used / 2
			return half, used - half
		}
		newRX := int64(math.Round(float64(rx) * float64(used) / float64(sum)))
		return newRX - rx, (used - newRX) - tx
	}
}
