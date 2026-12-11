package probe

import (
	"context"
	"crypto/x509"
	"log/slog"
	"sync"
	"time"

	"github.com/tsix2019/omniviewplus/internal/clock"
	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
	"github.com/tsix2019/omniviewplus/proto/validate"
)

// MaxConcurrent is the number of probes that may run at the same time.
const MaxConcurrent = 16

const (
	minInterval = 10 * time.Second
	maxInterval = time.Hour
)

// Scheduler runs each probe on its own cadence and buffers the results until
// the transport drains them into the next Report.
//
// Ownership: the entries map and every *entry are touched only by the Run
// goroutine. Worker goroutines (exec) communicate with it through doneC and
// with Drain through the mutex-guarded results buffer. Run does not return
// until every worker it started has returned.
type Scheduler struct {
	allow Allowlist
	clk   clock.Clock
	log   *slog.Logger
	run   func(ctx context.Context, spec *ovpv1.ProbeSpec, allow Allowlist) Result

	specsC chan []*ovpv1.ProbeSpec // capacity 1, latest wins
	doneC  chan *entry
	syncC  chan chan int // test barrier; replies with the number of runs launched
	sem    chan struct{}
	wg     sync.WaitGroup // workers started by Run

	mu      sync.Mutex
	results []*ovpv1.ProbeResult

	onResult func() // test hook, called after a run has been fully accounted for
}

// entry is owned by the Run goroutine.
type entry struct {
	spec    *ovpv1.ProbeSpec
	next    time.Time
	running bool
}

// NewScheduler returns a scheduler that checks targets against allow.
func NewScheduler(allow Allowlist, clk clock.Clock, log *slog.Logger) *Scheduler {
	return &Scheduler{
		allow:  allow,
		clk:    clk,
		log:    log,
		run:    Run,
		specsC: make(chan []*ovpv1.ProbeSpec, 1),
		doneC:  make(chan *entry),
		syncC:  make(chan chan int),
		sem:    make(chan struct{}, MaxConcurrent),
	}
}

// UseRootCAs makes HTTPS probes verify certificates against pool instead of
// the system roots. The agent passes the system roots plus OVP_CA_FILE, so
// internal services signed by the hub's private CA can be probed. Call it
// before Run.
func (s *Scheduler) UseRootCAs(pool *x509.CertPool) {
	r := *std
	r.roots = pool
	s.run = r.run
}

// SetSpecs replaces the full set of probes. It is safe to call from any
// goroutine and never blocks; a set that was not yet applied is superseded.
func (s *Scheduler) SetSpecs(specs []*ovpv1.ProbeSpec) {
	cp := append([]*ovpv1.ProbeSpec(nil), specs...)
	for {
		select {
		case s.specsC <- cp:
			return
		default:
		}
		select {
		case <-s.specsC: // drop the stale, not yet applied set
		default:
		}
	}
}

// Drain returns the results recorded since the previous call.
func (s *Scheduler) Drain() []*ovpv1.ProbeResult {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := s.results
	s.results = nil
	return out
}

func (s *Scheduler) record(r *ovpv1.ProbeResult) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.results = append(s.results, r)
	if over := len(s.results) - validate.MaxProbeResults; over > 0 {
		s.results = append(s.results[:0], s.results[over:]...)
	}
}

func interval(spec *ovpv1.ProbeSpec) time.Duration {
	d := time.Duration(spec.GetIntervalSec()) * time.Second
	if d < minInterval {
		return minInterval
	}
	if d > maxInterval {
		return maxInterval
	}
	return d
}

// Run schedules probes until ctx is done, then waits for in-flight probes to
// return (they are given ctx, so they stop promptly).
func (s *Scheduler) Run(ctx context.Context) {
	defer s.wg.Wait()
	entries := map[int64]*entry{}
	launched := 0
	var ack chan int
	for {
		now := s.clk.Now()
		select {
		case specs := <-s.specsC:
			entries = s.merge(entries, specs, now)
		default:
		}

		wait := time.Hour
		for id, e := range entries {
			if !now.Before(e.next) {
				e.next = now.Add(interval(e.spec))
				if !e.running { // a run still in flight means this round is skipped
					e.running = true
					launched++
					s.wg.Add(1)
					go s.exec(ctx, id, e, e.spec)
				}
			}
			if d := e.next.Sub(now); d < wait {
				wait = d
			}
		}

		timer := s.clk.After(wait)
		if ack != nil {
			ack <- launched
			ack = nil
		}
		select {
		case <-ctx.Done():
			return
		case specs := <-s.specsC:
			entries = s.merge(entries, specs, s.clk.Now())
		case e := <-s.doneC:
			e.running = false
		case ack = <-s.syncC:
		case <-timer:
		}
	}
}

// merge builds the new entry set. Probes that already exist keep their
// cadence; new probes are due immediately.
func (s *Scheduler) merge(old map[int64]*entry, specs []*ovpv1.ProbeSpec, now time.Time) map[int64]*entry {
	out := make(map[int64]*entry, len(specs))
	for _, sp := range specs {
		if sp == nil {
			continue
		}
		switch sp.GetKind() {
		case KindHTTP, KindTCP, KindProcess:
		default:
			s.log.Warn("ignoring probe of unsupported kind", "id", sp.GetId(), "kind", sp.GetKind())
			continue
		}
		if err := validate.ProbeSpec(sp); err != nil {
			s.log.Warn("ignoring invalid probe", "id", sp.GetId(), "err", err)
			continue
		}
		if e, ok := old[sp.GetId()]; ok {
			e.spec = sp
			out[sp.GetId()] = e
		} else {
			out[sp.GetId()] = &entry{spec: sp, next: now}
		}
	}
	return out
}

// exec runs one probe. e is only handed back to the Run goroutine (never
// read or written here); spec is a snapshot taken by the Run goroutine.
func (s *Scheduler) exec(ctx context.Context, id int64, e *entry, spec *ovpv1.ProbeSpec) {
	defer s.wg.Done()
	select {
	case s.sem <- struct{}{}:
	case <-ctx.Done():
		return
	}
	at := s.clk.Now()
	res := s.run(ctx, spec, s.allow)
	<-s.sem
	if ctx.Err() != nil {
		return // cut short by shutdown: not a verdict on the target
	}

	s.record(&ovpv1.ProbeResult{
		ProbeId:     id,
		CheckedAtMs: at.UnixMilli(),
		Ok:          res.OK,
		LatencyMs:   res.LatencyMS,
		Detail:      res.Detail,
	})
	select {
	case s.doneC <- e:
	case <-ctx.Done():
		return
	}
	if s.onResult != nil {
		s.onResult()
	}
}
