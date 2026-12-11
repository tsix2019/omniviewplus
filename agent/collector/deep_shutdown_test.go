package collector

import (
	"context"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/internal/clock"
)

// The agent's shutdown context (DeepOptions.Context) cancels a background
// refresh in flight and keeps new ones from starting.
func TestRefresherStopsOnShutdownContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	SetDeepOptions(DeepOptions{Context: ctx})
	t.Cleanup(func() { SetDeepOptions(DeepOptions{}) })

	clk := clock.NewFake(time.UnixMilli(1790000000000))
	r := &refresher{}
	started, stopped := make(chan struct{}), make(chan struct{})
	r.kick(clk, false, func(ctx context.Context) {
		close(started)
		<-ctx.Done()
		close(stopped)
	})
	<-started
	cancel()
	select {
	case <-stopped:
	case <-time.After(5 * time.Second):
		t.Fatal("background refresh still running 5s after shutdown")
	}

	ran := false
	for _, inline := range []bool{true, false} {
		r.kick(clk, inline, func(context.Context) { ran = true })
	}
	if ran {
		t.Fatal("a refresh started after shutdown")
	}
}
