//go:build linux && !ovp_no_router

package collector

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/netip"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/tsix2019/omniviewplus/agent/execx"
	"github.com/tsix2019/omniviewplus/agent/wanping"
	"github.com/tsix2019/omniviewplus/internal/clock"
	"github.com/tsix2019/omniviewplus/proto/metrics"
)

const (
	// routerUbusEvery bounds how often ubus is called, also while the hub
	// has asked for 1-second reports.
	routerUbusEvery = 10 * time.Second
	// routerCmdTimeout bounds one ubus call, routerRefreshTimeout all the
	// calls of one refresh.
	routerCmdTimeout     = 5 * time.Second
	routerRefreshTimeout = 10 * time.Second
	routerMaxWANs        = 8
	// routerMaxAPs bounds the assoclist calls of one refresh.
	routerMaxAPs = 16
	// routerMaxPingJobs keeps a probe round within wanping.Interval: a job
	// takes at most about 4 seconds, and 4 run at a time.
	routerMaxPingJobs = 24
	// routerMaxLeaseFile bounds the read of the dnsmasq lease file, which is
	// not read through execx and its output cap.
	routerMaxLeaseFile = 1 << 20
)

// RouterOptions configures the router collector. Zero fields get defaults.
type RouterOptions struct {
	Runner  execx.Runner   // default execx.Default()
	Clock   clock.Clock    // default clock.Real()
	Root    string         // filesystem root; default "/"
	Targets []netip.Addr   // pinged through every WAN
	Pinger  wanping.Pinger // nil: wan.latency_ms and wan.loss_pct unsupported
	NoPing  bool           // never send echo requests (diagnose)
	Inline  bool           // ping synchronously in Collect, no background goroutine (tests)
	Log     *slog.Logger   // default slog.Default()
	// Context is the agent's shutdown context: the background probe loop
	// ends with it. Default: never ends.
	Context context.Context
}

var (
	routerMu   sync.RWMutex
	routerOpts RouterOptions
)

// SetRouterOptions must be called once at start-up, before the router
// collector is first used.
func SetRouterOptions(o RouterOptions) {
	routerMu.Lock()
	routerOpts = o
	routerMu.Unlock()
}

func (o RouterOptions) withDefaults() RouterOptions {
	if o.Runner == nil {
		o.Runner = execx.Default()
	}
	if o.Clock == nil {
		o.Clock = clock.Real()
	}
	if o.Root == "" {
		o.Root = "/"
	}
	if o.Log == nil {
		o.Log = slog.Default()
	}
	if o.Context == nil {
		o.Context = context.Background()
	}
	return o
}

// routerCollector reports WAN state and latency, mwan3 state, conntrack
// usage, Wi-Fi client counts and the DHCP lease count of an OpenWrt router.
// It is built only on Linux (decision P3-a); other systems register a stub.
type routerCollector struct {
	preset *RouterOptions // tests

	once                                           sync.Once
	o                                              RouterOptions
	enabled                                        bool
	unsupported                                    []string
	reason                                         string
	hasMwan3, hasWifi, hasConntrack, hasDHCP, ping bool
	prober                                         *wanping.Prober

	mu       sync.Mutex
	wans     map[string]bool // interfaces that carried a default route since start-up
	lastUbus time.Time
	cached   []Sample // ubus-derived samples of the last refresh
}

var _ Explainer = (*routerCollector)(nil)

func newRouter() *routerCollector { return &routerCollector{} }

func (c *routerCollector) Name() string { return "router" }

func (c *routerCollector) path(rel string) string {
	return filepath.Join(c.o.Root, filepath.FromSlash(rel))
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

// setup decides once what this machine supports.
func (c *routerCollector) setup() {
	c.once.Do(func() {
		if c.preset != nil {
			c.o = c.preset.withDefaults()
		} else {
			routerMu.RLock()
			c.o = routerOpts.withDefaults()
			routerMu.RUnlock()
		}
		c.wans = map[string]bool{}
		if !fileExists(c.path("bin/ubus")) {
			c.unsupported = metrics.Router()
			c.reason = "no /bin/ubus: not an OpenWrt system"
			return
		}
		c.enabled = true
		objs := c.ubusObjects()
		c.hasMwan3 = objs["mwan3"]
		c.hasWifi = objs["iwinfo"] && objs["network.wireless"]
		c.hasConntrack = fileExists(c.path("proc/sys/net/netfilter/nf_conntrack_max"))
		c.hasDHCP = fileExists(c.path("usr/sbin/dnsmasq"))
		c.ping = c.o.Pinger != nil && len(c.o.Targets) > 0

		var u, why []string
		if !c.ping {
			u = append(u, metrics.WANLatencyMS, metrics.WANLossPct)
			if c.o.Pinger == nil {
				why = append(why, "no ICMP socket can be bound to a WAN device (the agent must run as root)")
			} else {
				why = append(why, "no WAN ping targets")
			}
		}
		if !c.hasMwan3 {
			u = append(u, metrics.WANMwan3Online)
			why = append(why, "no mwan3 ubus object")
		}
		if !c.hasConntrack {
			u = append(u, metrics.ConntrackCount, metrics.ConntrackMax)
			why = append(why, "no /proc/sys/net/netfilter/nf_conntrack_max")
		}
		if !c.hasWifi {
			u = append(u, metrics.WiFiClients)
			why = append(why, "no iwinfo or network.wireless ubus object (install rpcd-mod-iwinfo or LuCI, then restart the agent)")
		}
		if !c.hasDHCP {
			u = append(u, metrics.DHCPLeases)
			why = append(why, "no dnsmasq")
		}
		c.unsupported = u
		c.reason = strings.Join(why, "; ")

		if c.ping {
			c.prober = wanping.NewProber(c.o.Pinger, c.o.Clock, c.o.Log)
			if !c.o.NoPing && !c.o.Inline {
				go c.prober.Run(c.o.Context)
			}
		}
	})
}

func (c *routerCollector) Unsupported() []string {
	c.setup()
	return c.unsupported
}

func (c *routerCollector) UnsupportedReason() string {
	c.setup()
	return c.reason
}

func (c *routerCollector) Collect(ctx context.Context, _ time.Duration, out []Sample) ([]Sample, error) {
	c.setup()
	if !c.enabled {
		return out, nil
	}
	now := c.o.Clock.Now()
	var errs []error

	c.mu.Lock()
	due := c.lastUbus.IsZero() || now.Sub(c.lastUbus) >= routerUbusEvery
	c.mu.Unlock()
	if due {
		rctx, cancel := context.WithTimeout(ctx, routerRefreshTimeout)
		samples, jobs, err := c.readUbus(rctx)
		cancel()
		c.mu.Lock()
		c.lastUbus, c.cached = now, samples
		c.mu.Unlock()
		if err != nil {
			errs = append(errs, err)
		}
		if c.prober != nil {
			c.prober.SetJobs(jobs)
			if c.o.Inline && !c.o.NoPing {
				c.prober.RoundNow(ctx)
			}
		}
	}

	c.mu.Lock()
	out = append(out, c.cached...)
	c.mu.Unlock()
	if c.prober != nil {
		for _, r := range c.prober.Results(now) {
			label := clipLabel(r.Job.Label())
			out = append(out, Sample{Metric: metrics.WANLossPct, Label: label, Value: r.LossPct()})
			if ms, ok := r.LatencyMS(); ok {
				out = append(out, Sample{Metric: metrics.WANLatencyMS, Label: label, Value: ms})
			}
		}
	}
	out = c.appendLocal(out)
	return out, errors.Join(errs...)
}

// readUbus queries netifd, mwan3 and the wireless stack. A failing source is
// reported in the error while the others are still used.
func (c *routerCollector) readUbus(ctx context.Context) ([]Sample, []wanping.Job, error) {
	var (
		out  []Sample
		jobs []wanping.Job
		errs []error
		mw   map[string]bool
	)
	if c.hasMwan3 {
		b, err := c.ubus(ctx, "call", "mwan3", "status")
		if err == nil {
			mw, err = parseMwan3Status(b)
		}
		if err != nil {
			errs = append(errs, err)
			mw = nil
		}
	}

	b, err := c.ubus(ctx, "call", "network.interface", "dump")
	if err == nil {
		var ifaces []ubusInterface
		if ifaces, err = parseInterfaceDump(b); err == nil {
			var wan []Sample
			wan, jobs = c.wanSamples(ifaces)
			out = append(out, wan...)
		}
	}
	if err != nil {
		errs = append(errs, err)
	}

	for _, name := range sortedNames(mw) {
		out = append(out, Sample{Metric: metrics.WANMwan3Online, Label: clipLabel(name), Value: boolValue(mw[name])})
	}

	if c.hasWifi {
		wifi, err := c.wifiSamples(ctx)
		out = append(out, wifi...)
		if err != nil {
			errs = append(errs, err)
		}
	}
	return out, jobs, errors.Join(errs...)
}

// wanSamples emits wan.up for every WAN and returns the ping jobs: each WAN
// that is up, times each target of a family it has an address of.
//
// A WAN is an interface that has carried a default route since start-up
// (phase 3 spec 2.3). It stays one when it loses the route, because netifd
// drops the routes of an interface that goes down, so a failed uplink is
// reported as wan.up 0 instead of disappearing. An interface that never
// carried a default route is not a WAN: a cold mwan3 backup, or the unused
// WAN port of a router run as an access point, must not fire the seeded
// critical "WAN down" rule. For the same reason a WAN that was taken down
// on purpose (ifdown, or "option auto 0": netifd then reports autostart
// false) is left out until it comes up again. mwan3 membership alone does
// not make an interface a WAN; wan.mwan3_online reports mwan3's own view.
func (c *routerCollector) wanSamples(ifaces []ubusInterface) ([]Sample, []wanping.Job) {
	c.mu.Lock()
	defer c.mu.Unlock()
	byName := map[string]ubusInterface{}
	for _, i := range ifaces {
		if i.Name == "" || i.Name == "loopback" {
			continue
		}
		byName[i.Name] = i
		if i.hasDefaultRoute() && !c.wans[i.Name] && len(c.wans) < routerMaxWANs {
			c.wans[i.Name] = true
		}
	}
	var out []Sample
	var jobs []wanping.Job
	for _, name := range sortedNames(c.wans) {
		i, ok := byName[name]
		if !ok {
			delete(c.wans, name) // removed from the network configuration
			continue
		}
		if i.takenDown() {
			continue
		}
		out = append(out, Sample{Metric: metrics.WANUp, Label: clipLabel(name), Value: boolValue(i.Up)})
		dev, ok := i.pingDevice()
		if !i.Up || !ok {
			continue
		}
		for _, t := range c.o.Targets {
			if i.hasFamily(t) && len(jobs) < routerMaxPingJobs {
				jobs = append(jobs, wanping.Job{Iface: name, Device: dev, Target: t})
			}
		}
	}
	return out, jobs
}

// wifiSamples counts the stations of every access point, summed per
// "<radio>:<ssid>".
func (c *routerCollector) wifiSamples(ctx context.Context) ([]Sample, error) {
	b, err := c.ubus(ctx, "call", "network.wireless", "status")
	if err != nil {
		return nil, err
	}
	aps, err := parseWirelessStatus(b)
	if err != nil {
		return nil, err
	}
	if len(aps) > routerMaxAPs {
		aps = aps[:routerMaxAPs]
	}
	counts := map[string]float64{}
	var order []string
	var errs []error
	for _, ap := range aps {
		arg, _ := json.Marshal(map[string]string{"device": ap.Ifname})
		b, err := c.ubus(ctx, "call", "iwinfo", "assoclist", string(arg))
		var n int
		if err == nil {
			n, err = parseAssocCount(b)
		}
		if err != nil {
			errs = append(errs, err)
			continue
		}
		label := clipLabel(ap.Radio + ":" + ap.SSID)
		if _, seen := counts[label]; !seen {
			order = append(order, label)
		}
		counts[label] += float64(n)
	}
	out := make([]Sample, 0, len(order))
	for _, label := range order {
		out = append(out, Sample{Metric: metrics.WiFiClients, Label: label, Value: counts[label]})
	}
	return out, errors.Join(errs...)
}

// appendLocal reads the cheap file-based sources on every call.
func (c *routerCollector) appendLocal(out []Sample) []Sample {
	if c.hasConntrack {
		if v, ok := readNum(c.path("proc/sys/net/netfilter/nf_conntrack_count")); ok {
			out = append(out, Sample{Metric: metrics.ConntrackCount, Value: v})
		}
		if v, ok := readNum(c.path("proc/sys/net/netfilter/nf_conntrack_max")); ok {
			out = append(out, Sample{Metric: metrics.ConntrackMax, Value: v})
		}
	}
	if c.hasDHCP {
		out = append(out, Sample{Metric: metrics.DHCPLeases, Value: float64(countLeases(c.readLeases()))})
	}
	return out
}

// readLeases returns at most routerMaxLeaseFile bytes of the dnsmasq lease
// file; nothing when it is missing (dnsmasq has handed out no lease yet).
func (c *routerCollector) readLeases() []byte {
	f, err := os.Open(c.path("tmp/dhcp.leases"))
	if err != nil {
		return nil
	}
	defer f.Close()
	b, _ := io.ReadAll(io.LimitReader(f, routerMaxLeaseFile))
	return b
}

// ubus runs the ubus CLI with fixed arguments and returns its JSON output.
func (c *routerCollector) ubus(ctx context.Context, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, routerCmdTimeout)
	defer cancel()
	res, err := c.o.Runner.Run(ctx, "ubus", args...)
	if err != nil {
		return nil, err
	}
	if res.ExitCode != 0 {
		return nil, fmt.Errorf("ubus %s: exit status %d", strings.Join(args, " "), res.ExitCode)
	}
	return res.Stdout, nil
}

func (c *routerCollector) ubusObjects() map[string]bool {
	b, err := c.ubus(c.o.Context, "list")
	if err != nil {
		c.o.Log.Warn("router collector: cannot list ubus objects", "err", err)
		return map[string]bool{}
	}
	return parseUbusList(b)
}

func sortedNames(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func boolValue(b bool) float64 {
	if b {
		return 1
	}
	return 0
}
