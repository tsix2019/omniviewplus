package alert_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/alert"
	"github.com/tsix2019/omniviewplus/hub/hubtest"
	"github.com/tsix2019/omniviewplus/hub/notify"
)

// p2Env is the shared route-test environment (hub/hubtest) plus what the
// black-box tests of this package need on top of it: a running alert engine
// with its routes, a context, a device helper and a bounded poll.
type p2Env struct {
	*hubtest.Env
	Ctx context.Context // cancelled at test cleanup, before the store closes

	t       *testing.T
	devices int
}

// newP2Env builds hubtest.New(t), registers the alert routes on env.Server and
// starts the engine. The engine's report interval stays at its default of
// 30 seconds, the same value hubtest gives the ingest hub.
func newP2Env(t *testing.T) *p2Env {
	t.Helper()
	h := hubtest.New(t)
	ctx, cancel := context.WithCancel(context.Background())

	disp := notify.NewDispatcher(h.Store, h.Secret, h.Clock)
	eng := alert.NewEngine(h.Store, h.Ingest, disp, h.Bus, h.Clock, "")
	// Routes may be registered on h.Server until the first request is sent.
	eng.RegisterRoutes(h.Server)

	done := make(chan struct{})
	go func() {
		defer close(done)
		eng.Run(ctx)
	}()
	// Registered after hubtest's own cleanups, so it runs before the store closes.
	t.Cleanup(func() {
		cancel()
		<-done
		disp.Close()
	})
	return &p2Env{Env: h, Ctx: ctx, t: t}
}

// CreateDevice inserts a device through the store and returns its id.
func (e *p2Env) CreateDevice(name string) int64 {
	e.t.Helper()
	e.devices++
	id, err := e.Store.CreateDevice(e.Ctx, name, "", fmt.Sprintf("p2-03-token-hash-%d", e.devices), "")
	if err != nil {
		e.t.Fatalf("create device %s: %v", name, err)
	}
	return id
}

// Eventually polls cond (every 2ms, up to 5s of real time) and fails the test
// if it never holds. Use it only to wait for a goroutine that is driven by the
// fake clock; it is a bounded poll, not a fixed sleep.
func (e *p2Env) Eventually(what string, cond func() bool) {
	e.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			e.t.Fatalf("condition not met within 5s: %s", what)
		}
		time.Sleep(2 * time.Millisecond)
	}
}
