// Package prober runs the probes that the hub executes itself (runner "hub").
package prober

import (
	"context"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/netip"
	"sync"
	"time"

	"github.com/tsix2019/omniviewplus/hub/display"
	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/clock"
	"github.com/tsix2019/omniviewplus/internal/probe"
	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
)

const (
	tickInterval  = 5 * time.Second
	maxConcurrent = 16  // probes evaluated at the same time
	maxPending    = 16  // result writes in flight, abandoned ones included
	maxDetail     = 256 // ProbeResult.detail limit
)

// writeTimeout bounds how long one result write may hold a probe run. The
// store's single writer can be busy for minutes (VACUUM INTO); a result that
// is not written in time is dropped. A variable so tests can shorten it.
var writeTimeout = 10 * time.Second

// blockedDetail is the result of a target refused by OVP_HUB_PROBE_ALLOW.
const blockedDetail = "blocked by hub allowlist"

// Options configures a Prober.
type Options struct {
	Store    *store.Store
	Clock    clock.Clock   // nil means clock.Real()
	Runner   *probe.Runner // executes http, tcp, icmp, dns, tls and multistep probes
	RDAPBase string        // "" means "https://rdap.org/domain/"; must be https
	Log      *slog.Logger  // nil means slog.Default()
}

// outcome is what one evaluation of a hub probe produced.
type outcome struct {
	res    probe.Result
	record bool          // write res as a probe result
	next   time.Duration // evaluate the probe again after this long
}

// kindFunc evaluates a probe kind that the hub judges itself.
type kindFunc func(p *Prober, ctx context.Context, pr *store.Probe, now time.Time) outcome

// kinds holds the kinds that are not executed by probe.Runner. The files that
// implement them register here in init().
var kinds = map[string]kindFunc{}

// entry is the schedule of one probe.
type entry struct {
	fp      string // fingerprint of the definition; a change makes the probe due
	next    time.Time
	running bool
}

// Prober schedules and evaluates the hub probes.
type Prober struct {
	o      Options
	log    *slog.Logger
	sem    chan struct{} // bounds concurrent evaluations
	writes chan struct{} // bounds result writes in flight
	wg     sync.WaitGroup

	mu      sync.Mutex
	entries map[int64]*entry
	state   map[int64]any // per-probe state owned by a kind (push), guarded by mu

	// The RDAP client is built by rdapClient and has no options: it talks
	// HTTPS to public addresses only. Tests trust their own certificate and
	// server addresses here.
	rdapRoots  *x509.CertPool            // nil means the system roots
	rdapAddrOK func(netip.AddrPort) bool // nil means publicRDAPAddr

	afterLaunch func()              // test hook: called by Run after each round was started
	afterRun    func(probeID int64) // test hook: called when a run has ended
}

// New returns a Prober. Call Run to start it.
func New(o Options) *Prober {
	if o.Clock == nil {
		o.Clock = clock.Real()
	}
	log := o.Log
	if log == nil {
		log = slog.Default()
	}
	if o.Runner == nil {
		o.Runner = &probe.Runner{Clock: o.Clock, BlockedDetail: blockedDetail, BlockedBy: "hub", Log: log}
	}
	return &Prober{
		o:       o,
		log:     log,
		sem:     make(chan struct{}, maxConcurrent),
		writes:  make(chan struct{}, maxPending),
		entries: make(map[int64]*entry),
		state:   make(map[int64]any),
	}
}

// NewRunner builds the hub's probe runner from the OVP_HUB_PROBE_ALLOW value
// (decision D8: "any" never reaches the cloud-metadata ranges unless they are
// listed) and the probe_write setting (decision D12: without it, hub-run
// multistep probes send only GET and HEAD without a body or variables).
// Failures of executors are logged to log (nil: not logged).
func NewRunner(allowSpec string, allowWrite bool, clk clock.Clock, log *slog.Logger) (*probe.Runner, error) {
	allow, err := parseHubAllowlist(allowSpec)
	if err != nil {
		return nil, fmt.Errorf("hub probe allowlist: %w", err)
	}
	r := &probe.Runner{
		Allow:         allow,
		Clock:         clk,
		BlockedDetail: blockedDetail,
		BlockedBy:     "hub",
		AllowWrite:    allowWrite,
		Log:           log,
	}
	// No privilege is asked for (decision D9). NewPinger uses the
	// unprivileged ICMP socket where ping_group_range allows it, falls back
	// to a raw socket only when the process already has the privilege (root
	// or CAP_NET_RAW), and returns nil otherwise; icmp probes then fail with
	// "icmp: not available on this host".
	if p := probe.NewPinger(); p != nil {
		r.Pinger = p
	}
	return r, nil
}

// Run evaluates the hub probes every 5 seconds until ctx is done, then waits
// for the probes that are still running. A round does not wait for the
// probes of the previous one: a probe whose last run has not finished is
// skipped, the others go ahead.
func (p *Prober) Run(ctx context.Context) {
	t := p.o.Clock.NewTicker(tickInterval)
	defer t.Stop()
	for {
		p.launch(ctx)
		if p.afterLaunch != nil {
			p.afterLaunch()
		}
		select {
		case <-ctx.Done():
			p.wg.Wait()
			return
		case <-t.C():
		}
	}
}

// Tick runs one evaluation and returns when every probe it started has
// finished. Run does the same without waiting.
func (p *Prober) Tick(ctx context.Context) {
	p.launch(ctx)
	p.wg.Wait()
}

// fingerprint identifies the definition of a probe, ignoring its last result.
func fingerprint(pr *store.Probe) string {
	c := *pr
	c.LastOK, c.LastCheckedAt, c.LastValue = nil, 0, nil
	b, _ := json.Marshal(c)
	return string(b)
}

type job struct {
	pr store.Probe
	e  *entry
	fp string // the definition this run evaluates
}

// launch starts every due probe in its own goroutine.
func (p *Prober) launch(ctx context.Context) {
	now := p.o.Clock.Now()
	probes, err := p.o.Store.ListHubProbes(ctx)
	if err != nil {
		if ctx.Err() == nil {
			p.log.Error("prober: cannot load probes", "err", err)
		}
		return
	}

	var due []job
	seen := make(map[int64]bool, len(probes))
	domainStarted := false
	p.mu.Lock()
	for i := range probes {
		pr := &probes[i]
		if !pr.Enabled {
			continue // dropped below, together with its state
		}
		seen[pr.ID] = true
		fp := fingerprint(pr)
		e := p.entries[pr.ID]
		switch {
		case e == nil:
			e = &entry{fp: fp, next: now}
			// After a restart a probe keeps its cadence; push probes are
			// judged on every round (Task 16), so they start at once.
			if pr.LastCheckedAt > 0 && pr.Kind != "push" {
				e.next = time.UnixMilli(pr.LastCheckedAt).Add(time.Duration(pr.IntervalSec) * time.Second)
			}
			p.entries[pr.ID] = e
		case e.fp != fp:
			// Edited: due now with the new definition. A run of the old
			// one that is still going leaves next alone when it ends.
			e.fp, e.next = fp, now
		}
		if e.running || now.Before(e.next) {
			continue
		}
		if pr.Kind == "domain" {
			if domainStarted {
				continue // RDAP is rate limited: one lookup per round
			}
			domainStarted = true
		}
		e.running = true
		due = append(due, job{pr: *pr, e: e, fp: fp})
	}
	for id, e := range p.entries {
		// A run that is still going keeps its entry, so the probe cannot
		// be started twice if it comes back before the run ends.
		if !seen[id] && !e.running {
			delete(p.entries, id)
			delete(p.state, id)
		}
	}
	for id := range p.state {
		// State that Beat created for a probe this round never saw.
		if !seen[id] && p.entries[id] == nil {
			delete(p.state, id)
		}
	}
	p.mu.Unlock()

	for _, j := range due {
		p.wg.Add(1)
		go func() {
			defer p.wg.Done()
			select {
			case p.sem <- struct{}{}:
			case <-ctx.Done():
				p.finish(j, now, 0)
				return
			}
			defer func() { <-p.sem }()
			p.runOne(ctx, j, now)
		}()
	}
}

func (p *Prober) runOne(ctx context.Context, j job, now time.Time) {
	pr := &j.pr
	every := time.Duration(pr.IntervalSec) * time.Second
	var out outcome
	switch fn, special := kinds[pr.Kind]; {
	case special:
		out = fn(p, ctx, pr, now)
	case pr.Kind == probe.KindProcess || pr.Kind == "container":
		out = outcome{res: probe.Result{Detail: pr.Kind + " probes cannot run on the hub"}, record: true, next: every}
	default:
		out = outcome{res: p.o.Runner.Run(ctx, pr.Spec()), record: true, next: every}
	}
	// A run cut short by shutdown says nothing about the target.
	if out.record && ctx.Err() == nil {
		p.record(ctx, pr.ID, out.res, now)
	}
	p.finish(j, now, out.next)
	if p.afterRun != nil {
		p.afterRun(pr.ID)
	}
}

// finish marks the run of j as ended and schedules the next one.
func (p *Prober) finish(j job, now time.Time, next time.Duration) {
	p.mu.Lock()
	defer p.mu.Unlock()
	j.e.running = false
	if j.e.fp == j.fp { // otherwise the probe was edited meanwhile and is due now
		j.e.next = now.Add(next)
	}
}

// record stores one result of a hub probe, waiting at most writeTimeout for
// the store, and reports whether it was stored. The detail is cleaned like
// an agent's (decision D2): domain and push results do not pass through
// probe.Runner.
func (p *Prober) record(ctx context.Context, probeID int64, res probe.Result, at time.Time) bool {
	r := &ovpv1.ProbeResult{
		ProbeId: probeID, CheckedAtMs: at.UnixMilli(), Ok: res.OK, LatencyMs: res.LatencyMS,
		Detail: display.Clean(res.Detail, maxDetail), Value: res.Value, HasValue: res.HasValue,
	}
	wctx, cancel := context.WithTimeout(ctx, writeTimeout)
	defer cancel() // an abandoned write is not applied once the writer reaches it
	select {
	case p.writes <- struct{}{}:
	case <-wctx.Done():
		p.dropped(ctx, probeID)
		return false
	}
	errc := make(chan error, 1)
	go func() {
		defer func() { <-p.writes }() // held until the store returns, even if abandoned
		errc <- p.o.Store.RecordProbeResult(wctx, 0, r, at.UnixMilli())
	}()
	select {
	case err := <-errc:
		if err != nil && ctx.Err() == nil {
			p.log.Error("prober: cannot store probe result", "probe", probeID, "err", err)
		}
		return err == nil
	case <-wctx.Done():
		p.dropped(ctx, probeID)
		return false
	}
}

func (p *Prober) dropped(ctx context.Context, probeID int64) {
	if ctx.Err() == nil {
		p.log.Warn("prober: probe result dropped, the database did not accept it in time",
			"probe", probeID, "timeout", writeTimeout)
	}
}
