package traffic

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/clock"
	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
)

var t0 = time.Date(2027, 3, 1, 0, 0, 0, 0, time.UTC)

type ledgerEnv struct {
	l   *Ledger
	st  *store.Store
	clk *clock.Fake
	dev int64
}

func newLedgerEnv(t *testing.T) *ledgerEnv {
	t.Helper()
	ctx := context.Background()
	clk := clock.NewFake(t0)
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "ovp.db"), clk)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	dev, err := st.CreateDevice(ctx, "vps-1", "", "hash-1", "")
	if err != nil {
		t.Fatal(err)
	}
	l, err := NewLedger(ctx, st, clk)
	if err != nil {
		t.Fatal(err)
	}
	return &ledgerEnv{l: l, st: st, clk: clk, dev: dev}
}

func (e *ledgerEnv) addDevice(t *testing.T, n int) int64 {
	t.Helper()
	id, err := e.st.CreateDevice(context.Background(), fmt.Sprintf("vps-%d", n), "", fmt.Sprintf("hash-%d", n), "")
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func (e *ledgerEnv) setPlan(t *testing.T, p store.TrafficPlan) {
	t.Helper()
	if p.DeviceID == 0 {
		p.DeviceID = e.dev
	}
	if p.Direction == "" {
		p.Direction = "both"
	}
	if p.TZ == "" {
		p.TZ = "UTC"
	}
	if p.CycleDay == 0 {
		p.CycleDay = 1
	}
	if p.CycleDays == 0 {
		p.CycleDays = 30
	}
	if err := e.l.SetPlan(context.Background(), p); err != nil {
		t.Fatal(err)
	}
}

// rows returns the device's usage rows, newest first.
func (e *ledgerEnv) rows(t *testing.T) []store.TrafficUsage {
	t.Helper()
	rows, err := e.st.ListTrafficUsage(context.Background(), e.dev, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	return rows
}

func (e *ledgerEnv) status(t *testing.T) *Status {
	t.Helper()
	s, err := e.l.Status(context.Background(), e.dev)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// observe feeds a report through Observe and records it at once, as the
// recorder goroutine would.
func observe(t *testing.T, l *Ledger, dev, tsMS int64, samples []*ovpv1.Sample) {
	t.Helper()
	l.Observe(dev, tsMS, samples)
	if err := l.flush(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func (e *ledgerEnv) observe(t *testing.T, dev, tsMS int64, samples []*ovpv1.Sample) {
	t.Helper()
	observe(t, e.l, dev, tsMS, samples)
}

func counters(label string, rx, tx float64) []*ovpv1.Sample {
	return []*ovpv1.Sample{
		{Metric: "cpu.usage", Label: "", Value: 12},
		{Metric: "net.rx_total", Label: label, Value: rx},
		{Metric: "net.tx_total", Label: label, Value: tx},
	}
}

func TestObserveCounterDeltas(t *testing.T) {
	e := newLedgerEnv(t)
	e.setPlan(t, store.TrafficPlan{CycleKind: "manual", AnchorAt: t0.UnixMilli()})
	steps := []struct {
		name           string
		rx, tx         float64
		wantRX, wantTX int64
	}{
		{"first report only sets the baseline", 1000, 500, 0, 0},
		{"normal growth", 1500, 700, 500, 200},
		{"no change", 1500, 700, 500, 200},
		{"agent restart: counters start again from zero", 100, 50, 600, 250},
		{"growth after restart", 400, 50, 900, 250},
		{"one counter resets to exactly zero", 0, 60, 900, 260},
	}
	ts := t0.UnixMilli()
	for _, s := range steps {
		ts += 30_000
		e.observe(t, e.dev, ts, counters("", s.rx, s.tx))
		rows := e.rows(t)
		if len(rows) != 1 {
			t.Fatalf("%s: %d rows, want 1", s.name, len(rows))
		}
		if rows[0].RX != s.wantRX || rows[0].TX != s.wantTX {
			t.Fatalf("%s: rx/tx = %d/%d, want %d/%d", s.name, rows[0].RX, rows[0].TX, s.wantRX, s.wantTX)
		}
	}
}

func TestObserveFiltersByInterfaceAndPlan(t *testing.T) {
	e := newLedgerEnv(t)
	other := e.addDevice(t, 2)

	// A device without a plan is ignored entirely.
	e.observe(t, other, t0.UnixMilli(), counters("", 1, 1))
	if rows, _ := e.st.ListTrafficUsage(context.Background(), other, 0, 10); len(rows) != 0 {
		t.Fatalf("device without plan got %d usage rows", len(rows))
	}

	e.setPlan(t, store.TrafficPlan{CycleKind: "manual", AnchorAt: t0.UnixMilli(), Iface: "eth0"})
	mixed := func(total, eth0 float64) []*ovpv1.Sample {
		return append(counters("", total, total), counters("eth0", eth0, eth0)...)
	}
	e.observe(t, e.dev, t0.UnixMilli()+1000, mixed(90000, 1000))
	e.observe(t, e.dev, t0.UnixMilli()+2000, mixed(99000, 1300))
	rows := e.rows(t)
	if len(rows) != 1 || rows[0].RX != 300 || rows[0].TX != 300 {
		t.Fatalf("rows = %+v, want one row with 300/300", rows)
	}

	// A report without the plan's interface changes nothing.
	e.observe(t, e.dev, t0.UnixMilli()+3000, counters("wlan0", 5, 5))
	if rows := e.rows(t); rows[0].RX != 300 {
		t.Fatalf("foreign interface changed usage: %+v", rows[0])
	}

	// Only one direction present: the other baseline is untouched.
	e.observe(t, e.dev, t0.UnixMilli()+4000, []*ovpv1.Sample{{Metric: "net.rx_total", Label: "eth0", Value: 1400}})
	rows = e.rows(t)
	if rows[0].RX != 400 || rows[0].TX != 300 || *rows[0].LastTXTotal != 1300 {
		t.Fatalf("single-direction report: %+v", rows[0])
	}
}

func TestCycleRollover(t *testing.T) {
	// Every plan exists since before its reports: reports stamped before the
	// anchor would only move the baseline.
	anchor := mustMS(t, "2027-01-01T00:00:00Z")
	cases := []struct {
		name          string
		plan          store.TrafficPlan
		before, after string // report times on each side of the boundary
		oldStart      string
		newStart      string
	}{
		{"utc month", store.TrafficPlan{CycleKind: "monthly", CycleDay: 1, TZ: "UTC", AnchorAt: anchor},
			"2027-02-28T23:59:30Z", "2027-03-01T00:00:30Z", "2027-02-01T00:00:00Z", "2027-03-01T00:00:00Z"},
		{"timezone: shanghai month starts at 16:00Z", store.TrafficPlan{CycleKind: "monthly", CycleDay: 1, TZ: "Asia/Shanghai", AnchorAt: anchor},
			"2027-02-28T15:59:30Z", "2027-02-28T16:00:30Z", "2027-01-31T16:00:00Z", "2027-02-28T16:00:00Z"},
		{"month end: day 31 clamps to feb 28", store.TrafficPlan{CycleKind: "monthly", CycleDay: 31, TZ: "UTC", AnchorAt: anchor},
			"2027-02-27T23:59:30Z", "2027-02-28T00:00:30Z", "2027-01-31T00:00:00Z", "2027-02-28T00:00:00Z"},
		{"fixed days", store.TrafficPlan{CycleKind: "days", CycleDays: 30, AnchorAt: anchor},
			"2027-01-30T23:59:30Z", "2027-01-31T00:00:30Z", "2027-01-01T00:00:00Z", "2027-01-31T00:00:00Z"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := newLedgerEnv(t)
			e.setPlan(t, c.plan)
			before, after := mustMS(t, c.before), mustMS(t, c.after)

			e.observe(t, e.dev, before, counters("", 1000, 1000))
			e.observe(t, e.dev, before+10_000, counters("", 1400, 1100))
			e.observe(t, e.dev, after, counters("", 2000, 1300))

			rows := e.rows(t)
			if len(rows) != 2 {
				t.Fatalf("%d rows, want 2", len(rows))
			}
			cur, old := rows[0], rows[1]
			if fmtMS(old.CycleStart) != c.oldStart || fmtMS(cur.CycleStart) != c.newStart {
				t.Fatalf("cycle starts = %s, %s; want %s, %s", fmtMS(old.CycleStart), fmtMS(cur.CycleStart), c.oldStart, c.newStart)
			}
			if old.RX != 400 || old.TX != 100 {
				t.Errorf("old cycle = %d/%d, want 400/100", old.RX, old.TX)
			}
			if cur.RX != 600 || cur.TX != 200 {
				t.Errorf("new cycle = %d/%d, want 600/200 (baseline inherited)", cur.RX, cur.TX)
			}

			// A late report stamped inside the old cycle is counted in the newest one.
			e.observe(t, e.dev, before+20_000, counters("", 2100, 1300))
			rows = e.rows(t)
			if len(rows) != 2 || rows[0].RX != 700 || rows[1].RX != 400 {
				t.Errorf("late report: rows = %+v", rows)
			}
		})
	}
}

func TestUsed(t *testing.T) {
	u := &store.TrafficUsage{RX: 300, TX: 100, AdjRX: 50, AdjTX: -500}
	cases := map[string]int64{"both": 350, "rx": 350, "tx": 0, "max": 350, "": 350}
	for dir, want := range cases {
		if got := Used(dir, u); got != want {
			t.Errorf("Used(%q) = %d, want %d", dir, got, want)
		}
	}
}

func TestSplitCalibration(t *testing.T) {
	cases := []struct {
		name                 string
		direction            string
		rx, tx, adjRX, adjTX int64
		used                 int64
		wantAdjRX, wantAdjTX int64
	}{
		{"both splits proportionally", "both", 300, 100, 0, 0, 800, 300, 100},
		{"both replaces earlier adjustment", "both", 300, 100, 7, 9, 400, 0, 0},
		{"both with nothing measured splits in half", "both", 0, 0, 0, 0, 101, 50, 51},
		{"both calibrated down to zero", "both", 300, 100, 0, 0, 0, -300, -100},
		{"rx only touches rx", "rx", 300, 100, 0, 9, 1000, 700, 9},
		{"tx only touches tx", "tx", 300, 100, 7, 0, 50, 7, -50},
		{"max scales both directions", "max", 300, 100, 0, 0, 600, 300, 100},
		{"max with nothing measured", "max", 0, 0, 0, 0, 10, 10, 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			gotRX, gotTX := SplitCalibration(c.direction, c.rx, c.tx, c.adjRX, c.adjTX, c.used)
			if gotRX != c.wantAdjRX || gotTX != c.wantAdjTX {
				t.Fatalf("adj = %d/%d, want %d/%d", gotRX, gotTX, c.wantAdjRX, c.wantAdjTX)
			}
			u := &store.TrafficUsage{RX: c.rx, TX: c.tx, AdjRX: gotRX, AdjTX: gotTX}
			if got := Used(c.direction, u); got != c.used {
				t.Fatalf("Used after calibration = %d, want %d", got, c.used)
			}
		})
	}
}

func TestCalibrate(t *testing.T) {
	ctx := context.Background()
	e := newLedgerEnv(t)

	if err := e.l.Calibrate(ctx, e.dev, 1); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("calibrate without plan: err = %v, want ErrNotFound", err)
	}

	e.setPlan(t, store.TrafficPlan{CycleKind: "manual", AnchorAt: t0.UnixMilli(), QuotaBytes: 1600})

	// Calibrating before any report creates the cycle row.
	if err := e.l.Calibrate(ctx, e.dev, 40); err != nil {
		t.Fatal(err)
	}
	if got := e.status(t).Used; got != 40 {
		t.Fatalf("used = %d, want 40", got)
	}

	e.observe(t, e.dev, t0.UnixMilli()+1000, counters("", 1000, 1000))
	e.observe(t, e.dev, t0.UnixMilli()+2000, counters("", 1300, 1100))
	if err := e.l.Calibrate(ctx, e.dev, 800); err != nil {
		t.Fatal(err)
	}
	s := e.status(t)
	if s.Used != 800 || *s.QuotaPct != 50 {
		t.Fatalf("after calibrate: used = %d, pct = %v; want 800, 50", s.Used, *s.QuotaPct)
	}

	// Later traffic keeps counting on top of the calibrated value.
	e.observe(t, e.dev, t0.UnixMilli()+3000, counters("", 1400, 1100))
	if got := e.status(t).Used; got != 900 {
		t.Fatalf("used after more traffic = %d, want 900", got)
	}
}

func TestReset(t *testing.T) {
	ctx := context.Background()

	t.Run("without plan", func(t *testing.T) {
		e := newLedgerEnv(t)
		if err := e.l.Reset(ctx, e.dev); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("err = %v, want ErrNotFound", err)
		}
	})

	t.Run("monthly is rejected", func(t *testing.T) {
		e := newLedgerEnv(t)
		e.setPlan(t, store.TrafficPlan{CycleKind: "monthly"})
		if err := e.l.Reset(ctx, e.dev); !errors.Is(err, ErrNotResettable) {
			t.Fatalf("err = %v, want ErrNotResettable", err)
		}
	})

	for _, kind := range []string{"manual", "days"} {
		t.Run(kind+" starts a new cycle now", func(t *testing.T) {
			e := newLedgerEnv(t)
			e.setPlan(t, store.TrafficPlan{CycleKind: kind, AnchorAt: t0.UnixMilli()})
			e.observe(t, e.dev, t0.UnixMilli()+1000, counters("", 1000, 1000))
			e.observe(t, e.dev, t0.UnixMilli()+2000, counters("", 1500, 1000))

			e.clk.Advance(time.Hour)
			now := e.clk.Now().UnixMilli()
			if err := e.l.Reset(ctx, e.dev); err != nil {
				t.Fatal(err)
			}

			s := e.status(t)
			if s.Plan.AnchorAt != now || s.Usage.CycleStart != now || s.Used != 0 {
				t.Fatalf("after reset: anchor = %d, cycle = %d, used = %d; want %d, %d, 0", s.Plan.AnchorAt, s.Usage.CycleStart, s.Used, now, now)
			}
			rows := e.rows(t)
			if len(rows) != 2 || rows[1].RX != 500 || rows[0].LastRXTotal == nil || *rows[0].LastRXTotal != 1500 {
				t.Fatalf("rows after reset = %+v", rows)
			}

			// The first report after the reset counts only the bytes since the last report.
			e.observe(t, e.dev, now+1000, counters("", 1800, 1000))
			rows = e.rows(t)
			if rows[0].RX != 300 || rows[1].RX != 500 {
				t.Fatalf("after reset + traffic: rows = %+v", rows)
			}
		})
	}
}

func TestSetPlanInterfaceChangeClearsBaseline(t *testing.T) {
	e := newLedgerEnv(t)
	e.setPlan(t, store.TrafficPlan{CycleKind: "manual", AnchorAt: t0.UnixMilli()})
	e.observe(t, e.dev, t0.UnixMilli()+1000, append(counters("", 1000, 1000), counters("eth0", 5000, 5000)...))

	e.setPlan(t, store.TrafficPlan{CycleKind: "manual", AnchorAt: t0.UnixMilli(), Iface: "eth0"})
	e.observe(t, e.dev, t0.UnixMilli()+2000, counters("eth0", 5200, 5000))
	if rows := e.rows(t); rows[0].RX != 0 {
		t.Fatalf("first report on the new interface was counted: %+v", rows[0])
	}
	e.observe(t, e.dev, t0.UnixMilli()+3000, counters("eth0", 5800, 5000))
	if rows := e.rows(t); rows[0].RX != 600 {
		t.Fatalf("rx = %d, want 600", rows[0].RX)
	}

	// Saving the plan again without changing the interface keeps the baseline.
	e.setPlan(t, store.TrafficPlan{CycleKind: "manual", AnchorAt: t0.UnixMilli(), Iface: "eth0", QuotaBytes: 5})
	e.observe(t, e.dev, t0.UnixMilli()+4000, counters("eth0", 5900, 5000))
	if rows := e.rows(t); rows[0].RX != 700 {
		t.Fatalf("rx = %d, want 700", rows[0].RX)
	}
}

func TestStatus(t *testing.T) {
	ctx := context.Background()
	e := newLedgerEnv(t)

	if _, err := e.l.Status(ctx, e.dev); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("status without plan: err = %v, want ErrNotFound", err)
	}

	expires := t0.Add(10 * 24 * time.Hour).UnixMilli()
	// The plan exists since January: reports stamped before its anchor
	// would only move the baseline.
	since := mustMS(t, "2027-01-01T00:00:00Z")
	e.setPlan(t, store.TrafficPlan{CycleKind: "monthly", CycleDay: 1, QuotaBytes: 1000, ExpiresAt: &expires, AnchorAt: since})

	// Nothing recorded yet: a zero row for the cycle that contains "now".
	s := e.status(t)
	if s.Usage.CycleStart != t0.UnixMilli() || s.Used != 0 || *s.QuotaPct != 0 || *s.DaysLeft != 10 {
		t.Fatalf("empty status = %+v", s)
	}
	if s.CycleEnd == nil || fmtMS(*s.CycleEnd) != "2027-04-01T00:00:00Z" {
		t.Fatalf("cycle end = %v", s.CycleEnd)
	}

	// Usage recorded in February must not be shown as the March cycle.
	feb := mustMS(t, "2027-02-10T00:00:00Z")
	e.observe(t, e.dev, feb, counters("", 0, 0))
	e.observe(t, e.dev, feb+1000, counters("", 250, 0))
	s = e.status(t)
	if s.Usage.CycleStart != t0.UnixMilli() || s.Used != 0 {
		t.Fatalf("stale cycle leaked into status: %+v", s.Usage)
	}

	e.observe(t, e.dev, t0.UnixMilli()+1000, counters("", 500, 0))
	s = e.status(t)
	if s.Used != 250 || *s.QuotaPct != 25 {
		t.Fatalf("used = %d, pct = %v; want 250, 25", s.Used, *s.QuotaPct)
	}

	// No quota and no expiry: the optional values are absent.
	e.setPlan(t, store.TrafficPlan{CycleKind: "manual", AnchorAt: t0.UnixMilli()})
	s = e.status(t)
	if s.QuotaPct != nil || s.DaysLeft != nil || s.CycleEnd != nil {
		t.Fatalf("optional values present: %+v", s)
	}
}

func TestDeletePlanAndReload(t *testing.T) {
	ctx := context.Background()
	e := newLedgerEnv(t)
	e.setPlan(t, store.TrafficPlan{CycleKind: "manual", AnchorAt: t0.UnixMilli()})

	// A second ledger on the same store picks up existing plans.
	l2, err := NewLedger(ctx, e.st, e.clk)
	if err != nil {
		t.Fatal(err)
	}
	observe(t, l2, e.dev, t0.UnixMilli()+1000, counters("", 10, 10))
	if len(e.rows(t)) != 1 {
		t.Fatal("reloaded ledger ignored the existing plan")
	}

	existed, err := e.l.DeletePlan(ctx, e.dev)
	if err != nil || !existed {
		t.Fatalf("delete = (%v, %v), want (true, nil)", existed, err)
	}
	existed, err = e.l.DeletePlan(ctx, e.dev)
	if err != nil || existed {
		t.Fatalf("second delete = (%v, %v), want (false, nil)", existed, err)
	}
	if len(e.rows(t)) != 0 {
		t.Fatal("usage survived plan deletion")
	}
	// l2 still has the plan cached, but the transaction re-checks the database.
	observe(t, l2, e.dev, t0.UnixMilli()+2000, counters("", 20, 20))
	if len(e.rows(t)) != 0 {
		t.Fatal("observation recorded for a deleted plan")
	}
}

// Observe runs on the agent connection's read loop, so it must not wait for
// the store's writer, which a backup (VACUUM INTO) can keep busy for minutes.
func TestObserveDoesNotWaitForTheWriter(t *testing.T) {
	e := newLedgerEnv(t)
	e.setPlan(t, store.TrafficPlan{CycleKind: "manual", AnchorAt: t0.UnixMilli()})

	ctx, cancel := context.WithCancel(context.Background())
	recorderDone := make(chan struct{})
	go func() {
		e.l.RunRecorder(ctx)
		close(recorderDone)
	}()
	defer func() {
		cancel()
		<-recorderDone // RunRecorder returns when the context is cancelled
	}()

	entered, release := make(chan struct{}), make(chan struct{})
	writeDone := make(chan error, 1)
	go func() {
		writeDone <- e.st.Write(context.Background(), func(*sql.Tx) error {
			close(entered)
			<-release
			return nil
		})
	}()
	<-entered // the writer is now busy

	// An operator saving a plan now waits for the writer too, while holding
	// the ledger's plan lock; Observe must not wait behind it either.
	setDone := make(chan error, 1)
	go func() {
		setDone <- e.l.SetPlan(context.Background(), store.TrafficPlan{DeviceID: e.dev, CycleKind: "manual", CycleDay: 1,
			CycleDays: 30, AnchorAt: t0.UnixMilli(), TZ: "UTC", Direction: "both", QuotaBytes: 5000})
	}()
	deadline := time.Now().Add(5 * time.Second)
	for e.l.mu.TryRLock() { // until SetPlan holds (or waits for) the lock
		e.l.mu.RUnlock()
		if time.Now().After(deadline) {
			close(release)
			t.Fatal("SetPlan did not take the plan lock")
		}
		runtime.Gosched()
	}

	returned := make(chan struct{})
	go func() {
		e.l.Observe(e.dev, t0.UnixMilli()+1000, counters("", 1000, 1000))
		e.l.Observe(e.dev, t0.UnixMilli()+2000, counters("", 1500, 1200))
		close(returned)
	}()
	select {
	case <-returned:
	case <-time.After(5 * time.Second):
		close(release)
		t.Fatal("Observe waited for the busy store writer")
	}

	close(release)
	if err := <-writeDone; err != nil {
		t.Fatal(err)
	}
	if err := <-setDone; err != nil {
		t.Fatal(err)
	}
	// flush waits for a drain the recorder may have in progress, then records the rest.
	if err := e.l.flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	rows := e.rows(t)
	if len(rows) != 1 || rows[0].LastRXTotal == nil || *rows[0].LastRXTotal != 1500 || *rows[0].LastTXTotal != 1200 {
		t.Fatalf("newest report not recorded: %+v", rows)
	}
}

// Reports queued before a drain are merged: the newest value of each counter
// wins, and the skipped values' bytes are inside the next delta.
func TestObserveCoalescesQueuedReports(t *testing.T) {
	e := newLedgerEnv(t)
	e.setPlan(t, store.TrafficPlan{CycleKind: "manual", AnchorAt: t0.UnixMilli()})
	e.observe(t, e.dev, t0.UnixMilli()+1000, counters("", 1000, 1000))

	e.l.Observe(e.dev, t0.UnixMilli()+2000, counters("", 1100, 1100))
	e.l.Observe(e.dev, t0.UnixMilli()+3000, []*ovpv1.Sample{{Metric: "net.rx_total", Value: 1200}})
	e.l.Observe(e.dev, t0.UnixMilli()+4000, []*ovpv1.Sample{{Metric: "net.tx_total", Value: 1300}})
	if err := e.l.flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	rows := e.rows(t)
	if len(rows) != 1 || rows[0].RX != 200 || rows[0].TX != 300 {
		t.Fatalf("rows = %+v, want one row with 200/300", rows)
	}
}

// A report queued for the plan's old interface is not recorded after the
// interface changed: its counters are unrelated to the new interface.
func TestQueuedReportOfOldInterfaceIsDropped(t *testing.T) {
	e := newLedgerEnv(t)
	e.setPlan(t, store.TrafficPlan{CycleKind: "manual", AnchorAt: t0.UnixMilli()})
	e.l.Observe(e.dev, t0.UnixMilli()+1000, append(counters("", 9000, 9000), counters("eth0", 5000, 5000)...))

	e.setPlan(t, store.TrafficPlan{CycleKind: "manual", AnchorAt: t0.UnixMilli(), Iface: "eth0"})
	e.observe(t, e.dev, t0.UnixMilli()+2000, counters("eth0", 5200, 5000))
	rows := e.rows(t)
	if len(rows) != 1 || rows[0].RX != 0 || *rows[0].LastRXTotal != 5200 {
		t.Fatalf("rows = %+v, want only the eth0 baseline", rows)
	}
}

// A broken or hostile agent cannot overflow the cycle's byte counts: values
// that are negative or above 2^53 are ignored like a missing sample.
func TestObserveIgnoresImplausibleCounters(t *testing.T) {
	e := newLedgerEnv(t)
	e.setPlan(t, store.TrafficPlan{CycleKind: "manual", AnchorAt: t0.UnixMilli()})
	e.observe(t, e.dev, t0.UnixMilli()+1000, counters("", 1000, 1000))
	e.observe(t, e.dev, t0.UnixMilli()+2000, counters("", 1e300, -5))
	e.observe(t, e.dev, t0.UnixMilli()+3000, counters("", 1<<53+2, math.MaxInt64))
	e.observe(t, e.dev, t0.UnixMilli()+4000, counters("", 1500, 1200))
	rows := e.rows(t)
	if len(rows) != 1 || rows[0].RX != 500 || rows[0].TX != 200 {
		t.Fatalf("rows = %+v, want one row with 500/200", rows)
	}
}

// Repeated counter restarts at the largest accepted value saturate the cycle
// count instead of overflowing it.
func TestApplyCounterSaturates(t *testing.T) {
	acc := int64(maxCycleBytes - 10)
	last := new(float64) // a baseline of 0
	big := float64(1 << 53)
	applyCounter(&acc, &last, &big)
	if acc != maxCycleBytes || *last != big {
		t.Fatalf("acc = %d, last = %v; want %d, %v", acc, *last, int64(maxCycleBytes), big)
	}
}

// A report queued before a Reset carries bytes from before the reset. Reset
// records it first, so its bytes count in the old cycle, never in the new
// one, and its counter values become the new cycle's baseline.
func TestReportQueuedBeforeResetIsNotCountedInTheNewCycle(t *testing.T) {
	for _, kind := range []string{"manual", "days"} {
		t.Run(kind, func(t *testing.T) {
			ctx := context.Background()
			e := newLedgerEnv(t)
			e.setPlan(t, store.TrafficPlan{CycleKind: kind, AnchorAt: t0.UnixMilli()})
			e.observe(t, e.dev, t0.UnixMilli()+1000, counters("", 1000, 1000))

			queuedAt := t0.UnixMilli() + 2000
			e.l.Observe(e.dev, queuedAt, counters("", 1600, 1300))
			e.clk.Advance(time.Hour)
			now := e.clk.Now().UnixMilli()
			if err := e.l.Reset(ctx, e.dev); err != nil {
				t.Fatal(err)
			}
			if err := e.l.flush(ctx); err != nil {
				t.Fatal(err)
			}
			rows := e.rows(t)
			if len(rows) != 2 || rows[0].CycleStart != now {
				t.Fatalf("rows after reset = %+v", rows)
			}
			if old := rows[1]; old.RX != 600 || old.TX != 300 {
				t.Fatalf("old cycle = %d/%d, want 600/300 (the queued report's bytes)", old.RX, old.TX)
			}
			cur := rows[0]
			if cur.RX != 0 || cur.TX != 0 || cur.LastRXTotal == nil || *cur.LastRXTotal != 1600 ||
				cur.LastTXTotal == nil || *cur.LastTXTotal != 1300 {
				t.Fatalf("new cycle after the queued report = %+v (last %v/%v); want 0/0 with baseline 1600/1300",
					cur, cur.LastRXTotal, cur.LastTXTotal)
			}
			if s := e.status(t); s.Used != 0 {
				t.Fatalf("used after reset = %d, want 0", s.Used)
			}

			e.observe(t, e.dev, now+1000, counters("", 1800, 1400))
			if rows = e.rows(t); rows[0].RX != 200 || rows[0].TX != 100 {
				t.Fatalf("first report after the reset counted %d/%d, want 200/100", rows[0].RX, rows[0].TX)
			}
		})
	}
}

// A report queued before DeletePlan and recorded after it leaves nothing
// behind: no usage row, and no baseline for a plan created afterwards.
func TestReportQueuedBeforeDeletePlanLeavesNothing(t *testing.T) {
	ctx := context.Background()

	t.Run("recorded after the delete", func(t *testing.T) {
		e := newLedgerEnv(t)
		e.setPlan(t, store.TrafficPlan{CycleKind: "manual", AnchorAt: t0.UnixMilli()})
		e.observe(t, e.dev, t0.UnixMilli()+1000, counters("", 1000, 1000))
		e.l.Observe(e.dev, t0.UnixMilli()+2000, counters("", 1500, 1500))
		if _, err := e.l.DeletePlan(ctx, e.dev); err != nil {
			t.Fatal(err)
		}
		if err := e.l.flush(ctx); err != nil {
			t.Fatal(err)
		}
		if rows := e.rows(t); len(rows) != 0 {
			t.Fatalf("rows after delete = %+v, want none", rows)
		}
	})

	t.Run("recorded after the plan was created again", func(t *testing.T) {
		e := newLedgerEnv(t)
		e.setPlan(t, store.TrafficPlan{CycleKind: "manual", AnchorAt: t0.UnixMilli()})
		e.observe(t, e.dev, t0.UnixMilli()+1000, counters("", 1000, 1000))
		e.l.Observe(e.dev, t0.UnixMilli()+2000, counters("", 1500, 1500))
		if _, err := e.l.DeletePlan(ctx, e.dev); err != nil {
			t.Fatal(err)
		}
		e.clk.Advance(time.Minute)
		now := e.clk.Now().UnixMilli()
		e.setPlan(t, store.TrafficPlan{CycleKind: "manual", AnchorAt: now})
		if err := e.l.flush(ctx); err != nil {
			t.Fatal(err)
		}
		if rows := e.rows(t); len(rows) != 0 {
			t.Fatalf("rows of the new plan after the stale report = %+v, want none", rows)
		}

		// The first report of the new plan only sets the baseline.
		e.observe(t, e.dev, now+1000, counters("", 1700, 1600))
		rows := e.rows(t)
		if len(rows) != 1 || rows[0].RX != 0 || rows[0].TX != 0 || *rows[0].LastRXTotal != 1700 {
			t.Fatalf("rows of the new plan = %+v, want one row with only the baseline 1700", rows)
		}
	})
}

// Observe merges queued reports, newest values and newest time winning. A
// report A queued before a Reset and a report B queued after it must not be
// merged into one report stamped after the reset: the new cycle would then
// count A's pre-reset bytes. It counts only B - A; A's bytes stay in the old cycle.
func TestReportsQueuedAcrossResetAreNotMerged(t *testing.T) {
	for _, kind := range []string{"manual", "days"} {
		t.Run(kind, func(t *testing.T) {
			ctx := context.Background()
			e := newLedgerEnv(t)
			e.setPlan(t, store.TrafficPlan{CycleKind: kind, AnchorAt: t0.UnixMilli()})
			e.observe(t, e.dev, t0.UnixMilli()+1000, counters("", 1000, 1000))

			e.l.Observe(e.dev, t0.UnixMilli()+2000, counters("", 1600, 1300)) // A
			e.clk.Advance(time.Hour)
			now := e.clk.Now().UnixMilli()
			if err := e.l.Reset(ctx, e.dev); err != nil {
				t.Fatal(err)
			}
			e.l.Observe(e.dev, now+1000, counters("", 1800, 1400)) // B
			if err := e.l.flush(ctx); err != nil {
				t.Fatal(err)
			}
			rows := e.rows(t)
			if len(rows) != 2 || rows[0].CycleStart != now {
				t.Fatalf("rows = %+v", rows)
			}
			if cur := rows[0]; cur.RX != 200 || cur.TX != 100 {
				t.Errorf("new cycle = %d/%d, want 200/100 (B - A)", cur.RX, cur.TX)
			}
			if old := rows[1]; old.RX != 600 || old.TX != 300 {
				t.Errorf("old cycle = %d/%d, want 600/300 (A - baseline)", old.RX, old.TX)
			}
		})
	}
}

// A queued report is recorded before Calibrate, so its bytes are inside the
// provider's figure instead of being added on top of it afterwards.
func TestReportQueuedBeforeCalibrateIsNotAddedOnTop(t *testing.T) {
	ctx := context.Background()
	e := newLedgerEnv(t)
	e.setPlan(t, store.TrafficPlan{CycleKind: "manual", AnchorAt: t0.UnixMilli()})
	e.observe(t, e.dev, t0.UnixMilli()+1000, counters("", 1000, 1000))
	e.l.Observe(e.dev, t0.UnixMilli()+2000, counters("", 1600, 1300))
	if err := e.l.Calibrate(ctx, e.dev, 5000); err != nil {
		t.Fatal(err)
	}
	if err := e.l.flush(ctx); err != nil {
		t.Fatal(err)
	}
	if s := e.status(t); s.Used != 5000 {
		t.Fatalf("used after calibrating to 5000 = %d", s.Used)
	}
}

// A failed plan change puts the report it took from the queue back.
func TestFailedResetKeepsTheQueuedReport(t *testing.T) {
	ctx := context.Background()
	e := newLedgerEnv(t)
	e.setPlan(t, store.TrafficPlan{CycleKind: "monthly", AnchorAt: t0.UnixMilli()})
	e.observe(t, e.dev, t0.UnixMilli()+1000, counters("", 1000, 1000))
	e.l.Observe(e.dev, t0.UnixMilli()+2000, counters("", 1600, 1300))
	if err := e.l.Reset(ctx, e.dev); !errors.Is(err, ErrNotResettable) {
		t.Fatalf("err = %v, want ErrNotResettable", err)
	}
	if err := e.l.flush(ctx); err != nil {
		t.Fatal(err)
	}
	if rows := e.rows(t); len(rows) != 1 || rows[0].RX != 600 || rows[0].TX != 300 {
		t.Fatalf("rows = %+v, want the queued report recorded (600/300)", rows)
	}
}

// SetPlan resolves anchor_at in its own transaction, against the plan it
// re-reads there: 0 keeps the stored anchor when the cycle kind stays the
// same and is the current time otherwise; a negative or future anchor is refused.
func TestSetPlanResolvesTheAnchor(t *testing.T) {
	ctx := context.Background()
	e := newLedgerEnv(t)
	plan := func(kind string, anchor int64) store.TrafficPlan {
		return store.TrafficPlan{DeviceID: e.dev, CycleKind: kind, CycleDay: 1, CycleDays: 30, AnchorAt: anchor,
			TZ: "UTC", Direction: "both", UpdatedAt: e.clk.Now().UnixMilli()}
	}
	anchor := func() int64 { return e.status(t).Plan.AnchorAt }

	created := e.clk.Now().UnixMilli()
	if err := e.l.SetPlan(ctx, plan("manual", 0)); err != nil || anchor() != created {
		t.Fatalf("new plan: err %v, anchor %d, want %d", err, anchor(), created)
	}
	e.clk.Advance(time.Hour)
	if err := e.l.SetPlan(ctx, plan("manual", 0)); err != nil || anchor() != created {
		t.Fatalf("same kind: err %v, anchor %d, want %d", err, anchor(), created)
	}
	now := e.clk.Now().UnixMilli()
	if err := e.l.SetPlan(ctx, plan("days", 0)); err != nil || anchor() != now {
		t.Fatalf("new kind: err %v, anchor %d, want %d", err, anchor(), now)
	}
	for _, bad := range []int64{-1, now + 1} {
		if err := e.l.SetPlan(ctx, plan("days", bad)); !errors.Is(err, ErrInvalidAnchor) {
			t.Errorf("anchor %d: err = %v, want ErrInvalidAnchor", bad, err)
		}
	}
	if anchor() != now {
		t.Fatalf("a refused plan changed the anchor to %d", anchor())
	}
}
