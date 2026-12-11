package ingest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/internal/clock"
	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
	"github.com/tsix2019/omniviewplus/proto/validate"
)

type p2FakeSnapStore struct {
	clk  clock.Clock
	rows map[string][]byte
	at   map[string]int64
	fail bool
}

func newP2FakeSnapStore(clk clock.Clock) *p2FakeSnapStore {
	return &p2FakeSnapStore{clk: clk, rows: map[string][]byte{}, at: map[string]int64{}}
}

func (f *p2FakeSnapStore) SaveInventory(_ context.Context, deviceID int64, kind string, json []byte) error {
	if f.fail {
		return errors.New("disk full")
	}
	k := fmt.Sprintf("%d/%s", deviceID, kind)
	f.rows[k] = append([]byte(nil), json...)
	f.at[k] = f.clk.Now().UnixMilli()
	return nil
}

func (f *p2FakeSnapStore) GetSnapshot(_ context.Context, deviceID int64, kind string) ([]byte, int64, error) {
	k := fmt.Sprintf("%d/%s", deviceID, kind)
	if _, ok := f.rows[k]; !ok {
		return nil, 0, errors.New("not found")
	}
	return f.rows[k], f.at[k], nil
}

type p2SnapCall struct {
	device int64
	kind   string
	at     int64
}

func newP2Sink(t *testing.T) (*snapshotSink, *p2FakeSnapStore, *clock.Fake, *[]p2SnapCall) {
	t.Helper()
	clk := clock.NewFake(time.UnixMilli(1790000000000))
	st := newP2FakeSnapStore(clk)
	calls := &[]p2SnapCall{}
	sink := &snapshotSink{
		st: st, clk: clk, rate: newRateWindow(6, time.Minute),
		on: func(d int64, k string, at int64) { *calls = append(*calls, p2SnapCall{d, k, at}) },
	}
	return sink, st, clk, calls
}

func TestSnapshotSinkStoresAndNotifies(t *testing.T) {
	sink, st, _, calls := newP2Sink(t)
	ctx := context.Background()
	ok := sink.handle(ctx, nil, 7, &ovpv1.Snapshot{Kind: "containers", Json: []byte(`{"total":1}`)})
	if !ok {
		t.Fatal("valid snapshot rejected")
	}
	if string(st.rows["7/containers"]) != `{"total":1}` {
		t.Fatalf("stored = %s", st.rows["7/containers"])
	}
	want := p2SnapCall{7, "containers", 1790000000000}
	if len(*calls) != 1 || (*calls)[0] != want {
		t.Fatalf("callback = %v, want %v", *calls, want)
	}
}

func TestSnapshotSinkRejectsInvalid(t *testing.T) {
	sink, st, _, calls := newP2Sink(t)
	ctx := context.Background()
	bad := []*ovpv1.Snapshot{
		nil,
		{Kind: "hardware", Json: []byte(`{}`)}, // not a snapshot kind
		{Kind: "containers", Json: []byte(`[1]`)},
		{Kind: "containers", Json: []byte(`{"a":`)},
		{Kind: "containers", Json: nil},
	}
	for i, s := range bad {
		if sink.handle(ctx, nil, 7, s) {
			t.Errorf("case %d accepted", i)
		}
	}
	if len(st.rows) != 0 || len(*calls) != 0 {
		t.Fatal("invalid snapshots must not be stored or announced")
	}
}

func TestSnapshotSinkRateLimit(t *testing.T) {
	sink, _, clk, calls := newP2Sink(t)
	ctx := context.Background()
	snap := func(kind string) *ovpv1.Snapshot { return &ovpv1.Snapshot{Kind: kind, Json: []byte(`{}`)} }
	for i := 0; i < 6; i++ {
		if !sink.handle(ctx, nil, 7, snap("smart")) {
			t.Fatalf("frame %d rejected", i)
		}
	}
	if sink.handle(ctx, nil, 7, snap("smart")) {
		t.Fatal("7th frame within a minute accepted")
	}
	if !sink.handle(ctx, nil, 7, snap("pools")) {
		t.Fatal("the limit is per kind")
	}
	if !sink.handle(ctx, nil, 8, snap("smart")) {
		t.Fatal("the limit is per device")
	}
	clk.Advance(time.Minute)
	if !sink.handle(ctx, nil, 7, snap("smart")) {
		t.Fatal("frame in the next minute rejected")
	}
	if len(*calls) != 9 {
		t.Fatalf("callbacks = %d, want 9", len(*calls))
	}
}

func TestSnapshotSinkStoreFailure(t *testing.T) {
	sink, st, _, calls := newP2Sink(t)
	st.fail = true
	if sink.handle(context.Background(), nil, 7, &ovpv1.Snapshot{Kind: "smart", Json: []byte(`{}`)}) {
		t.Fatal("a failed write must report false")
	}
	if len(*calls) != 0 {
		t.Fatal("callback fired although nothing was stored")
	}
	sink.on = nil
	st.fail = false
	if !sink.handle(context.Background(), nil, 7, &ovpv1.Snapshot{Kind: "smart", Json: []byte(`{}`)}) {
		t.Fatal("a nil callback must be tolerated")
	}
}

// Size and kind are checked before the rate limit, so oversized frames do
// not use up the budget, and the limit is checked before the JSON is parsed
// (watch A16-2).
func TestSnapshotSinkCheapChecksComeFirst(t *testing.T) {
	sink, _, _, calls := newP2Sink(t)
	ctx := context.Background()
	huge := append([]byte(`{"a":"`), make([]byte, validate.MaxSnapshotBytes)...)
	for i := 0; i < 10; i++ {
		if sink.handle(ctx, nil, 7, &ovpv1.Snapshot{Kind: "smart", Json: huge}) {
			t.Fatal("oversized snapshot accepted")
		}
		if sink.handle(ctx, nil, 7, &ovpv1.Snapshot{Kind: "bogus", Json: []byte(`{}`)}) {
			t.Fatal("unknown kind accepted")
		}
	}
	for i := 0; i < snapshotsPerMinute; i++ {
		if !sink.handle(ctx, nil, 7, &ovpv1.Snapshot{Kind: "smart", Json: []byte(`{}`)}) {
			t.Fatalf("valid frame %d rejected after rejected oversized ones", i)
		}
	}
	if len(*calls) != snapshotsPerMinute {
		t.Fatalf("callbacks = %d", len(*calls))
	}
}

// Agent-supplied strings lose control and bidi characters before they are
// stored (decision D2); the result stays valid JSON with keys in order.
func TestSnapshotSinkCleansStrings(t *testing.T) {
	sink, st, _, _ := newP2Sink(t)
	in := "{\"containers\":[{\"name\":\"web\u202e1\",\"image\":\"ng\\u0007inx\",\"cpu\":1.50}],\"k\\u2066ey\":true,\"z\":null}"
	if !sink.handle(context.Background(), nil, 7, &ovpv1.Snapshot{Kind: "containers", Json: []byte(in)}) {
		t.Fatal("snapshot rejected")
	}
	got := string(st.rows["7/containers"])
	want := `{"containers":[{"name":"web1","image":"nginx","cpu":1.50}],"key":true,"z":null}`
	if got != want {
		t.Fatalf("stored %s\nwant   %s", got, want)
	}
}

func TestCleanSnapshotJSON(t *testing.T) {
	cases := []struct{ in, want string }{
		// Clean documents are returned byte for byte, whitespace included.
		{"{ \"a\" : [1, 2.0e3, -0.5], \"b\": {\"c\": \"x\\\"y\\\\z\"} }", "{ \"a\" : [1, 2.0e3, -0.5], \"b\": {\"c\": \"x\\\"y\\\\z\"} }"},
		{`{}`, `{}`},
		{"{\"\u202aa\":\"b\u2069\"}", `{"a":"b"}`},
		{"{\"t\":\"line1\\nline2\\ttab\"}", `{"t":"line1 line2 tab"}`},
		{"{\"q\":\"say \\\"hi\\\" \u202e\",\"n\":[[],{},[{}]]}", `{"q":"say \"hi\" ","n":[[],{},[{}]]}`},
		{"{\"bad\":\"a\xffb\"}", "{\"bad\":\"a\ufffdb\"}"},
		{"{\"html\":\"<b>&amp;</b>\u202e\"}", `{"html":"<b>&amp;</b>"}`},
	}
	for _, c := range cases {
		got, err := cleanSnapshotJSON([]byte(c.in))
		if err != nil {
			t.Errorf("%q: %v", c.in, err)
			continue
		}
		if string(got) != c.want {
			t.Errorf("clean(%q) = %q, want %q", c.in, got, c.want)
		}
		if !json.Valid(got) {
			t.Errorf("clean(%q) is not valid JSON: %q", c.in, got)
		}
	}
}

// blockingSnapStore never finishes a write until its context is done, as
// when a VACUUM INTO backup holds the store's writer.
type blockingSnapStore struct{ calls chan struct{} }

func (b *blockingSnapStore) SaveInventory(ctx context.Context, _ int64, _ string, _ []byte) error {
	b.calls <- struct{}{}
	<-ctx.Done()
	return ctx.Err()
}

func (b *blockingSnapStore) GetSnapshot(context.Context, int64, string) ([]byte, int64, error) {
	return nil, 0, errors.New("not found")
}

// The sink runs on the agent's read loop, so a stuck store must not hold it
// longer than the write timeout (watch A16-1).
func TestSnapshotSinkWriteIsBounded(t *testing.T) {
	clk := clock.NewFake(time.UnixMilli(1790000000000))
	st := &blockingSnapStore{calls: make(chan struct{}, 1)}
	fired := false
	sink := &snapshotSink{
		st: st, clk: clk, rate: newRateWindow(6, time.Minute), timeout: 20 * time.Millisecond,
		on: func(int64, string, int64) { fired = true },
	}
	done := make(chan bool, 1)
	go func() {
		done <- sink.handle(context.Background(), nil, 7, &ovpv1.Snapshot{Kind: "smart", Json: []byte(`{}`)})
	}()
	<-st.calls
	select {
	case ok := <-done:
		if ok {
			t.Fatal("a timed-out write reported success")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("handle blocked on a stuck store")
	}
	if fired {
		t.Fatal("callback fired for a write that timed out")
	}
}

// lateSnapStore finishes a write only after release is closed, whatever its
// context says, as a write that was already committing does.
type lateSnapStore struct {
	started, release, read chan struct{}
}

func (l *lateSnapStore) SaveInventory(context.Context, int64, string, []byte) error {
	close(l.started)
	<-l.release
	return nil
}

func (l *lateSnapStore) GetSnapshot(context.Context, int64, string) ([]byte, int64, error) {
	defer close(l.read)
	return []byte(`{}`), 1, nil
}

// A write that completes after the wait ended must not touch the caller's
// variables (run with -race).
func TestSnapshotSinkTimedOutWriteFinishingLate(t *testing.T) {
	clk := clock.NewFake(time.UnixMilli(1790000000000))
	st := &lateSnapStore{started: make(chan struct{}), release: make(chan struct{}), read: make(chan struct{})}
	calls := 0
	sink := &snapshotSink{
		st: st, clk: clk, rate: newRateWindow(6, time.Minute), timeout: 20 * time.Millisecond,
		on: func(int64, string, int64) { calls++ },
	}
	if sink.handle(context.Background(), nil, 7, &ovpv1.Snapshot{Kind: "smart", Json: []byte(`{}`)}) {
		t.Fatal("a timed-out write reported success")
	}
	<-st.started
	close(st.release)
	<-st.read
	if calls != 0 {
		t.Fatal("callback fired for a write that timed out")
	}
}

// While a timed-out write of the session is still pending, the next frame
// is dropped at once instead of waiting another timeout (review fix 2).
func TestSnapshotSinkDropsWhileWritePending(t *testing.T) {
	clk := clock.NewFake(time.UnixMilli(1790000000000))
	st := &lateSnapStore{started: make(chan struct{}), release: make(chan struct{}), read: make(chan struct{})}
	sink := &snapshotSink{st: st, clk: clk, rate: newRateWindow(6, time.Minute), timeout: 20 * time.Millisecond}
	gate := &writeGate{}
	ctx := context.Background()
	if sink.handle(ctx, gate, 7, &ovpv1.Snapshot{Kind: "smart", Json: []byte(`{}`)}) {
		t.Fatal("a timed-out write reported success")
	}
	<-st.started
	// Were this frame to wait for the store, the test would hang here.
	sink.timeout = time.Hour
	if sink.handle(ctx, gate, 7, &ovpv1.Snapshot{Kind: "pools", Json: []byte(`{}`)}) {
		t.Fatal("frame accepted while the earlier write is pending")
	}
	// Another session (another gate) is not affected by this one.
	other := &blockingSnapStore{calls: make(chan struct{}, 1)}
	sink2 := &snapshotSink{st: other, clk: clk, rate: newRateWindow(6, time.Minute), timeout: 20 * time.Millisecond}
	if sink2.handle(ctx, &writeGate{}, 8, &ovpv1.Snapshot{Kind: "smart", Json: []byte(`{}`)}) {
		t.Fatal("blocked store reported success")
	}
	if len(other.calls) != 1 {
		t.Fatal("a fresh gate must let the write through")
	}

	close(st.release)
	p2Eventually(t, func() bool { return !gate.busy.Load() })
	sink.st = newP2FakeSnapStore(clk)
	if !sink.handle(ctx, gate, 7, &ovpv1.Snapshot{Kind: "services", Json: []byte(`{}`)}) {
		t.Fatal("frame rejected after the pending write returned")
	}
}
