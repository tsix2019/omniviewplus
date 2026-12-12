//go:build linux

package wanping

import (
	"context"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/tsix2019/omniviewplus/internal/clock"
)

// errorLogEvery limits the warning for a job whose socket cannot be opened.
const errorLogEvery = 10 * time.Minute

// Prober pings its jobs once per Interval and keeps the latest result of each.
type Prober struct {
	p   Pinger
	clk clock.Clock
	log *slog.Logger

	round sync.Mutex // one round at a time

	mu      sync.Mutex
	jobs    []Job
	results map[Job]Result
	logged  map[Job]time.Time
	wake    chan struct{}
}

func NewProber(p Pinger, clk clock.Clock, log *slog.Logger) *Prober {
	if clk == nil {
		clk = clock.Real()
	}
	if log == nil {
		log = slog.Default()
	}
	return &Prober{
		p:       p,
		clk:     clk,
		log:     log,
		results: map[Job]Result{},
		logged:  map[Job]time.Time{},
		wake:    make(chan struct{}, 1),
	}
}

// SetJobs replaces the job list. Results of removed jobs are dropped. A
// changed, non-empty list starts a round at once when Run is active.
func (pr *Prober) SetJobs(jobs []Job) {
	pr.mu.Lock()
	changed := !slices.Equal(pr.jobs, jobs)
	if changed {
		pr.jobs = slices.Clone(jobs)
		for j := range pr.results {
			if !slices.Contains(pr.jobs, j) {
				delete(pr.results, j)
			}
		}
		for j := range pr.logged {
			if !slices.Contains(pr.jobs, j) {
				delete(pr.logged, j)
			}
		}
	}
	pr.mu.Unlock()
	if changed && len(jobs) > 0 {
		select {
		case pr.wake <- struct{}{}:
		default:
		}
	}
}

// Results returns, in job order, the results that are at most MaxAge old.
func (pr *Prober) Results(now time.Time) []Result {
	pr.mu.Lock()
	defer pr.mu.Unlock()
	var out []Result
	for _, j := range pr.jobs {
		if r, ok := pr.results[j]; ok && now.Sub(r.At) <= MaxAge {
			out = append(out, r)
		}
	}
	return out
}

// RoundNow pings every job once, at most maxParallel at a time.
func (pr *Prober) RoundNow(ctx context.Context) {
	pr.round.Lock()
	defer pr.round.Unlock()
	pr.mu.Lock()
	jobs := slices.Clone(pr.jobs)
	pr.mu.Unlock()

	sem := make(chan struct{}, maxParallel)
	var wg sync.WaitGroup
	for _, j := range jobs {
		if ctx.Err() != nil {
			break // stopping: start no more pings
		}
		wg.Add(1)
		sem <- struct{}{}
		go func(j Job) {
			defer wg.Done()
			defer func() { <-sem }()
			pctx, cancel := context.WithTimeout(ctx, Count*PerPacket+time.Second)
			received, avg, err := pr.p.Ping(pctx, j.Device, j.Target, Count, PerPacket)
			cancel()
			if ctx.Err() != nil {
				// The echo loop stops early when ctx ends and returns the
				// replies so far: the requests never sent are not loss.
				return
			}
			now := pr.clk.Now()

			pr.mu.Lock()
			defer pr.mu.Unlock()
			if err != nil {
				delete(pr.results, j)
				if last, ok := pr.logged[j]; !ok || now.Sub(last) >= errorLogEvery {
					pr.logged[j] = now
					pr.log.Warn("wan ping failed", "interface", j.Iface, "device", j.Device, "target", j.Target.String(), "err", err)
				}
				return
			}
			if !slices.Contains(pr.jobs, j) {
				return // the job was removed while it ran
			}
			delete(pr.logged, j) // the next failure is logged at once
			pr.results[j] = Result{Job: j, Sent: Count, Received: received, Avg: avg, At: now}
		}(j)
	}
	wg.Wait()
}

// Run starts a round every Interval and whenever SetJobs changed the list.
func (pr *Prober) Run(ctx context.Context) {
	t := pr.clk.NewTicker(Interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-pr.wake:
			pr.RoundNow(ctx)
		case <-t.C():
			pr.RoundNow(ctx)
		}
	}
}
