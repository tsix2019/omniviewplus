package collector

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"sync"
	"time"

	"github.com/tsix2019/omniviewplus/agent/execx"
	"github.com/tsix2019/omniviewplus/proto/capability"
	"github.com/tsix2019/omniviewplus/proto/metrics"
)

// ClientsOptions configures the per-client traffic collector of OpenWrt
// routers. The feature collects LAN client identifiers, so it is off unless
// the operator enables it (OVP_CLIENTS, the "clients" UCI option).
type ClientsOptions struct {
	Enabled    bool
	LeasesFile string
}

// DefaultLeasesFile is where OpenWrt's dnsmasq keeps its leases.
const DefaultLeasesFile = "/tmp/dhcp.leases"

const (
	clientsInterval = 60 * time.Second
	// maxTrackedClients bounds the baselines kept between readings. It is
	// the parser's cap, so every MAC of a reading keeps its baseline; update
	// still enforces it, should the two ever differ.
	maxTrackedClients = maxParsedClients
)

var (
	clientsMu  sync.Mutex
	clientsOpt ClientsOptions
)

// SetClientsOptions configures the clients collector. Call it before the
// first collector call, next to SetDeepOptions.
func SetClientsOptions(o ClientsOptions) {
	clientsMu.Lock()
	clientsOpt = o
	clientsMu.Unlock()
}

// CurrentClientsOptions returns the options in effect, with defaults applied.
func CurrentClientsOptions() ClientsOptions {
	clientsMu.Lock()
	o := clientsOpt
	clientsMu.Unlock()
	return withClientsDefaults(o)
}

func withClientsDefaults(o ClientsOptions) ClientsOptions {
	if o.LeasesFile == "" {
		o.LeasesFile = DefaultLeasesFile
	}
	return o
}

type clientCounter struct{ rx, tx uint64 }

type clientEntry struct {
	MAC      string `json:"mac"`
	IP       string `json:"ip"`
	Hostname string `json:"hostname"`
}

// clientsSnapshot is the "clients" snapshot: the reported clients, and the
// number of clients in this reading. Total is capped at maxParsedClients
// (4096): parseNlbw keeps no more MACs than that from one nlbw run.
type clientsSnapshot struct {
	Clients []clientEntry `json:"clients"`
	Total   int           `json:"total"`
}

// clientsCollector reads nlbwmon's per-MAC accounting every 60 seconds and
// reports the busiest metrics.MaxClientsPerDevice clients.
//
// MAC addresses, addresses and host names are personal data: the collector
// never logs, and it runs nothing while the feature is off.
//
// nlbwmon's counters are totals of the current accounting period. They drop
// when a new period starts and when nlbwmon, restarted after a crash,
// restores its last committed database (commit_interval, 24 h by default).
// Any drop, a wrap included, is treated alike: no rate for that client this
// round, and the new value is its baseline. A client missing from a reading
// is forgotten, so when it comes back it is new again (totals only). A
// failed reading keeps the baseline, and the next rate covers the whole gap.
//
// At most maxParsedClients (4096) MACs are read from one nlbw run, in nlbw's
// output order. Without -o, nlbw sorts by the period's rx_bytes, largest
// first (upstream client.c; not verified on a router), so past 4096 MACs the
// lightest downloaders of the period are the ones left out, and they lose
// their baseline until they are read again.
type clientsCollector struct {
	deepBase
	copts *ClientsOptions // tests; nil means SetClientsOptions

	once    sync.Once
	enabled bool
	present bool
	leases  string
	ref     refresher

	mu      sync.Mutex
	prev    map[string]clientCounter // at most maxTrackedClients entries
	prevAt  time.Time
	samples []Sample
	snap    []byte
	fresh   bool // samples were not handed out yet
	dead    bool // nlbw disappeared: report nothing until restart
}

func newClients() *clientsCollector {
	return &clientsCollector{ref: refresher{interval: clientsInterval}}
}

func (c *clientsCollector) Name() string { return "clients" }

func (c *clientsCollector) detect() {
	c.once.Do(func() {
		o := CurrentClientsOptions()
		if c.copts != nil {
			o = withClientsDefaults(*c.copts)
		}
		c.enabled = o.Enabled
		c.leases = o.LeasesFile
		c.present = c.opts().Runner.Look("nlbw")
	})
}

// Unsupported lists the client metrics when nlbwmon is not installed. A
// router with nlbwmon but the feature turned off supports them; it just
// does not collect them.
func (c *clientsCollector) Unsupported() []string {
	c.detect()
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.present && !c.dead {
		return nil
	}
	return metrics.ClientNames()
}

func (c *clientsCollector) UnsupportedReason() string {
	if len(c.Unsupported()) == 0 {
		return ""
	}
	return "nlbw not found (OpenWrt routers: install nlbwmon)"
}

func (c *clientsCollector) SnapshotKind() string { return capability.KindClients }

func (c *clientsCollector) SnapshotSupported() bool {
	c.detect()
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.enabled && c.present && !c.dead
}

func (c *clientsCollector) Snapshot() []byte {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.snap
}

// Collect hands out each reading once: the hub's 1-second reports in
// between get nothing from this collector.
func (c *clientsCollector) Collect(_ context.Context, _ time.Duration, out []Sample) ([]Sample, error) {
	c.detect()
	if !c.enabled || !c.present {
		return out, nil
	}
	o := c.opts()
	c.ref.kick(o.Clock, o.Inline, c.refresh)
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.fresh {
		return out, nil
	}
	c.fresh = false
	return append(out, c.samples...), nil
}

func (c *clientsCollector) refresh(ctx context.Context) {
	if c.isDead() {
		return
	}
	c.refreshResult(c.opts().Runner.Run(ctx, "nlbw", "-c", "json", "-g", "mac"))
}

func (c *clientsCollector) isDead() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.dead
}

func (c *clientsCollector) refreshResult(res execx.Result, err error) {
	if errors.Is(err, execx.ErrNotFound) {
		c.mu.Lock()
		c.dead, c.prev, c.samples, c.snap, c.fresh = true, nil, nil, nil, false
		c.mu.Unlock()
		return
	}
	if err != nil || res.ExitCode != 0 || res.Truncated {
		return // nlbwmon not running or output cut short: nothing this round
	}
	rows, err := parseNlbw(res.Stdout)
	if err != nil {
		return
	}
	c.update(rows, readDHCPLeases(c.leases), c.opts().Clock.Now())
}

type rankedClient struct {
	nlbwClient
	rx, tx float64
	rate   bool
}

// update turns one reading into samples and the snapshot.
func (c *clientsCollector) update(rows []nlbwClient, leases map[string]dhcpLease, now time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.dead {
		return
	}
	dt := now.Sub(c.prevAt).Seconds()
	list := make([]rankedClient, 0, len(rows))
	for _, r := range rows {
		k := rankedClient{nlbwClient: r}
		// A smaller counter means a new accounting period or a restored
		// database: skip the rate this round and start from the new value.
		if p, ok := c.prev[r.MAC]; ok && dt > 0 && r.RxBytes >= p.rx && r.TxBytes >= p.tx {
			k.rx = float64(r.RxBytes-p.rx) / dt
			k.tx = float64(r.TxBytes-p.tx) / dt
			k.rate = true
		}
		list = append(list, k)
	}
	sort.SliceStable(list, func(i, j int) bool {
		a, b := list[i], list[j]
		if ar, br := a.rx+a.tx, b.rx+b.tx; ar != br {
			return ar > br
		}
		if at, bt := addSat(a.RxBytes, a.TxBytes), addSat(b.RxBytes, b.TxBytes); at != bt {
			return at > bt
		}
		return a.MAC < b.MAC
	})

	next := make(map[string]clientCounter, min(len(list), maxTrackedClients))
	for i, k := range list {
		if i == maxTrackedClients {
			break
		}
		next[k.MAC] = clientCounter{rx: k.RxBytes, tx: k.TxBytes}
	}
	c.prev, c.prevAt = next, now

	top := list[:min(len(list), metrics.MaxClientsPerDevice)]
	samples := make([]Sample, 0, 4*len(top))
	snap := clientsSnapshot{Clients: make([]clientEntry, 0, len(top)), Total: len(list)}
	for _, k := range top {
		samples = append(samples,
			Sample{Metric: metrics.ClientRxTotal, Label: k.MAC, Value: float64(k.RxBytes)},
			Sample{Metric: metrics.ClientTxTotal, Label: k.MAC, Value: float64(k.TxBytes)})
		if k.rate {
			samples = append(samples,
				Sample{Metric: metrics.ClientRxBPS, Label: k.MAC, Value: k.rx},
				Sample{Metric: metrics.ClientTxBPS, Label: k.MAC, Value: k.tx})
		}
		l := leases[k.MAC]
		snap.Clients = append(snap.Clients, clientEntry{MAC: k.MAC, IP: l.IP, Hostname: l.Hostname})
	}
	b, err := json.Marshal(snap)
	if err != nil {
		b = nil
	}
	c.samples, c.snap, c.fresh = samples, b, true
}
