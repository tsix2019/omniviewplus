//go:build linux && !ovp_no_router

package collector

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/netip"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/agent/execx/execxtest"
	"github.com/tsix2019/omniviewplus/agent/wanping"
	"github.com/tsix2019/omniviewplus/internal/clock"
	"github.com/tsix2019/omniviewplus/proto/metrics"
)

type routerPinger struct {
	mu       sync.Mutex
	calls    []string
	received int
	avg      time.Duration
}

func (p *routerPinger) Ping(_ context.Context, device string, ip netip.Addr, count int, _ time.Duration) (int, time.Duration, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.calls = append(p.calls, device+">"+ip.String())
	return min(p.received, count), p.avg, nil
}

func (p *routerPinger) sortedCalls() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := append([]string(nil), p.calls...)
	sort.Strings(out)
	return out
}

type routerEnv struct {
	c      *routerCollector
	fake   *execxtest.Fake
	clk    *clock.Fake
	pinger *routerPinger
	root   string
}

func writeRootFile(t *testing.T, root, rel, content string) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// newRouterEnv builds a fake OpenWrt root. full adds conntrack, dnsmasq and a
// lease file; list is the ubus list fixture.
func newRouterEnv(t *testing.T, list string, full bool, pinger *routerPinger) *routerEnv {
	t.Helper()
	root := t.TempDir()
	writeRootFile(t, root, "bin/ubus", "")
	if full {
		writeRootFile(t, root, "proc/sys/net/netfilter/nf_conntrack_count", "345\n")
		writeRootFile(t, root, "proc/sys/net/netfilter/nf_conntrack_max", "16384\n")
		writeRootFile(t, root, "usr/sbin/dnsmasq", "")
		writeRootFile(t, root, "tmp/dhcp.leases", fixture(t, "router/dhcp.leases"))
	}
	fake := execxtest.New()
	fake.Set("ubus list", fixture(t, "router/"+list), 0)
	fake.Set("ubus call network.interface dump", fixture(t, "router/interface_dump.json"), 0)
	fake.Set("ubus call mwan3 status", fixture(t, "router/mwan3_status.json"), 0)
	fake.Set("ubus call network.wireless status", fixture(t, "router/wireless_status.json"), 0)
	for _, dev := range []string{"phy0-ap0", "phy1-ap0", "phy1-ap1"} {
		fake.Set(`ubus call iwinfo assoclist {"device":"`+dev+`"}`, fixture(t, "router/assoclist_"+dev+".json"), 0)
	}
	clk := clock.NewFake(time.UnixMilli(1790000000000))
	opts := &RouterOptions{
		Runner:  fake,
		Clock:   clk,
		Root:    root,
		Targets: []netip.Addr{netip.MustParseAddr("223.5.5.5"), netip.MustParseAddr("1.1.1.1")},
		Inline:  true,
		Log:     slog.New(slog.DiscardHandler),
	}
	if pinger != nil {
		opts.Pinger = pinger
	}
	c := newRouter()
	c.preset = opts
	return &routerEnv{c: c, fake: fake, clk: clk, pinger: pinger, root: root}
}

func (e *routerEnv) collect(t *testing.T) []Sample {
	t.Helper()
	out, err := e.c.Collect(context.Background(), 0, nil)
	if err != nil {
		t.Fatalf("Collect: %v", err)
	}
	return out
}

// refresh lets the ubus cache expire and collects again.
func (e *routerEnv) refresh(t *testing.T) []Sample {
	t.Helper()
	e.clk.Advance(routerUbusEvery)
	return e.collect(t)
}

func TestRouterCollectsEverything(t *testing.T) {
	e := newRouterEnv(t, "ubus_list.txt", true, &routerPinger{received: 3, avg: 12 * time.Millisecond})
	if u := e.c.Unsupported(); len(u) != 0 {
		t.Fatalf("Unsupported = %v, want none", u)
	}
	if r := e.c.UnsupportedReason(); r != "" {
		t.Fatalf("UnsupportedReason = %q, want none", r)
	}
	got := e.collect(t)

	want := map[[2]string]float64{
		{metrics.WANUp, "wan"}:                     1,
		{metrics.WANUp, "wan6"}:                    1,
		{metrics.WANMwan3Online, "wan"}:            1,
		{metrics.WANMwan3Online, "wanb"}:           0, // mwan3's view; wanb is no WAN (see below)
		{metrics.WANLatencyMS, "wan:223.5.5.5"}:    12,
		{metrics.WANLossPct, "wan:223.5.5.5"}:      0,
		{metrics.WANLatencyMS, "wan:1.1.1.1"}:      12,
		{metrics.WANLossPct, "wan:1.1.1.1"}:        0,
		{metrics.WiFiClients, "radio0:OpenWrt"}:    2,
		{metrics.WiFiClients, "radio1:OpenWrt_5G"}: 1,
		{metrics.WiFiClients, "radio1:Guest"}:      0,
		{metrics.ConntrackCount, ""}:               345,
		{metrics.ConntrackMax, ""}:                 16384,
		{metrics.DHCPLeases, ""}:                   3,
	}
	for k, v := range want {
		if g := mustFind(t, got, k[0], k[1]); g != v {
			t.Errorf("%s{%s} = %v, want %v", k[0], k[1], g, v)
		}
	}
	if len(got) != len(want) {
		t.Errorf("%d samples, want %d: %v", len(got), len(want), got)
	}
	// Only the WAN that is up and has IPv4 is pinged with the IPv4 targets.
	if calls := e.pinger.sortedCalls(); !reflect.DeepEqual(calls, []string{"eth1>1.1.1.1", "eth1>223.5.5.5"}) {
		t.Errorf("pings = %v", calls)
	}
	// No client identifier from the fixtures may leak into a label.
	for _, s := range got {
		l := strings.ToLower(s.Label)
		for _, bad := range []string{"02:00:5e", "192.0.2.10", "phone-a", "laptop-b"} {
			if strings.Contains(l, bad) {
				t.Errorf("label %q leaks %q", s.Label, bad)
			}
		}
	}
}

func TestRouterUnsupportedOffOpenWrt(t *testing.T) {
	fake := execxtest.New()
	c := newRouter()
	c.preset = &RouterOptions{Runner: fake, Clock: clock.NewFake(time.Unix(0, 0)), Root: t.TempDir()}
	if got := c.Unsupported(); !reflect.DeepEqual(got, metrics.Router()) {
		t.Fatalf("Unsupported = %v, want every router metric", got)
	}
	if r := c.UnsupportedReason(); !strings.Contains(r, "/bin/ubus") {
		t.Fatalf("UnsupportedReason = %q", r)
	}
	out, err := c.Collect(context.Background(), 0, nil)
	if err != nil || len(out) != 0 {
		t.Fatalf("Collect = %v, %v; want nothing", out, err)
	}
	if n := fake.Count("ubus"); n != 0 {
		t.Fatalf("ubus ran %d times without /bin/ubus", n)
	}
}

func TestRouterPartialSupport(t *testing.T) {
	e := newRouterEnv(t, "ubus_list_minimal.txt", false, nil)
	got := append([]string(nil), e.c.Unsupported()...)
	sort.Strings(got)
	want := []string{metrics.ConntrackCount, metrics.ConntrackMax, metrics.DHCPLeases,
		metrics.WANLatencyMS, metrics.WANLossPct, metrics.WANMwan3Online, metrics.WiFiClients}
	sort.Strings(want)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Unsupported = %v, want %v", got, want)
	}
	reason := e.c.UnsupportedReason()
	for _, part := range []string{"ICMP", "mwan3", "nf_conntrack_max", "iwinfo", "dnsmasq"} {
		if !strings.Contains(reason, part) {
			t.Errorf("UnsupportedReason = %q, does not mention %s", reason, part)
		}
	}
	out := e.collect(t)
	if len(out) != 2 || mustFind(t, out, metrics.WANUp, "wan") != 1 || mustFind(t, out, metrics.WANUp, "wan6") != 1 {
		t.Fatalf("samples = %v; want wan.up for wan and wan6 only", out)
	}
	if e.fake.Count("ubus call mwan3") != 0 || e.fake.Count("ubus call network.wireless") != 0 {
		t.Fatal("absent ubus objects must not be called")
	}
}

// rpcd-mod-iwinfo is not a package dependency: without the iwinfo ubus
// object wifi.clients is unsupported even when the wireless stack is present.
func TestRouterWifiNeedsIwinfo(t *testing.T) {
	e := newRouterEnv(t, "ubus_list.txt", true, &routerPinger{received: 3})
	list := strings.Replace(fixture(t, "router/ubus_list.txt"), "iwinfo\n", "", 1)
	if strings.Contains(list, "iwinfo") || !strings.Contains(list, "network.wireless") {
		t.Fatal("fixture edit failed")
	}
	e.fake.Set("ubus list", list, 0)
	if got := e.c.Unsupported(); !reflect.DeepEqual(got, []string{metrics.WiFiClients}) {
		t.Fatalf("Unsupported = %v, want only wifi.clients", got)
	}
	out := e.collect(t)
	for _, s := range out {
		if s.Metric == metrics.WiFiClients {
			t.Fatalf("unexpected sample %v", s)
		}
	}
	if e.fake.Count("ubus call iwinfo") != 0 || e.fake.Count("ubus call network.wireless") != 0 {
		t.Fatal("the wireless stack must not be queried without iwinfo")
	}
}

func TestRouterThrottlesUbus(t *testing.T) {
	e := newRouterEnv(t, "ubus_list.txt", true, &routerPinger{received: 3})
	first := e.collect(t)
	e.clk.Advance(9 * time.Second)
	second := e.collect(t)
	if n := e.fake.Count("ubus call network.interface dump"); n != 1 {
		t.Fatalf("dump ran %d times within 10 seconds, want 1", n)
	}
	if len(second) != len(first) {
		t.Fatalf("cached samples were not replayed: %d vs %d", len(second), len(first))
	}
	e.clk.Advance(time.Second)
	e.collect(t)
	if n := e.fake.Count("ubus call network.interface dump"); n != 2 {
		t.Fatalf("dump ran %d times after 10 seconds, want 2", n)
	}
}

func TestRouterKeepsReportingAWANThatWentDown(t *testing.T) {
	e := newRouterEnv(t, "ubus_list.txt", true, &routerPinger{received: 3})
	e.collect(t)
	down := fixture(t, "router/interface_dump_wan6_down.json")
	e.fake.Set("ubus call network.interface dump", down, 0)
	out := e.refresh(t)
	if v := mustFind(t, out, metrics.WANUp, "wan6"); v != 0 {
		t.Fatalf("wan.up{wan6} = %v, want 0 after it lost its default route", v)
	}
	if v := mustFind(t, out, metrics.WANUp, "wan"); v != 1 {
		t.Fatalf("wan.up{wan} = %v", v)
	}

	// Taken down on purpose (ifdown clears autostart): no longer reported,
	// so the "WAN down" rule does not fire for it.
	const pending = `"interface": "wan6", "up": false, "pending": true, "available": true, "autostart": true`
	if !strings.Contains(down, pending) {
		t.Fatal("fixture edit failed")
	}
	e.fake.Set("ubus call network.interface dump", strings.Replace(down, pending,
		`"interface": "wan6", "up": false, "pending": false, "available": true, "autostart": false`, 1), 0)
	out = e.refresh(t)
	if _, ok := find(out, metrics.WANUp, "wan6"); ok {
		t.Fatal("wan.up reported for a WAN that was taken down on purpose")
	}
	// Brought up again (ifup): reported again, without a new default route
	// needed first.
	e.fake.Set("ubus call network.interface dump", down, 0)
	if v := mustFind(t, e.refresh(t), metrics.WANUp, "wan6"); v != 0 {
		t.Fatalf("wan.up{wan6} = %v after ifup, want 0 until it is up", v)
	}
}

// wanb is managed by mwan3 but has never carried a default route: a cold
// backup is no WAN and must not fire the seeded critical "WAN down" rule.
// Once it has been up with a default route it is one.
func TestRouterIgnoresAColdBackupWAN(t *testing.T) {
	e := newRouterEnv(t, "ubus_list.txt", true, &routerPinger{received: 3})
	out := e.collect(t)
	if _, ok := find(out, metrics.WANUp, "wanb"); ok {
		t.Fatal("wan.up reported for a backup that never carried a default route")
	}
	if v := mustFind(t, out, metrics.WANMwan3Online, "wanb"); v != 0 {
		t.Fatalf("wan.mwan3_online{wanb} = %v, want mwan3's offline", v)
	}

	dump := fixture(t, "router/interface_dump.json")
	const cold = `"interface": "wanb", "up": false, "pending": false, "available": true, "autostart": true, "dynamic": false,
			"proto": "dhcp", "device": "eth2", "data": {}`
	if !strings.Contains(dump, cold) {
		t.Fatal("fixture edit failed")
	}
	e.fake.Set("ubus call network.interface dump", strings.Replace(dump, cold,
		`"interface": "wanb", "up": true, "autostart": true, "l3_device": "eth2", "device": "eth2",
			"ipv4-address": [{"address": "198.51.100.7", "mask": 24}],
			"route": [{"target": "0.0.0.0", "mask": 0, "nexthop": "198.51.100.1"}]`, 1), 0)
	out = e.refresh(t)
	if v := mustFind(t, out, metrics.WANUp, "wanb"); v != 1 {
		t.Fatalf("wan.up{wanb} = %v once it carried a default route", v)
	}
	calls := strings.Join(e.pinger.sortedCalls(), " ")
	if !strings.Contains(calls, "eth2>1.1.1.1") || !strings.Contains(calls, "eth2>223.5.5.5") {
		t.Fatalf("pings = %v; want both targets through eth2", calls)
	}
	// It fails: now it is a WAN that went down.
	e.fake.Set("ubus call network.interface dump", dump, 0)
	if v := mustFind(t, e.refresh(t), metrics.WANUp, "wanb"); v != 0 {
		t.Fatalf("wan.up{wanb} = %v after it went down, want 0", v)
	}
}

func TestRouterReportsLossWithoutReplies(t *testing.T) {
	e := newRouterEnv(t, "ubus_list.txt", true, &routerPinger{received: 0})
	out := e.collect(t)
	if v := mustFind(t, out, metrics.WANLossPct, "wan:223.5.5.5"); v != 100 {
		t.Fatalf("loss = %v, want 100", v)
	}
	if _, ok := find(out, metrics.WANLatencyMS, "wan:223.5.5.5"); ok {
		t.Fatal("no latency sample without replies")
	}
}

func TestRouterUbusFailure(t *testing.T) {
	e := newRouterEnv(t, "ubus_list.txt", true, &routerPinger{received: 3})
	e.fake.Set("ubus call network.interface dump", "", 4) // ubus: "Command failed: Not found"
	out, err := e.c.Collect(context.Background(), 0, nil)
	if err == nil {
		t.Fatal("a failing ubus call must be reported")
	}
	if _, ok := find(out, metrics.WANUp, "wan"); ok {
		t.Fatal("no WAN state without an interface dump")
	}
	if mustFind(t, out, metrics.ConntrackCount, "") != 345 || mustFind(t, out, metrics.WANMwan3Online, "wan") != 1 {
		t.Fatal("other sources must still be reported")
	}
}

// dumpJSON builds a network.interface dump of n WANs wan0..wan<n-1>, each up
// with an IPv4 default route on device eth<i>.
func dumpJSON(n int) string {
	type route struct {
		Target string `json:"target"`
		Mask   int    `json:"mask"`
	}
	type iface struct {
		Name      string              `json:"interface"`
		Up        bool                `json:"up"`
		Autostart bool                `json:"autostart"`
		L3Device  string              `json:"l3_device"`
		IPv4      []map[string]string `json:"ipv4-address"`
		Routes    []route             `json:"route"`
	}
	var doc struct {
		Interface []iface `json:"interface"`
	}
	for i := range n {
		doc.Interface = append(doc.Interface, iface{
			Name: fmt.Sprintf("wan%d", i), Up: true, Autostart: true, L3Device: fmt.Sprintf("eth%d", i),
			IPv4:   []map[string]string{{"address": fmt.Sprintf("198.51.100.%d", i+1)}},
			Routes: []route{{Target: "0.0.0.0"}},
		})
	}
	b, _ := json.Marshal(doc)
	return string(b)
}

func TestRouterCapsWANsJobsAndAccessPoints(t *testing.T) {
	e := newRouterEnv(t, "ubus_list.txt", true, &routerPinger{received: 3})
	e.c.preset.Targets = []netip.Addr{
		netip.MustParseAddr("192.0.2.1"), netip.MustParseAddr("192.0.2.2"),
		netip.MustParseAddr("192.0.2.3"), netip.MustParseAddr("192.0.2.4"),
	}
	e.fake.Set("ubus call network.interface dump", dumpJSON(12), 0)

	// 20 access points with long SSIDs on one radio.
	type ap struct {
		Ifname string            `json:"ifname"`
		Config map[string]string `json:"config"`
	}
	var aps []ap
	for i := range 20 {
		dev := fmt.Sprintf("phy0-ap%d", i)
		aps = append(aps, ap{Ifname: dev, Config: map[string]string{"mode": "ap", "ssid": fmt.Sprintf("%02d%s", i, strings.Repeat("s", 200))}})
		e.fake.Set(`ubus call iwinfo assoclist {"device":"`+dev+`"}`, `{"results": [{}]}`, 0)
	}
	wireless, _ := json.Marshal(map[string]any{"radio0": map[string]any{"interfaces": aps}})
	e.fake.Set("ubus call network.wireless status", string(wireless), 0)

	out := e.collect(t)
	var wans, wifi int
	for _, s := range out {
		switch s.Metric {
		case metrics.WANUp:
			wans++
		case metrics.WiFiClients:
			wifi++
			if n := len([]rune(s.Label)); n > metrics.MaxLabelLen {
				t.Errorf("label of %d characters", n)
			}
		}
	}
	if wans != routerMaxWANs {
		t.Errorf("%d WANs reported, want at most %d", wans, routerMaxWANs)
	}
	if wifi != routerMaxAPs || e.fake.Count("ubus call iwinfo assoclist") != routerMaxAPs {
		t.Errorf("%d Wi-Fi series from %d assoclist calls, want %d", wifi, e.fake.Count("ubus call iwinfo assoclist"), routerMaxAPs)
	}
	if n := len(e.pinger.sortedCalls()); n != routerMaxPingJobs {
		t.Errorf("%d pings in one round, want %d (8 WANs x 4 targets capped)", n, routerMaxPingJobs)
	}
}

func TestRouterReadsAtMostOneMiBOfLeases(t *testing.T) {
	e := newRouterEnv(t, "ubus_list.txt", true, &routerPinger{received: 3})
	line := "1790086400 02:00:5e:10:00:01 192.0.2.100 phone-a *\n"
	n := routerMaxLeaseFile/len(line) + 100
	writeRootFile(t, e.root, "tmp/dhcp.leases", strings.Repeat(line, n))
	got := mustFind(t, e.collect(t), metrics.DHCPLeases, "")
	if got >= float64(n) || got < float64(routerMaxLeaseFile/len(line)) {
		t.Fatalf("dhcp.leases = %v from %d lines; want the lines of the first MiB", got, n)
	}
}

func TestRouterRegistryEntryIsTheCollector(t *testing.T) {
	if _, ok := registered("all")["router"].(*routerCollector); !ok {
		t.Fatalf("router is %T, want *routerCollector", registered("all")["router"])
	}
}

// dumpOf builds a network.interface dump from "name:up:autostart:route"
// entries; route adds an IPv4 default route and address.
func dumpOf(t *testing.T, specs ...string) string {
	t.Helper()
	type route struct {
		Target string `json:"target"`
		Mask   int    `json:"mask"`
	}
	var doc struct {
		Interface []map[string]any `json:"interface"`
	}
	for i, spec := range specs {
		var name string
		var up, auto, rt bool
		if _, err := fmt.Sscanf(strings.ReplaceAll(spec, ":", " "), "%s %t %t %t", &name, &up, &auto, &rt); err != nil {
			t.Fatalf("spec %q: %v", spec, err)
		}
		dev := fmt.Sprintf("eth%d", i)
		iface := map[string]any{"interface": name, "up": up, "autostart": auto, "device": dev}
		if up {
			iface["l3_device"] = dev
		}
		if rt {
			iface["ipv4-address"] = []map[string]any{{"address": fmt.Sprintf("198.51.100.%d", i+1), "mask": 24}}
			iface["route"] = []route{{Target: "0.0.0.0"}}
		}
		doc.Interface = append(doc.Interface, iface)
	}
	b, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// Decision P3-q: an uplink that is already down when the agent starts (an
// ISP outage and a reboot) is reported through the interface named "wan".
func TestRouterReportsAWANThatIsDownAtStart(t *testing.T) {
	e := newRouterEnv(t, "ubus_list.txt", true, &routerPinger{received: 3})
	e.fake.Set("ubus call network.interface dump", dumpOf(t, "lan:true:true:false", "wan:false:true:false", "wanb:false:true:false"), 0)
	out := e.collect(t)
	if v := mustFind(t, out, metrics.WANUp, "wan"); v != 0 {
		t.Fatalf("wan.up{wan} = %v, want 0 while the uplink is down at start", v)
	}
	if _, ok := find(out, metrics.WANUp, "wanb"); ok {
		t.Fatal("only the interface named wan stands in before any default route")
	}
	if n := len(e.pinger.sortedCalls()); n != 0 {
		t.Fatalf("%d pings through a WAN that is down", n)
	}
	// It comes up and is a WAN from now on; when it fails again it is 0.
	e.fake.Set("ubus call network.interface dump", dumpOf(t, "lan:true:true:false", "wan:true:true:true", "wanb:false:true:false"), 0)
	if v := mustFind(t, e.refresh(t), metrics.WANUp, "wan"); v != 1 {
		t.Fatalf("wan.up{wan} = %v once it is up", v)
	}
	e.fake.Set("ubus call network.interface dump", dumpOf(t, "lan:true:true:false", "wan:false:true:false", "wanb:false:true:false"), 0)
	if v := mustFind(t, e.refresh(t), metrics.WANUp, "wan"); v != 0 {
		t.Fatalf("wan.up{wan} = %v after it failed", v)
	}
}

func TestRouterWANFallbackStaysQuiet(t *testing.T) {
	cases := map[string]string{
		// A router run as an access point: lan carries the default route,
		// the WAN port is unused.
		"access point": dumpOf(t, "lan:true:true:true", "wan:false:true:false"),
		// The uplink was taken down on purpose.
		"ifdown": dumpOf(t, "lan:true:true:false", "wan:false:false:false"),
	}
	for name, dump := range cases {
		e := newRouterEnv(t, "ubus_list.txt", true, &routerPinger{received: 3})
		e.fake.Set("ubus call network.interface dump", dump, 0)
		if _, ok := find(e.collect(t), metrics.WANUp, "wan"); ok {
			t.Errorf("%s: wan.up{wan} reported", name)
		}
	}
}

func TestRouterKeepsPingJobsWhenTheDumpFails(t *testing.T) {
	e := newRouterEnv(t, "ubus_list.txt", true, &routerPinger{received: 3})
	e.collect(t)
	e.fake.Set("ubus call network.interface dump", "", 4)
	e.clk.Advance(routerUbusEvery)
	out, err := e.c.Collect(context.Background(), 0, nil)
	if err == nil {
		t.Fatal("the failed dump must be reported")
	}
	if n := len(e.pinger.sortedCalls()); n != 4 {
		t.Fatalf("%d pings after a failed dump, want 4: the previous jobs are kept", n)
	}
	if _, ok := find(out, metrics.WANLossPct, "wan:223.5.5.5"); !ok {
		t.Fatal("the WAN probe results must not disappear with a failed dump")
	}
}

// A failed "ubus list" at start (ubusd restarting) is retried with a
// doubling backoff on the collector's clock.
func TestRouterRetriesUbusList(t *testing.T) {
	e := newRouterEnv(t, "ubus_list.txt", true, &routerPinger{received: 3})
	e.fake.Set("ubus list", "", 1)
	u := append([]string(nil), e.c.Unsupported()...)
	sort.Strings(u)
	if want := []string{metrics.WANMwan3Online, metrics.WiFiClients}; !reflect.DeepEqual(u, want) {
		t.Fatalf("Unsupported = %v, want %v", u, want)
	}
	if r := e.c.UnsupportedReason(); !strings.Contains(r, "retrying") {
		t.Fatalf("UnsupportedReason = %q", r)
	}
	e.c.Collect(context.Background(), 0, nil)
	e.clk.Advance(routerListRetryMin) // first retry, fails again: next in 20 s
	e.c.Collect(context.Background(), 0, nil)
	if n := e.fake.Count("ubus list"); n != 2 {
		t.Fatalf("ubus list ran %d times, want 2", n)
	}
	e.fake.Set("ubus list", fixture(t, "router/ubus_list.txt"), 0)
	e.clk.Advance(routerUbusEvery)
	e.c.Collect(context.Background(), 0, nil)
	if n := e.fake.Count("ubus list"); n != 2 {
		t.Fatalf("ubus list ran %d times before the backoff ended, want 2", n)
	}
	e.clk.Advance(routerUbusEvery)
	out := e.collect(t)
	if n := e.fake.Count("ubus list"); n != 3 {
		t.Fatalf("ubus list ran %d times, want 3", n)
	}
	if u := e.c.Unsupported(); len(u) != 0 {
		t.Fatalf("Unsupported = %v after a successful list", u)
	}
	if _, ok := find(out, metrics.WANMwan3Online, "wan"); !ok {
		t.Fatal("mwan3 is used once the list worked")
	}
}

func TestRouterMakesThePingerOnlyOnARouter(t *testing.T) {
	made := 0
	newPinger := func() wanping.Pinger { made++; return &routerPinger{received: 3} }
	c := newRouter()
	c.preset = &RouterOptions{Runner: execxtest.New(), Clock: clock.NewFake(time.Unix(0, 0)), Root: t.TempDir(), NewPinger: newPinger,
		Targets: []netip.Addr{netip.MustParseAddr("192.0.2.1")}}
	c.Unsupported()
	if made != 0 {
		t.Fatal("ICMP sockets were tried on a host without /bin/ubus")
	}
	e := newRouterEnv(t, "ubus_list.txt", true, nil)
	e.c.preset.NewPinger = newPinger
	if u := e.c.Unsupported(); len(u) != 0 || made != 1 {
		t.Fatalf("Unsupported = %v after %d pingers made, want none and 1", u, made)
	}
}

// The background probe loop is started through Options.Go, so the agent
// can wait for it at shutdown, and ends with Options.Context.
func TestRouterRunsTheProbeLoopThroughGo(t *testing.T) {
	e := newRouterEnv(t, "ubus_list.txt", true, &routerPinger{received: 3})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	e.c.preset.Inline = false
	e.c.preset.Context = ctx
	e.c.preset.Go = func(f func()) {
		go func() {
			defer close(done)
			f()
		}()
	}
	e.c.Unsupported()
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second): // only fails a stuck test
		t.Fatal("the probe loop did not end with its context")
	}
}
