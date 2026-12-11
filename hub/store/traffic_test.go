package store_test

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/clock"
)

func newTrafficStore(t *testing.T) (*store.Store, int64) {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "ovp.db"), clock.NewFake(time.Date(2027, 3, 1, 0, 0, 0, 0, time.UTC)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	dev, err := st.CreateDevice(ctx, "vps-1", "", "hash-1", "")
	if err != nil {
		t.Fatal(err)
	}
	return st, dev
}

func trafficF64(v float64) *float64 { return &v }
func trafficI64(v int64) *int64     { return &v }

func TestTrafficPlanRoundTrip(t *testing.T) {
	st, dev := newTrafficStore(t)
	ctx := context.Background()

	if _, err := st.GetTrafficPlan(ctx, dev); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("missing plan: err = %v, want ErrNotFound", err)
	}

	p := store.TrafficPlan{
		DeviceID: dev, Iface: "eth0", CycleKind: "monthly", CycleDay: 31, CycleDays: 30,
		AnchorAt: 1000, TZ: "Asia/Shanghai", QuotaBytes: 1 << 40, Direction: "max",
		ExpiresAt: trafficI64(9000), Price: "$5/mo", UpdatedAt: 2000,
	}
	if err := st.Write(ctx, func(tx *sql.Tx) error { return store.UpsertTrafficPlanTx(ctx, tx, &p) }); err != nil {
		t.Fatal(err)
	}
	got, err := st.GetTrafficPlan(ctx, dev)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(*got, p) {
		t.Fatalf("got %+v, want %+v", *got, p)
	}

	// Upsert overwrites every column, including clearing expires_at.
	p.Iface, p.CycleKind, p.ExpiresAt, p.QuotaBytes, p.UpdatedAt = "", "manual", nil, 0, 3000
	if err := st.Write(ctx, func(tx *sql.Tx) error { return store.UpsertTrafficPlanTx(ctx, tx, &p) }); err != nil {
		t.Fatal(err)
	}
	got, err = st.GetTrafficPlan(ctx, dev)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(*got, p) {
		t.Fatalf("after upsert got %+v, want %+v", *got, p)
	}

	list, err := st.ListTrafficPlans(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || !reflect.DeepEqual(list[0], p) {
		t.Fatalf("list = %+v", list)
	}

	err = st.Write(ctx, func(tx *sql.Tx) error {
		inTx, err := store.GetTrafficPlanTx(ctx, tx, dev)
		if err != nil {
			return err
		}
		if inTx == nil || inTx.CycleKind != "manual" {
			t.Errorf("GetTrafficPlanTx = %+v", inTx)
		}
		missing, err := store.GetTrafficPlanTx(ctx, tx, dev+100)
		if err != nil {
			return err
		}
		if missing != nil {
			t.Errorf("GetTrafficPlanTx(missing) = %+v, want nil", missing)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestTrafficUsageRoundTrip(t *testing.T) {
	st, dev := newTrafficStore(t)
	ctx := context.Background()

	if u, err := st.LatestTrafficUsage(ctx, dev); err != nil || u != nil {
		t.Fatalf("empty latest = (%+v, %v), want (nil, nil)", u, err)
	}

	rows := []store.TrafficUsage{
		{DeviceID: dev, CycleStart: 100, RX: 10, TX: 20, AdjRX: 1, AdjTX: -2, LastRXTotal: trafficF64(5), LastTXTotal: trafficF64(6)},
		{DeviceID: dev, CycleStart: 200, RX: 30, TX: 40},
		{DeviceID: dev, CycleStart: 300, RX: 50, TX: 60, LastRXTotal: trafficF64(7.5)},
	}
	err := st.Write(ctx, func(tx *sql.Tx) error {
		for i := range rows {
			if err := store.SaveTrafficUsageTx(ctx, tx, &rows[i]); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	latest, err := st.LatestTrafficUsage(ctx, dev)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(*latest, rows[2]) {
		t.Fatalf("latest = %+v, want %+v", *latest, rows[2])
	}

	all, err := st.ListTrafficUsage(ctx, dev, 0, 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 3 || all[0].CycleStart != 300 || all[1].CycleStart != 200 || !reflect.DeepEqual(all[2], rows[0]) {
		t.Fatalf("list all = %+v", all)
	}
	page, err := st.ListTrafficUsage(ctx, dev, 300, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(page) != 1 || page[0].CycleStart != 200 {
		t.Fatalf("page = %+v", page)
	}

	// Saving an existing (device, cycle_start) replaces the row.
	rows[2].RX = 99
	err = st.Write(ctx, func(tx *sql.Tx) error {
		if err := store.SaveTrafficUsageTx(ctx, tx, &rows[2]); err != nil {
			return err
		}
		inTx, err := store.LatestTrafficUsageTx(ctx, tx, dev)
		if err != nil {
			return err
		}
		if inTx == nil || inTx.RX != 99 {
			t.Errorf("LatestTrafficUsageTx = %+v", inTx)
		}
		return store.ClearTrafficBaselineTx(ctx, tx, dev)
	})
	if err != nil {
		t.Fatal(err)
	}
	all, err = st.ListTrafficUsage(ctx, dev, 0, 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 3 {
		t.Fatalf("replace created a new row: %d rows", len(all))
	}
	for _, u := range all {
		if u.LastRXTotal != nil || u.LastTXTotal != nil {
			t.Fatalf("baseline not cleared: %+v", u)
		}
	}
}

func TestDeleteTrafficPlanRemovesUsage(t *testing.T) {
	st, dev := newTrafficStore(t)
	ctx := context.Background()
	p := store.TrafficPlan{DeviceID: dev, CycleKind: "manual", CycleDay: 1, CycleDays: 30, AnchorAt: 1, TZ: "UTC", Direction: "both", UpdatedAt: 1}
	u := store.TrafficUsage{DeviceID: dev, CycleStart: 1, RX: 5}
	var first, second bool
	err := st.Write(ctx, func(tx *sql.Tx) error {
		if err := store.UpsertTrafficPlanTx(ctx, tx, &p); err != nil {
			return err
		}
		if err := store.SaveTrafficUsageTx(ctx, tx, &u); err != nil {
			return err
		}
		var err error
		if first, err = store.DeleteTrafficPlanTx(ctx, tx, dev); err != nil {
			return err
		}
		second, err = store.DeleteTrafficPlanTx(ctx, tx, dev)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if !first || second {
		t.Fatalf("delete results = (%v, %v), want (true, false)", first, second)
	}
	if u, err := st.LatestTrafficUsage(ctx, dev); err != nil || u != nil {
		t.Fatalf("usage survived plan deletion: (%+v, %v)", u, err)
	}
}
