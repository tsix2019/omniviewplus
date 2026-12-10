package collector

import (
	"context"
	"fmt"
	"log/slog"
	"sort"
	"time"

	"github.com/tsix2019/omniviewplus/internal/clock"
)

// Runner calls a set of collectors and isolates their failures.
type Runner struct {
	cols    []Collector
	clk     clock.Clock
	log     *slog.Logger
	last    time.Time
	lastLog map[string]time.Time
	buf     []Sample
}

// NewRunner returns a Runner over cols.
func NewRunner(cols []Collector, clk clock.Clock, log *slog.Logger) *Runner {
	return &Runner{cols: cols, clk: clk, log: log, lastLog: map[string]time.Time{}}
}

// Collect runs every collector once. A collector that fails or panics does
// not affect the others. The returned slice is reused by the next call.
func (r *Runner) Collect(ctx context.Context) []Sample {
	now := r.clk.Now()
	var elapsed time.Duration
	if !r.last.IsZero() {
		elapsed = now.Sub(r.last)
	}
	r.last = now

	out := r.buf[:0]
	for _, c := range r.cols {
		res, err := safeCollect(ctx, c, elapsed, out)
		if res != nil {
			out = res
		}
		if err != nil {
			r.logFailure(c.Name(), now, err)
		}
	}
	r.buf = out
	return out
}

func safeCollect(ctx context.Context, c Collector, elapsed time.Duration, out []Sample) (res []Sample, err error) {
	defer func() {
		if p := recover(); p != nil {
			res, err = nil, fmt.Errorf("panic: %v", p)
		}
	}()
	return c.Collect(ctx, elapsed, out)
}

// logFailure logs at most one line per collector per minute.
func (r *Runner) logFailure(name string, now time.Time, err error) {
	if last, ok := r.lastLog[name]; ok && now.Sub(last) < time.Minute {
		return
	}
	r.lastLog[name] = now
	r.log.Warn("collector failed", "collector", name, "err", err)
}

// Unsupported returns the sorted union of the collectors' unsupported metrics.
func (r *Runner) Unsupported() []string {
	seen := map[string]bool{}
	out := []string{}
	for _, c := range r.cols {
		for _, m := range c.Unsupported() {
			if !seen[m] {
				seen[m] = true
				out = append(out, m)
			}
		}
	}
	sort.Strings(out)
	return out
}
