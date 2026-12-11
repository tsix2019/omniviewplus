package attention

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/clock"
)

type fakeSource struct {
	devices []store.Device
	latest  map[string][]store.Latest
	series  []store.SeriesData
	probes  []store.ExpiryProbe
	alerts  []store.OpenAlert
	online  map[int64]bool // devices with a connected agent

	listCalls    int
	rangeFrom    int64
	rangeTo      int64
	rangeMetrics []string
	rangeDevices []int64
}

func newFake() *fakeSource {
	return &fakeSource{latest: map[string][]store.Latest{}, online: map[int64]bool{}}
}

func (f *fakeSource) isOnline(deviceID int64) bool { return f.online[deviceID] }

// newService builds the service under test with hub version 0.4.0 and the
// fake's connection state.
func newService(f *fakeSource, clk clock.Clock) *Service { return New(f, clk, "0.4.0", f.isOnline) }

func (f *fakeSource) set(deviceID int64, metric, label string, ts int64, v float64) {
	key := fmt.Sprintf("%d|%s", deviceID, metric)
	f.latest[key] = append(f.latest[key], store.Latest{Metric: metric, Label: label, TS: ts, Value: v})
}

func (f *fakeSource) ListDevices(context.Context) ([]store.Device, error) {
	f.listCalls++
	return f.devices, nil
}
func (f *fakeSource) LatestLabels(deviceID int64, metric string) []store.Latest {
	return f.latest[fmt.Sprintf("%d|%s", deviceID, metric)]
}
func (f *fakeSource) QueryRange(_ context.Context, deviceIDs []int64, metrics []string, _ *string, fromMS, toMS int64) ([]store.SeriesData, error) {
	f.rangeDevices, f.rangeMetrics, f.rangeFrom, f.rangeTo = deviceIDs, metrics, fromMS, toMS
	return f.series, nil
}
func (f *fakeSource) ListExpiryProbes(context.Context) ([]store.ExpiryProbe, error) {
	return f.probes, nil
}
func (f *fakeSource) ListUnackedFiringAlerts(context.Context) ([]store.OpenAlert, error) {
	return f.alerts, nil
}

func summarize(items []Item) []string {
	out := make([]string, len(items))
	for i, it := range items {
		out[i] = it.Kind + "|" + it.Severity + "|" + it.Title
	}
	return out
}

func TestItemsBySource(t *testing.T) {
	nowMS := testNow.UnixMilli()
	const minute = int64(60_000)
	const hour = 60 * minute
	// healthy returns an online, up-to-date device that produces no item.
	healthy := func() store.Device {
		return store.Device{ID: 1, Name: "web-1", LastSeen: nowMS, AgentVersion: "0.4.0"}
	}
	disk := func(atNow, perDay float64, n int) []store.SeriesData {
		return []store.SeriesData{{DeviceID: 1, Metric: "disk.usage", Label: "/data", Points: hourly(n, nowMS, atNow, perDay, 0)}}
	}

	cases := []struct {
		name  string
		setup func(f *fakeSource)
		want  []string
	}{
		{"healthy device produces nothing", func(f *fakeSource) {}, nil},

		{"disk fills in 10 days", func(f *fakeSource) { f.series = disk(90, 1, 168) },
			[]string{"disk_forecast|warning|web-1: /data"}},
		{"disk fills in 2 days", func(f *fakeSource) { f.series = disk(98, 1, 168) },
			[]string{"disk_forecast|critical|web-1: /data"}},
		{"disk fills in 13.5 days", func(f *fakeSource) { f.series = disk(86.5, 1, 168) },
			[]string{"disk_forecast|warning|web-1: /data"}},
		{"disk fills in 15 days", func(f *fakeSource) { f.series = disk(85, 1, 168) }, nil},
		{"disk with too few points", func(f *fakeSource) { f.series = disk(98, 1, 47) }, nil},
		// A7-3: a series that stopped more than 24 hours ago is not
		// extrapolated to now, however steep it was.
		{"disk series that stopped 26 hours ago", func(f *fakeSource) {
			f.series = []store.SeriesData{{DeviceID: 1, Metric: "disk.usage", Label: "/data", Points: hourly(168, nowMS-25*hour, 98, 1, 0)}}
		}, nil},
		{"disk series whose newest point is 24 hours old", func(f *fakeSource) {
			f.series = []store.SeriesData{{DeviceID: 1, Metric: "disk.usage", Label: "/data", Points: hourly(168, nowMS-23*hour, 90, 1, 0)}}
		}, []string{"disk_forecast|warning|web-1: /data"}},

		{"certificate with 12 days left", func(f *fakeSource) {
			f.probes = []store.ExpiryProbe{{ID: 3, DeviceID: 1, Name: "api cert", Kind: "tls", DaysLeft: 12}}
		}, []string{"cert_expiring|warning|api cert"}},
		{"certificate with 3 days left", func(f *fakeSource) {
			f.probes = []store.ExpiryProbe{{ID: 3, DeviceID: 1, Name: "api cert", Kind: "tls", DaysLeft: 3}}
		}, []string{"cert_expiring|critical|api cert"}},
		{"certificate with 30 days left", func(f *fakeSource) {
			f.probes = []store.ExpiryProbe{{ID: 3, DeviceID: 1, Name: "api cert", Kind: "tls", DaysLeft: 30}}
		}, nil},
		{"domain with 20 days left", func(f *fakeSource) {
			f.probes = []store.ExpiryProbe{{ID: 4, Name: "example.test", Kind: "domain", DaysLeft: 20}}
		}, []string{"domain_expiring|warning|example.test"}},

		{"smart health failed", func(f *fakeSource) { f.set(1, "smart.health", "sda", nowMS, 0) },
			[]string{"smart_warning|critical|web-1: sda"}},
		{"smart healthy", func(f *fakeSource) {
			f.set(1, "smart.health", "sda", nowMS, 1)
			f.set(1, "smart.reallocated", "sda", nowMS, 0)
			f.set(1, "smart.wear_pct", "sda", nowMS, 80)
		}, nil},
		{"smart reallocated sectors", func(f *fakeSource) { f.set(1, "smart.reallocated", "sda", nowMS, 8) },
			[]string{"smart_warning|warning|web-1: sda"}},
		{"smart pending sectors", func(f *fakeSource) { f.set(1, "smart.pending", "sdb", nowMS, 1) },
			[]string{"smart_warning|warning|web-1: sdb"}},
		{"smart media errors", func(f *fakeSource) { f.set(1, "smart.media_errors", "nvme0", nowMS, 2) },
			[]string{"smart_warning|warning|web-1: nvme0"}},
		{"smart wear above 80", func(f *fakeSource) { f.set(1, "smart.wear_pct", "nvme0", nowMS, 81) },
			[]string{"smart_warning|warning|web-1: nvme0"}},
		{"several smart findings on one disk make one item", func(f *fakeSource) {
			f.set(1, "smart.health", "sda", nowMS, 0)
			f.set(1, "smart.reallocated", "sda", nowMS, 8)
			f.set(1, "smart.pending", "sda", nowMS, 2)
		}, []string{"smart_warning|critical|web-1: sda"}},

		{"pool degraded", func(f *fakeSource) { f.set(1, "pool.health", "zfs:tank", nowMS, 1) },
			[]string{"pool_degraded|critical|web-1: zfs:tank"}},
		{"pool healthy", func(f *fakeSource) { f.set(1, "pool.health", "zfs:tank", nowMS, 0) }, nil},
		{"stale pool value is ignored", func(f *fakeSource) { f.set(1, "pool.health", "zfs:tank", nowMS-25*hour, 2) }, nil},

		{"offline for 6 minutes", func(f *fakeSource) { f.online[1] = false; f.devices[0].LastSeen = nowMS - 6*minute },
			[]string{"agent_offline|critical|web-1"}},
		{"offline for 4 minutes", func(f *fakeSource) { f.online[1] = false; f.devices[0].LastSeen = nowMS - 4*minute }, nil},
		{"never connected", func(f *fakeSource) { f.online[1] = false; f.devices[0].LastSeen = 0 }, nil},
		// A connected agent on a 300 s report interval last reported up to
		// 5 minutes ago; it must not flap into agent_offline (A7-2).
		{"connected agent with an old last report is not offline", func(f *fakeSource) { f.devices[0].LastSeen = nowMS - 6*minute }, nil},

		{"agent older than hub", func(f *fakeSource) { f.devices[0].AgentVersion = "0.3.2" },
			[]string{"agent_outdated|info|web-1"}},
		{"agent newer than hub", func(f *fakeSource) { f.devices[0].AgentVersion = "0.5.0" }, nil},
		{"agent with a development version", func(f *fakeSource) { f.devices[0].AgentVersion = "dev" }, nil},
		{"agent version unknown", func(f *fakeSource) { f.devices[0].AgentVersion = "" }, nil},

		{"traffic at 85 percent", func(f *fakeSource) { f.set(1, "traffic.quota_pct", "", nowMS, 85) },
			[]string{"traffic_high|warning|web-1"}},
		{"traffic at 96 percent", func(f *fakeSource) { f.set(1, "traffic.quota_pct", "", nowMS, 96) },
			[]string{"traffic_high|critical|web-1"}},
		{"traffic at 80 percent", func(f *fakeSource) { f.set(1, "traffic.quota_pct", "", nowMS, 80) }, nil},
		// The hub's traffic ledger rewrites traffic.quota_pct every minute
		// while a plan has a quota; a value it stopped refreshing belongs to
		// a deleted plan or a removed quota.
		{"traffic refreshed 10 minutes ago", func(f *fakeSource) { f.set(1, "traffic.quota_pct", "", nowMS-10*minute, 96) },
			[]string{"traffic_high|critical|web-1"}},
		{"traffic no longer refreshed", func(f *fakeSource) { f.set(1, "traffic.quota_pct", "", nowMS-11*minute, 96) }, nil},

		{"package updates", func(f *fakeSource) { f.set(1, "pkg.updates", "", nowMS, 5) },
			[]string{"pkg_updates|info|web-1"}},
		{"no package updates", func(f *fakeSource) { f.set(1, "pkg.updates", "", nowMS, 0) }, nil},

		{"unacknowledged firing alert", func(f *fakeSource) {
			f.alerts = []store.OpenAlert{{ID: 9, DeviceID: 1, Severity: "critical", Title: "CPU high", Detail: "cpu.usage 97"}}
		}, []string{"firing_alert|critical|CPU high"}},
		{"alert with an unknown severity is a warning", func(f *fakeSource) {
			f.alerts = []store.OpenAlert{{ID: 9, DeviceID: 1, Severity: "weird", Title: "Odd"}}
		}, []string{"firing_alert|warning|Odd"}},
		{"alert of a hub-run probe has no device", func(f *fakeSource) {
			f.alerts = []store.OpenAlert{{ID: 9, Severity: "critical", Title: "example.test down"}}
		}, []string{"firing_alert|critical|example.test down"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFake()
			f.devices = []store.Device{healthy()}
			f.online[1] = true
			tc.setup(f)
			items, _, err := newService(f, clock.NewFake(testNow)).Items(context.Background())
			if err != nil {
				t.Fatalf("Items: %v", err)
			}
			if got := summarize(items); !slices.Equal(got, tc.want) {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
}

func TestItemFields(t *testing.T) {
	nowMS := testNow.UnixMilli()
	f := newFake()
	f.devices = []store.Device{{ID: 7, Name: "nas", LastSeen: nowMS - 10*60_000, AgentVersion: "0.4.0"}}
	f.series = []store.SeriesData{{DeviceID: 7, Metric: "disk.usage", Label: "/", Points: hourly(168, nowMS, 90, 2, 0)}}
	f.probes = []store.ExpiryProbe{{ID: 4, Name: "example.test", Kind: "domain", DaysLeft: 20.5}}
	v := 97.0
	f.alerts = []store.OpenAlert{{ID: 9, Severity: "warning", Title: "Hub probe failed", Detail: "timeout", Value: &v}}

	items, at, err := newService(f, clock.NewFake(testNow)).Items(context.Background())
	if err != nil {
		t.Fatalf("Items: %v", err)
	}
	if at != nowMS {
		t.Errorf("generatedAt = %d, want %d", at, nowMS)
	}
	byKind := map[string]Item{}
	for _, it := range items {
		byKind[it.Kind] = it
	}

	d := byKind["disk_forecast"]
	if d.DeviceID == nil || *d.DeviceID != 7 || d.Value == nil || *d.Value != 5 || d.Link != "/devices/7" {
		t.Errorf("disk_forecast: %+v", d)
	}
	o := byKind["agent_offline"]
	if o.DeviceID == nil || *o.DeviceID != 7 || o.Value == nil || *o.Value != 10 || o.Link != "/devices/7" {
		t.Errorf("agent_offline: %+v", o)
	}
	p := byKind["domain_expiring"]
	if p.DeviceID != nil || p.Value == nil || *p.Value != 20.5 || p.Link != "/probes" {
		t.Errorf("domain_expiring: %+v", p)
	}
	a := byKind["firing_alert"]
	if a.DeviceID != nil || a.Value == nil || *a.Value != 97 || a.Detail != "timeout" || a.Link != "/alerts" {
		t.Errorf("firing_alert: %+v", a)
	}

	if !slices.Equal(f.rangeMetrics, []string{"disk.usage"}) || !slices.Equal(f.rangeDevices, []int64{7}) {
		t.Errorf("QueryRange called with metrics %v devices %v", f.rangeMetrics, f.rangeDevices)
	}
	if f.rangeTo != nowMS || f.rangeTo-f.rangeFrom != (7*24*time.Hour).Milliseconds() {
		t.Errorf("QueryRange window = [%d, %d], want the 7 days ending now", f.rangeFrom, f.rangeTo)
	}
}

func TestItemsOrder(t *testing.T) {
	nowMS := testNow.UnixMilli()
	f := newFake()
	f.devices = []store.Device{
		{ID: 2, Name: "b", LastSeen: nowMS, AgentVersion: "0.4.0"},
		{ID: 1, Name: "a", LastSeen: nowMS - 10*60_000, AgentVersion: "0.3.0"},
	}
	f.set(2, "pkg.updates", "", nowMS, 3)
	f.set(2, "traffic.quota_pct", "", nowMS, 85)
	f.set(1, "pool.health", "zfs:tank", nowMS, 1)
	f.set(2, "pool.health", "zfs:tank", nowMS, 2)
	f.probes = []store.ExpiryProbe{{ID: 3, DeviceID: 1, Name: "cert", Kind: "tls", DaysLeft: 12}}
	f.alerts = []store.OpenAlert{{ID: 9, DeviceID: 1, Severity: "info", Title: "Note"}}

	items, _, err := newService(f, clock.NewFake(testNow)).Items(context.Background())
	if err != nil {
		t.Fatalf("Items: %v", err)
	}
	want := []string{
		"pool_degraded|critical|a: zfs:tank",
		"pool_degraded|critical|b: zfs:tank",
		"agent_offline|critical|a",
		"cert_expiring|warning|cert",
		"traffic_high|warning|b",
		"agent_outdated|info|a",
		"pkg_updates|info|b",
		"firing_alert|info|Note",
	}
	if got := summarize(items); !slices.Equal(got, want) {
		t.Fatalf("got  %v\nwant %v", got, want)
	}
}

func TestItemsCachedFor60Seconds(t *testing.T) {
	f := newFake()
	clk := clock.NewFake(testNow)
	svc := newService(f, clk)
	ctx := context.Background()

	_, first, _ := svc.Items(ctx)
	clk.Advance(59 * time.Second)
	_, second, _ := svc.Items(ctx)
	if f.listCalls != 1 || second != first {
		t.Fatalf("after 59s: %d computations, generatedAt %d vs %d; want the cached list", f.listCalls, second, first)
	}
	clk.Advance(1 * time.Second)
	_, third, _ := svc.Items(ctx)
	if f.listCalls != 2 || third != first+60_000 {
		t.Fatalf("after 60s: %d computations, generatedAt %d; want a fresh list", f.listCalls, third)
	}
}

func TestItemsConcurrentCallersShareOneComputation(t *testing.T) {
	f := newFake()
	svc := newService(f, clock.NewFake(testNow))
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			if _, _, err := svc.Items(context.Background()); err != nil {
				t.Errorf("Items: %v", err)
			}
		})
	}
	wg.Wait()
	if f.listCalls != 1 {
		t.Fatalf("%d computations, want 1", f.listCalls)
	}
}

func TestItemsNeverNil(t *testing.T) {
	items, _, err := newService(newFake(), clock.NewFake(testNow)).Items(context.Background())
	if err != nil || items == nil || len(items) != 0 {
		t.Fatalf("items = %#v, err = %v; want an empty non-nil slice", items, err)
	}
}

// Without a connection check (nil online func) only last_seen decides.
func TestOfflineWithoutConnectionState(t *testing.T) {
	nowMS := testNow.UnixMilli()
	f := newFake()
	f.devices = []store.Device{{ID: 1, Name: "web-1", LastSeen: nowMS - 6*60_000, AgentVersion: "0.4.0"}}
	items, _, err := New(f, clock.NewFake(testNow), "0.4.0", nil).Items(context.Background())
	if err != nil {
		t.Fatalf("Items: %v", err)
	}
	if got, want := summarize(items), []string{"agent_offline|critical|web-1"}; !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

// Decision D2: names and details shown in items carry no control or bidi
// characters, whatever the source stored.
func TestItemTextIsCleaned(t *testing.T) {
	nowMS := testNow.UnixMilli()
	f := newFake()
	f.devices = []store.Device{{ID: 1, Name: "web\u202E-1\x07", LastSeen: nowMS, AgentVersion: "0.4.0"}}
	f.online[1] = true
	f.set(1, "pool.health", "zfs:\u2066tank", nowMS, 1)
	f.probes = []store.ExpiryProbe{{ID: 3, Name: "api\u202E cert\x00", Kind: "tls", DaysLeft: 3}}
	f.alerts = []store.OpenAlert{{ID: 9, Severity: "warning", Title: " CPU\u202E high", Detail: "line 1\nline 2\u2067"}}

	items, _, err := newService(f, clock.NewFake(testNow)).Items(context.Background())
	if err != nil {
		t.Fatalf("Items: %v", err)
	}
	want := []string{
		"cert_expiring|critical|api cert",
		"pool_degraded|critical|web-1: zfs:tank",
		"firing_alert|warning|CPU high",
	}
	if got := summarize(items); !slices.Equal(got, want) {
		t.Fatalf("got  %v\nwant %v", got, want)
	}
	if d := items[2].Detail; d != "line 1 line 2" {
		t.Errorf("alert detail = %q, want %q", d, "line 1 line 2")
	}
}

// The list is the same for every caller: Items takes no principal, and
// everything in it (device, probe and alert names) is visible to viewers
// and read-only tokens elsewhere, so one shared cache cannot leak across
// roles.
func TestItemsFromStore(t *testing.T) {
	ctx := context.Background()
	nowMS := testNow.UnixMilli()
	const hour = int64(3_600_000)
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "ovp.db"), clock.NewFake(testNow))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	exec := func(query string, args ...any) {
		t.Helper()
		if err := st.Write(ctx, func(tx *sql.Tx) error {
			_, err := tx.ExecContext(ctx, query, args...)
			return err
		}); err != nil {
			t.Fatalf("exec %q: %v", query, err)
		}
	}
	exec(`INSERT INTO devices(id, name, token_hash, last_seen, agent_version, created_at) VALUES (1, 'web-1', 'h1', ?, '0.4.0', 1)`, nowMS)
	// A hub-run domain probe has no device.
	exec(`INSERT INTO probes(id, device_id, name, kind, target, runner, enabled, last_value, created_at) VALUES
		(2, NULL, 'example.test', 'domain', 'example.test', 'hub', 1, 5, 1)`)
	exec(`INSERT INTO alerts(id, rule_id, device_id, key, kind, severity, title, detail, value, fired_at, acked_by, acked_at, escalated_at) VALUES
		(1, NULL, NULL, 'probe:2', 'probe',  'critical', 'example.test failing', 'timeout', NULL, ?, '',      NULL, ?),
		(2, 7,    1,    'rule:7',  'metric', 'warning',  'CPU high',             'acked',   91,   ?, 'alice', ?,    NULL)`,
		nowMS-2*hour, nowMS-hour, nowMS-2*hour, nowMS-hour)
	// traffic.quota_pct as the traffic ledger writes it.
	st.AppendSamples([]store.SamplePoint{{DeviceID: 1, Metric: "traffic.quota_pct", TS: nowMS, Value: 97}})
	if err := st.Flush(ctx); err != nil {
		t.Fatalf("flush: %v", err)
	}

	items, _, err := New(st, clock.NewFake(testNow), "0.4.0", func(int64) bool { return true }).Items(ctx)
	if err != nil {
		t.Fatalf("Items: %v", err)
	}
	want := []string{
		"domain_expiring|critical|example.test",
		"traffic_high|critical|web-1",
		// Escalated but unacknowledged: still listed, at its own severity.
		"firing_alert|critical|example.test failing",
	}
	if got := summarize(items); !slices.Equal(got, want) {
		t.Fatalf("got  %v\nwant %v", got, want)
	}
	if items[0].DeviceID != nil || items[2].DeviceID != nil {
		t.Errorf("hub probe items carry a device: %+v / %+v", items[0], items[2])
	}
	if items[1].DeviceID == nil || *items[1].DeviceID != 1 || items[1].Value == nil || *items[1].Value != 97 {
		t.Errorf("traffic_high: %+v", items[1])
	}
}
