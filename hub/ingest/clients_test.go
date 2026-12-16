package ingest

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/clock"
	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
)

// A router's clients snapshot goes through the sink into the real store
// (migration 8 accepts the kind). Afterwards only the dedicated reader
// returns it; the generic GetSnapshot, which the sink itself uses for the
// stored time, denies it, so the sink falls back to its clock.
func TestSnapshotSinkStoresClientsSnapshot(t *testing.T) {
	ctx := context.Background()
	clk := clock.NewFake(time.UnixMilli(1790000000000))
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "ovp.db"), clk)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	id, err := st.CreateDevice(ctx, "router", "", "hash-router", "")
	if err != nil {
		t.Fatal(err)
	}
	var calls []p2SnapCall
	sink := &snapshotSink{
		st: st, clk: clk, rate: newRateWindow(6, time.Minute),
		on: func(d int64, k string, at int64) { calls = append(calls, p2SnapCall{d, k, at}) },
	}
	doc := `{"clients":[{"mac":"a4:83:e7:12:34:56","ip":"192.168.1.23","hostname":"alice-iphone"}],"total":1}`
	if !sink.handle(ctx, nil, id, &ovpv1.Snapshot{Kind: "clients", Json: []byte(doc)}) {
		t.Fatal("clients snapshot rejected")
	}
	js, _, err := st.ClientSnapshot(ctx, id)
	if err != nil || !strings.Contains(string(js), "alice-iphone") {
		t.Fatalf("ClientSnapshot = %s, %v", js, err)
	}
	if _, _, err := st.GetSnapshot(ctx, id, "clients"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("GetSnapshot(clients) err = %v, want ErrNotFound", err)
	}
	if len(calls) != 1 || calls[0] != (p2SnapCall{id, "clients", 1790000000000}) {
		t.Fatalf("callback = %+v", calls)
	}
}
