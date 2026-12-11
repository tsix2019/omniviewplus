package traffic

import (
	"context"
	"runtime"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/store"
)

func TestDeriveInterval(t *testing.T) {
	cases := map[time.Duration]time.Duration{
		30 * time.Second:  30 * time.Second,
		5 * time.Second:   5 * time.Second,
		time.Minute:       time.Minute,
		300 * time.Second: time.Minute,
		0:                 time.Minute,
	}
	for in, want := range cases {
		if got := DeriveInterval(in); got != want {
			t.Errorf("DeriveInterval(%v) = %v, want %v", in, got, want)
		}
	}
}

func TestWriteDerived(t *testing.T) {
	ctx := context.Background()
	e := newLedgerEnv(t)
	devQuota, devExpiry, devBoth, devNone := e.dev, e.addDevice(t, 2), e.addDevice(t, 3), e.addDevice(t, 4)
	in10d := t0.Add(10 * 24 * time.Hour).UnixMilli()
	expired := t0.Add(-36 * time.Hour).UnixMilli()

	// Quotas are chosen so the percentages are exactly representable as float64.
	e.setPlan(t, store.TrafficPlan{DeviceID: devQuota, CycleKind: "manual", AnchorAt: t0.UnixMilli(), QuotaBytes: 1200})
	e.setPlan(t, store.TrafficPlan{DeviceID: devExpiry, CycleKind: "manual", AnchorAt: t0.UnixMilli(), ExpiresAt: &expired})
	e.setPlan(t, store.TrafficPlan{DeviceID: devBoth, CycleKind: "manual", AnchorAt: t0.UnixMilli(), QuotaBytes: 200, ExpiresAt: &in10d, Direction: "rx"})
	e.setPlan(t, store.TrafficPlan{DeviceID: devNone, CycleKind: "manual", AnchorAt: t0.UnixMilli()})

	for _, dev := range []int64{devQuota, devExpiry, devBoth, devNone} {
		e.observe(t, dev, t0.UnixMilli()+1000, counters("", 0, 0))
		e.observe(t, dev, t0.UnixMilli()+2000, counters("", 250, 50))
	}

	e.clk.Advance(time.Minute)
	if err := e.l.WriteDerived(ctx); err != nil {
		t.Fatal(err)
	}
	if err := e.st.Flush(ctx); err != nil {
		t.Fatal(err)
	}

	now := e.clk.Now().UnixMilli()
	daysLeft := func(expiresMS int64) float64 { return float64(expiresMS-now) / 86400000 }
	type want struct {
		used, pct, days *float64
	}
	f := func(v float64) *float64 { return &v }
	cases := map[int64]want{
		devQuota:  {used: f(300), pct: f(25)},
		devExpiry: {used: f(300), days: f(daysLeft(expired))},
		devBoth:   {used: f(250), pct: f(125), days: f(daysLeft(in10d))},
		devNone:   {},
	}
	check := func(dev int64, metric string, want *float64) {
		t.Helper()
		got, ok := e.st.LatestValue(dev, metric, "")
		if want == nil {
			if ok {
				t.Errorf("device %d: %s = %v, want no series", dev, metric, got.Value)
			}
			return
		}
		if !ok || got.Value != *want || got.TS != now {
			t.Errorf("device %d: %s = (%v, ts %d, ok %v), want (%v, ts %d)", dev, metric, got.Value, got.TS, ok, *want, now)
		}
	}
	for dev, w := range cases {
		check(dev, "traffic.used", w.used)
		check(dev, "traffic.quota_pct", w.pct)
		check(dev, "traffic.days_left", w.days)
	}
	if v, _ := e.st.LatestValue(devExpiry, "traffic.days_left", ""); v.Value >= 0 {
		t.Errorf("expired plan: days_left = %v, want negative", v.Value)
	}
}

func TestWriteDerivedSeesPlansCreatedElsewhere(t *testing.T) {
	ctx := context.Background()
	e := newLedgerEnv(t)
	// Another ledger instance (same database) creates the plan; e.l has an empty cache.
	other, err := NewLedger(ctx, e.st, e.clk)
	if err != nil {
		t.Fatal(err)
	}
	if err := other.SetPlan(ctx, store.TrafficPlan{DeviceID: e.dev, CycleKind: "manual", CycleDay: 1, CycleDays: 30,
		AnchorAt: t0.UnixMilli(), TZ: "UTC", Direction: "both", QuotaBytes: 100}); err != nil {
		t.Fatal(err)
	}
	if err := e.l.WriteDerived(ctx); err != nil {
		t.Fatal(err)
	}
	if err := e.st.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	if _, ok := e.st.LatestValue(e.dev, "traffic.quota_pct", ""); !ok {
		t.Fatal("WriteDerived did not reload plans from the database")
	}
}

func TestRunWritesOnTick(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	e := newLedgerEnv(t)
	e.setPlan(t, store.TrafficPlan{CycleKind: "manual", AnchorAt: t0.UnixMilli(), QuotaBytes: 1000})

	done := make(chan struct{})
	go func() {
		e.l.Run(ctx, time.Minute)
		close(done)
	}()

	// Poll with a deadline: advance the fake clock until the loop goroutine has
	// created its ticker and handled a tick. This is not a fixed sleep.
	deadline := time.Now().Add(5 * time.Second)
	for {
		e.clk.Advance(time.Minute)
		if err := e.st.Flush(ctx); err != nil {
			t.Fatal(err)
		}
		if _, ok := e.st.LatestValue(e.dev, "traffic.used", ""); ok {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("Run did not write derived metrics within 5s")
		}
		runtime.Gosched() // let the loop goroutine run; no fixed sleep
	}

	cancel()
	<-done // Run returns when the context is cancelled
}
