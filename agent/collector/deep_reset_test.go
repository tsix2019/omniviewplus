package collector

import (
	"context"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/internal/clock"
)

// SetDeepOptions starts every refresher over: a run recorded on one clock
// (a test's fake clock, diagnose) must not hold back the next refresh on
// another one, whichever order the callers run in.
func TestRefresherStartsOverAfterSetDeepOptions(t *testing.T) {
	t.Cleanup(func() { SetDeepOptions(DeepOptions{}) })
	runs := 0
	fn := func(context.Context) { runs++ }
	r := &refresher{interval: 6 * time.Hour}

	late := clock.NewFake(time.UnixMilli(1_900_000_000_000)) // a fake clock far ahead of the next one
	r.kick(late, true, fn)
	r.kick(late, true, fn)
	if runs != 1 {
		t.Fatalf("runs = %d after two kicks within the interval, want 1", runs)
	}

	SetDeepOptions(DeepOptions{})
	early := clock.NewFake(time.UnixMilli(1_700_000_000_000))
	r.kick(early, true, fn)
	if runs != 2 {
		t.Fatalf("runs = %d: the first kick after SetDeepOptions must run", runs)
	}
	r.kick(early, true, fn)
	if runs != 2 {
		t.Fatalf("runs = %d: the interval applies again after the fresh start", runs)
	}
}
