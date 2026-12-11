package alert

import (
	"context"
	"database/sql"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/notify"
	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/hub/stream"
	"github.com/tsix2019/omniviewplus/internal/clock"
)

type sentMsg struct {
	IDs []int64
	Msg notify.Message
}

// fakeSender records what the engine hands to the dispatcher.
type fakeSender struct {
	mu   sync.Mutex
	sent []sentMsg
}

func (f *fakeSender) Send(ids []int64, m notify.Message) {
	f.mu.Lock()
	f.sent = append(f.sent, sentMsg{IDs: ids, Msg: m})
	f.mu.Unlock()
}

func (f *fakeSender) take() []sentMsg {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := f.sent
	f.sent = nil
	return out
}

// recv waits for a value; the timeout only turns a hang into a failure.
func recv[T any](t *testing.T, ch <-chan T) T {
	t.Helper()
	select {
	case v := <-ch:
		return v
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for value")
		panic("unreachable")
	}
}

type engEnv struct {
	t      *testing.T
	st     *store.Store
	clk    *clock.Fake
	bus    *stream.Bus
	eng    *Engine
	out    *fakeSender
	events <-chan stream.Event
}

func newEngEnv(t *testing.T) *engEnv {
	t.Helper()
	clk := clock.NewFake(time.UnixMilli(1_800_000_000_000))
	st, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "ovp.db"), clk)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	bus := stream.NewBus()
	events, cancel := bus.Subscribe([]string{stream.TopicAlerts})
	t.Cleanup(func() {
		cancel()
		_ = st.Close()
	})
	eng := NewEngine(st, nil, nil, bus, clk, "https://mon.example.com")
	out := &fakeSender{}
	eng.n = out
	return &engEnv{t: t, st: st, clk: clk, bus: bus, eng: eng, out: out, events: events}
}

func (e *engEnv) exec(query string, args ...any) {
	e.t.Helper()
	err := e.st.Write(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec(query, args...)
		return err
	})
	if err != nil {
		e.t.Fatalf("exec %q: %v", query, err)
	}
}

func (e *engEnv) device(name, group string) int64 {
	e.t.Helper()
	id, err := e.st.CreateDevice(context.Background(), name, group, "hash-"+name, "")
	if err != nil {
		e.t.Fatalf("create device: %v", err)
	}
	return id
}

func (e *engEnv) setLastSeen(id, ms int64) {
	e.t.Helper()
	e.exec(`UPDATE devices SET last_seen=? WHERE id=?`, ms, id)
}

// sample records a value stamped with the current fake time.
func (e *engEnv) sample(dev int64, metric, label string, v float64) {
	e.t.Helper()
	e.st.AppendSamples([]store.SamplePoint{{DeviceID: dev, Metric: metric, Label: label, TS: e.clk.Now().UnixMilli(), Value: v}})
	if err := e.st.Flush(context.Background()); err != nil {
		e.t.Fatalf("flush: %v", err)
	}
}

func (e *engEnv) rule(r store.AlertRule) int64 {
	e.t.Helper()
	if r.ScopeType == "" {
		r.ScopeType = "global"
	}
	if r.Op == "" {
		r.Op = ">"
	}
	if r.Severity == "" {
		r.Severity = "warning"
	}
	r.Enabled = true
	id, err := e.st.CreateAlertRule(context.Background(), &r)
	if err != nil {
		e.t.Fatalf("create rule: %v", err)
	}
	return id
}

func (e *engEnv) tick() {
	e.t.Helper()
	if err := e.eng.evalOnce(context.Background()); err != nil {
		e.t.Fatalf("evalOnce: %v", err)
	}
}

func (e *engEnv) firing() []store.Alert {
	e.t.Helper()
	a, err := e.st.ListFiringAlerts(context.Background())
	if err != nil {
		e.t.Fatal(err)
	}
	return a
}

func (e *engEnv) all() []store.Alert {
	e.t.Helper()
	a, _, err := e.st.ListAlerts(context.Background(), store.AlertFilter{State: "all", Limit: 200})
	if err != nil {
		e.t.Fatal(err)
	}
	return a
}

func (e *engEnv) nextEvent() stream.Event { return recv(e.t, e.events) }

// eventsOf lists the Event field of each sent message.
func eventsOf(sent []sentMsg) []string {
	out := make([]string, 0, len(sent))
	for _, s := range sent {
		out = append(out, s.Msg.Event)
	}
	return out
}
