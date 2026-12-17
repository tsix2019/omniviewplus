package collector

import (
	"context"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/tsix2019/omniviewplus/agent/execx"
	"github.com/tsix2019/omniviewplus/internal/clock"
	"github.com/tsix2019/omniviewplus/proto/metrics"
)

// Snapshotter is implemented by collectors that also publish a non-numeric
// state snapshot (see ovpv1.Snapshot).
type Snapshotter interface {
	SnapshotKind() string
	// SnapshotSupported reports whether this collector can produce snapshots
	// on this machine at all.
	SnapshotSupported() bool
	// Snapshot returns the most recent snapshot JSON, or nil when none exists yet.
	Snapshot() []byte
}

// DeepOptions configures the v0.2 collectors. Zero fields get defaults.
type DeepOptions struct {
	Runner     execx.Runner
	Clock      clock.Clock
	SysRoot    string // default: $HOST_SYS or /sys
	ProcRoot   string // default: $HOST_PROC or /proc
	DockerHost string // default: unix:///var/run/docker.sock
	Smartctl   string // default: smartctl (looked up in PATH)
	Inline     bool   // run refreshes synchronously (diagnose, tests)
	// Context is the agent's shutdown context: background refreshes derive
	// from it, so ending it cancels the external commands in flight and no
	// new refresh starts. Default: never ends.
	Context context.Context
}

var (
	deepMu   sync.RWMutex
	deepOpts DeepOptions
	deepGen  uint64 // bumped by every SetDeepOptions call; guarded by deepMu
)

// SetDeepOptions is called at start-up, before any collector runs. Collectors
// re-resolve their options when it is called again (tests, diagnose), so the
// process-wide registry singletons never stay locked to stale options.
func SetDeepOptions(o DeepOptions) {
	deepMu.Lock()
	deepOpts = o
	deepGen++
	deepMu.Unlock()
}

func currentDeepOptions() (DeepOptions, uint64) {
	deepMu.RLock()
	defer deepMu.RUnlock()
	return deepOpts.withDefaults(), deepGen
}

// refreshState returns the parent of every refresh, the shutdown context
// from the latest SetDeepOptions call, together with that call's generation.
func refreshState() (context.Context, uint64) {
	deepMu.RLock()
	defer deepMu.RUnlock()
	if deepOpts.Context != nil {
		return deepOpts.Context, deepGen
	}
	return context.Background(), deepGen
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func (o DeepOptions) withDefaults() DeepOptions {
	if o.Runner == nil {
		o.Runner = execx.Default()
	}
	if o.Clock == nil {
		o.Clock = clock.Real()
	}
	if o.SysRoot == "" {
		o.SysRoot = envOr("HOST_SYS", "/sys")
	}
	if o.ProcRoot == "" {
		o.ProcRoot = envOr("HOST_PROC", "/proc")
	}
	if o.DockerHost == "" {
		o.DockerHost = "unix:///var/run/docker.sock"
	}
	if o.Smartctl == "" {
		o.Smartctl = "smartctl"
	}
	return o
}

// deepBase resolves options lazily so collectors can be registered in init()
// before the configuration is known. Tests set preset. The resolved options
// are cached until SetDeepOptions is called again.
type deepBase struct {
	preset *DeepOptions

	mu   sync.Mutex
	o    DeepOptions
	gen  uint64
	have bool
}

func (b *deepBase) opts() DeepOptions {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.preset != nil {
		if !b.have {
			b.o, b.have = b.preset.withDefaults(), true
		}
		return b.o
	}
	deepMu.RLock()
	gen := deepGen
	deepMu.RUnlock()
	if !b.have || b.gen != gen {
		b.o, b.gen = currentDeepOptions()
		b.have = true
	}
	return b.o
}

// refreshBudget bounds one background refresh (several external commands).
const refreshBudget = 2 * time.Minute

// refresher gives a collector its own interval, independent of how often
// Collect is called.
type refresher struct {
	interval time.Duration // 0: refresh on every kick

	mu      sync.Mutex
	last    time.Time
	ran     bool
	running bool
	gen     uint64 // the SetDeepOptions generation last and ran belong to
}

// kick runs fn when the interval has elapsed since the previous run started
// and no run is in flight. With inline=false fn runs in a new goroutine.
// Nothing starts once the shutdown context (DeepOptions.Context) has ended.
// A SetDeepOptions call starts the interval over: the previous run may have
// been timed on another clock (tests, diagnose).
func (r *refresher) kick(clk clock.Clock, inline bool, fn func(ctx context.Context)) {
	parent, gen := refreshState()
	if parent.Err() != nil {
		return
	}
	now := clk.Now()
	r.mu.Lock()
	if r.gen != gen {
		r.gen, r.ran = gen, false
	}
	if r.running || (r.ran && now.Sub(r.last) < r.interval) {
		r.mu.Unlock()
		return
	}
	r.running, r.ran, r.last = true, true, now
	r.mu.Unlock()

	run := func() {
		// The reset is deferred so a panicking fn cannot wedge the refresher.
		defer func() {
			r.mu.Lock()
			r.running = false
			r.mu.Unlock()
		}()
		ctx, cancel := context.WithTimeout(parent, refreshBudget)
		defer cancel()
		fn(ctx)
	}
	if inline {
		run()
		return
	}
	go run()
}

// sampleCache holds the result of the latest refresh. The slices handed to
// set are owned by the cache from then on and must not be modified by the
// caller; appendTo copies the samples out and snapshot returns the stored
// slice, which readers must treat as read-only.
type sampleCache struct {
	mu      sync.Mutex
	samples []Sample
	snap    []byte
	dead    bool
}

func (c *sampleCache) set(samples []Sample, snap []byte) {
	c.mu.Lock()
	if !c.dead {
		c.samples, c.snap = samples, snap
	}
	c.mu.Unlock()
}

func (c *sampleCache) appendTo(out []Sample) []Sample {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append(out, c.samples...)
}

func (c *sampleCache) snapshot() []byte {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.snap
}

// kill marks the collector as unsupported until restart and drops its data.
func (c *sampleCache) kill() {
	c.mu.Lock()
	c.dead, c.samples, c.snap = true, nil, nil
	c.mu.Unlock()
}

func (c *sampleCache) isDead() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.dead
}

// unsupportedOnly stands in for a collector that is compiled out or not
// available on this platform, so the panel shows "unsupported" instead of
// silently missing data.
type unsupportedOnly struct {
	name    string
	metrics []string
	why     string // UnsupportedReason; default: the build or the platform
}

var _ Collector = unsupportedOnly{}

func (u unsupportedOnly) Name() string          { return u.name }
func (u unsupportedOnly) Unsupported() []string { return u.metrics }
func (u unsupportedOnly) Collect(_ context.Context, _ time.Duration, out []Sample) ([]Sample, error) {
	return out, nil
}

var (
	sensorsMetrics = []string{metrics.TempCelsius, metrics.FanRPM}
	gpuMetrics     = []string{metrics.GPUUsage, metrics.GPUMemUsed, metrics.GPUMemTotal, metrics.GPUTemp, metrics.GPUPower}
	smartMetrics   = []string{
		metrics.SmartHealth, metrics.SmartTemp, metrics.SmartPowerOnHours, metrics.SmartReallocated,
		metrics.SmartPending, metrics.SmartWearPct, metrics.SmartMediaErrors,
	}
	poolsMetrics      = []string{metrics.PoolHealth, metrics.PoolUsed, metrics.PoolTotal}
	containersMetrics = []string{
		metrics.ContainerState, metrics.ContainerCPU, metrics.ContainerMem, metrics.ContainerMemLimit,
		metrics.ContainerRxBps, metrics.ContainerTxBps, metrics.ContainerRestarts,
		metrics.ContainerCrashed, metrics.ContainerHealth, metrics.ContainerRestartsRecent,
	}
	servicesMetrics = []string{metrics.SvcFailed, metrics.PkgUpdates}
)

func readTrim(path string) (string, bool) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", false
	}
	return strings.TrimSpace(string(b)), true
}

func readNum(path string) (float64, bool) {
	s, ok := readTrim(path)
	if !ok {
		return 0, false
	}
	v, err := strconv.ParseFloat(s, 64)
	return v, err == nil
}

// clipLabel cuts a label to the protocol limit of 128 characters.
func clipLabel(s string) string {
	r := []rune(s)
	if len(r) <= 128 {
		return s
	}
	return string(r[:128])
}
