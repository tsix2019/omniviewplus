package api

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"testing"

	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/ingest"
	"github.com/tsix2019/omniviewplus/hub/store"
)

// addDevice creates a device directly in the store.
func (e *env) addDevice(t *testing.T, name, group string) int64 {
	t.Helper()
	_, hash := ingest.NewToken("ovp_dev_")
	id, err := e.st.CreateDevice(context.Background(), name, group, hash, "")
	if err != nil {
		t.Fatalf("create device: %v", err)
	}
	return id
}

// exec runs raw SQL through the store's writer (for tables this package only reads).
func (e *env) exec(t *testing.T, query string, args ...any) {
	t.Helper()
	err := e.st.Write(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec(query, args...)
		return err
	})
	if err != nil {
		t.Fatalf("exec %q: %v", query, err)
	}
}

// addSamples stores samples and waits for the batch to be committed.
func (e *env) addSamples(t *testing.T, points ...store.SamplePoint) {
	t.Helper()
	e.st.AppendSamples(points)
	if err := e.st.Flush(context.Background()); err != nil {
		t.Fatalf("flush samples: %v", err)
	}
}

func TestOverview(t *testing.T) {
	e := newEnv(t)
	viewer := e.actor(t, auth.RoleViewer)
	now := e.clk.Now().UnixMilli()

	rec := e.do(t, viewer, "GET", "/api/v1/overview", nil)
	wantStatus(t, rec, 200)
	if got := decode[overviewJSON](t, rec); got.Summary.Total != 0 || got.Devices == nil || got.Groups == nil || len(got.Devices) != 0 {
		t.Fatalf("empty overview = %+v", got)
	}

	web := e.addDevice(t, "web-1", "prod")
	db := e.addDevice(t, "db-1", "prod")
	e.addDevice(t, "spare", "")
	lab := e.addDevice(t, "lab-1", "lab")
	e.ing.setOnline(web, true)
	e.exec(t, `UPDATE devices SET last_seen = ?, last_ip = '203.0.113.5', hostname = 'web-1.local' WHERE id = ?`, now, web)
	e.exec(t, `UPDATE devices SET last_seen = ? WHERE id IN (?, ?)`, now-600_000, db, lab)
	for _, dev := range []int64{web, db} {
		e.addSamples(t,
			store.SamplePoint{DeviceID: dev, Metric: "cpu.usage", TS: now, Value: 12.5},
			store.SamplePoint{DeviceID: dev, Metric: "mem.usage", TS: now, Value: 40},
			store.SamplePoint{DeviceID: dev, Metric: "disk.usage", Label: "/", TS: now, Value: 30},
			store.SamplePoint{DeviceID: dev, Metric: "disk.usage", Label: "/data", TS: now, Value: 81},
			store.SamplePoint{DeviceID: dev, Metric: "net.rx_bps", TS: now, Value: 1000},
			store.SamplePoint{DeviceID: dev, Metric: "net.rx_bps", Label: "eth0", TS: now, Value: 999},
			store.SamplePoint{DeviceID: dev, Metric: "net.tx_bps", TS: now, Value: 2000},
			store.SamplePoint{DeviceID: dev, Metric: "uptime", TS: now, Value: 86400},
		)
	}
	// web: 3 probes (one failing, one disabled-and-failing, one unknown); db: one passing.
	e.exec(t, `INSERT INTO probes (device_id, name, kind, target, enabled, last_ok, created_at) VALUES
		(?, 'a', 'tcp', 'h:1', 1, 0, 1), (?, 'b', 'tcp', 'h:2', 0, 0, 1), (?, 'c', 'tcp', 'h:3', 1, NULL, 1), (?, 'd', 'tcp', 'h:4', 1, 1, 1)`,
		web, web, web, db)
	e.exec(t, `INSERT INTO alerts (device_id, key, kind, severity, title, detail, fired_at, resolved_at) VALUES
		(?, 'k1', 'metric', 'warning', 't', 'd', 1, NULL), (?, 'k2', 'offline', 'critical', 't', 'd', 1, NULL), (?, 'k3', 'metric', 'warning', 't', 'd', 1, 2)`,
		web, db, db)

	rec = e.do(t, viewer, "GET", "/api/v1/overview", nil)
	wantStatus(t, rec, 200)
	got := decode[overviewJSON](t, rec)
	if want := (overviewSummaryJSON{Total: 4, Online: 1, Offline: 2, NeverConnected: 1, FiringAlerts: 2, FailingProbes: 1}); got.Summary != want {
		t.Fatalf("summary = %+v; want %+v", got.Summary, want)
	}
	if !reflect.DeepEqual(got.Groups, []string{"lab", "prod"}) {
		t.Fatalf("groups = %v", got.Groups)
	}
	byName := map[string]deviceSummaryJSON{}
	for _, d := range got.Devices {
		byName[d.Name] = d
	}
	w := byName["web-1"]
	if !w.Online || w.Status != "online" || w.Group != "prod" || w.LastIP != "203.0.113.5" || w.Hostname != "web-1.local" || w.LastSeen != now ||
		w.CPU == nil || *w.CPU != 12.5 || *w.Mem != 40 || *w.DiskMax != 81 || *w.RxBps != 1000 || *w.TxBps != 2000 || *w.Uptime != 86400 ||
		w.ProbesTotal != 2 || w.ProbesFailing != 1 || w.AlertsFiring != 1 {
		t.Fatalf("web-1 = %+v", w)
	}
	d := byName["db-1"]
	if d.Online || d.Status != "offline" || d.CPU != nil || d.Mem != nil || d.DiskMax != nil || d.RxBps != nil || d.Uptime != nil ||
		d.ProbesTotal != 1 || d.ProbesFailing != 0 || d.AlertsFiring != 1 {
		t.Fatalf("db-1 (offline: metrics must be null) = %+v", d)
	}
	if s := byName["spare"]; s.Status != "never" || s.LastSeen != 0 || s.Online {
		t.Fatalf("spare = %+v", s)
	}
}

type deviceDetailJSON struct {
	Device deviceJSON   `json:"device"`
	Latest []latestJSON `json:"latest"`
}

func TestGetDeviceAndSeries(t *testing.T) {
	e := newEnv(t)
	viewer := e.actor(t, auth.RoleViewer)
	now := e.clk.Now().UnixMilli()
	id := e.addDevice(t, "web-1", "prod")
	e.exec(t, `UPDATE devices SET note = 'rack 3', hostname = 'h', os = 'linux', arch = 'amd64', platform = 'ubuntu 24.04',
		kernel = '6.8.0', agent_version = '0.1.0', install_type = 'binary', unsupported = '["diskio.busy"]', last_seen = ?, last_ip = '10.0.0.5' WHERE id = ?`, now, id)

	path := fmt.Sprintf("/api/v1/devices/%d", id)
	rec := e.do(t, viewer, "GET", path, nil)
	wantStatus(t, rec, 200)
	got := decode[deviceDetailJSON](t, rec)
	want := deviceJSON{ID: id, Name: "web-1", Group: "prod", Note: "rack 3", Hostname: "h", OS: "linux", Arch: "amd64",
		Platform: "ubuntu 24.04", Kernel: "6.8.0", AgentVersion: "0.1.0", InstallType: "binary",
		Unsupported: []string{"diskio.busy"}, LastSeen: now, LastIP: "10.0.0.5", CreatedAt: got.Device.CreatedAt, Status: "offline",
		Capabilities: []string{}}
	if !reflect.DeepEqual(got.Device, want) || got.Device.CreatedAt == 0 {
		t.Fatalf("device = %+v\nwant     %+v", got.Device, want)
	}
	if got.Latest == nil || len(got.Latest) != 0 {
		t.Fatalf("latest = %v; want an empty array", got.Latest)
	}

	e.addSamples(t,
		store.SamplePoint{DeviceID: id, Metric: "cpu.usage", TS: now, Value: 7},
		store.SamplePoint{DeviceID: id, Metric: "disk.usage", Label: "/", TS: now, Value: 55},
	)
	e.ing.setOnline(id, true)
	got = decode[deviceDetailJSON](t, e.do(t, viewer, "GET", path, nil))
	if !got.Device.Online || got.Device.Status != "online" {
		t.Fatalf("online device = %+v", got.Device)
	}
	if !reflect.DeepEqual(got.Latest, []latestJSON{{"cpu.usage", "", now, 7}, {"disk.usage", "/", now, 55}}) {
		t.Fatalf("latest = %+v", got.Latest)
	}

	rec = e.do(t, viewer, "GET", path+"/series", nil)
	wantStatus(t, rec, 200)
	series := decode[list[seriesInfoJSON]](t, rec)
	if !reflect.DeepEqual(series.Items, []seriesInfoJSON{{"cpu.usage", "", now, 7}, {"disk.usage", "/", now, 55}}) || series.NextCursor != nil {
		t.Fatalf("series = %+v", series)
	}

	wantError(t, e.do(t, viewer, "GET", "/api/v1/devices/999", nil), 404, "not_found")
	wantError(t, e.do(t, viewer, "GET", "/api/v1/devices/abc", nil), 404, "not_found")
	wantError(t, e.do(t, viewer, "GET", "/api/v1/devices/999/series", nil), 404, "not_found")
}

func TestDeviceMetrics(t *testing.T) {
	e := newEnv(t)
	viewer := e.actor(t, auth.RoleViewer)
	now := e.clk.Now().UnixMilli()
	id := e.addDevice(t, "web-1", "")
	e.addSamples(t,
		store.SamplePoint{DeviceID: id, Metric: "cpu.usage", TS: now - 60_000, Value: 10},
		store.SamplePoint{DeviceID: id, Metric: "cpu.usage", TS: now - 30_000, Value: 20},
		store.SamplePoint{DeviceID: id, Metric: "cpu.usage", TS: now - 2*3600_000, Value: 99}, // outside the default hour
		store.SamplePoint{DeviceID: id, Metric: "net.rx_bps", TS: now - 30_000, Value: 500},
		store.SamplePoint{DeviceID: id, Metric: "net.rx_bps", Label: "eth0", TS: now - 30_000, Value: 400},
	)
	base := fmt.Sprintf("/api/v1/devices/%d/metrics", id)

	rec := e.do(t, viewer, "GET", base+"?metric=cpu.usage", nil)
	wantStatus(t, rec, 200)
	got := decode[metricsJSON](t, rec)
	if got.To != now || got.From != now-3600_000 || len(got.Series) != 1 {
		t.Fatalf("default range = %+v", got)
	}
	s := got.Series[0]
	if s.DeviceID != id || s.Metric != "cpu.usage" || s.Label != "" ||
		!reflect.DeepEqual(s.Points, []metricPointJSON{{now - 60_000, 10, 10}, {now - 30_000, 20, 20}}) {
		t.Fatalf("series = %+v", s)
	}

	// Several metrics, every label.
	got = decode[metricsJSON](t, e.do(t, viewer, "GET", base+"?metric=cpu.usage&metric=net.rx_bps", nil))
	if len(got.Series) != 3 {
		t.Fatalf("%d series; want 3 (cpu, net total, net eth0)", len(got.Series))
	}
	// label= (empty) selects the unlabeled series only; label=eth0 that interface only.
	got = decode[metricsJSON](t, e.do(t, viewer, "GET", base+"?metric=net.rx_bps&label=", nil))
	if len(got.Series) != 1 || got.Series[0].Label != "" || got.Series[0].Points[0].Avg != 500 {
		t.Fatalf("label= : %+v", got.Series)
	}
	got = decode[metricsJSON](t, e.do(t, viewer, "GET", base+"?metric=net.rx_bps&label=eth0", nil))
	if len(got.Series) != 1 || got.Series[0].Label != "eth0" {
		t.Fatalf("label=eth0 : %+v", got.Series)
	}
	// Explicit range without samples: the store may omit the series or return
	// it empty, but "series" and "points" are always arrays, never null.
	got = decode[metricsJSON](t, e.do(t, viewer, "GET", fmt.Sprintf("%s?metric=cpu.usage&from=%d&to=%d", base, now-10_000, now), nil))
	if got.From != now-10_000 || got.To != now || got.Series == nil {
		t.Fatalf("empty range = %+v", got)
	}
	for _, s := range got.Series {
		if s.Points == nil || len(s.Points) != 0 {
			t.Fatalf("empty range returned points: %+v", s)
		}
	}

	for name, q := range map[string]string{
		"no metric":       "",
		"bad metric name": "?metric=CPU%20usage",
		"from after to":   "?metric=cpu.usage&from=20&to=10",
		"bad from":        "?metric=cpu.usage&from=yesterday",
	} {
		if rec := e.do(t, viewer, "GET", base+q, nil); rec.Code != 400 {
			t.Errorf("%s: status = %d; want 400", name, rec.Code)
		}
	}
	many := "?"
	for i := 0; i < 21; i++ {
		many += fmt.Sprintf("metric=m%d&", i)
	}
	wantError(t, e.do(t, viewer, "GET", base+many, nil), 400, "bad_request")
	wantError(t, e.do(t, viewer, "GET", "/api/v1/devices/999/metrics?metric=cpu.usage", nil), 404, "not_found")
}

func TestCrossDeviceMetrics(t *testing.T) {
	e := newEnv(t)
	viewer := e.actor(t, auth.RoleViewer)
	now := e.clk.Now().UnixMilli()
	a, b := e.addDevice(t, "a", ""), e.addDevice(t, "b", "")
	e.addSamples(t,
		store.SamplePoint{DeviceID: a, Metric: "cpu.usage", TS: now - 1000, Value: 1},
		store.SamplePoint{DeviceID: b, Metric: "cpu.usage", TS: now - 1000, Value: 2},
	)

	rec := e.do(t, viewer, "GET", "/api/v1/metrics?metric=cpu.usage", nil)
	wantStatus(t, rec, 200)
	got := decode[metricsJSON](t, rec)
	ids := map[int64]float64{}
	for _, s := range got.Series {
		ids[s.DeviceID] = s.Points[0].Avg
	}
	if !reflect.DeepEqual(ids, map[int64]float64{a: 1, b: 2}) {
		t.Fatalf("all devices: %v", ids)
	}

	got = decode[metricsJSON](t, e.do(t, viewer, "GET", fmt.Sprintf("/api/v1/metrics?metric=cpu.usage&device=%d", b), nil))
	if len(got.Series) != 1 || got.Series[0].DeviceID != b {
		t.Fatalf("device filter: %+v", got.Series)
	}
	got = decode[metricsJSON](t, e.do(t, viewer, "GET", fmt.Sprintf("/api/v1/metrics?metric=cpu.usage&device=%d&device=%d&label=", a, b), nil))
	if len(got.Series) != 2 {
		t.Fatalf("two devices: %+v", got.Series)
	}

	wantError(t, e.do(t, viewer, "GET", "/api/v1/metrics", nil), 400, "bad_request")
	wantError(t, e.do(t, viewer, "GET", "/api/v1/metrics?metric=cpu.usage&metric=mem.usage", nil), 400, "bad_request")
	wantError(t, e.do(t, viewer, "GET", "/api/v1/metrics?metric=cpu.usage&device=x", nil), 400, "bad_request")
}

func TestDeviceInventory(t *testing.T) {
	e := newEnv(t)
	viewer := e.actor(t, auth.RoleViewer)
	id := e.addDevice(t, "web-1", "")
	path := fmt.Sprintf("/api/v1/devices/%d/inventory", id)

	rec := e.do(t, viewer, "GET", path, nil)
	wantStatus(t, rec, 200)
	type inv struct {
		Hardware          map[string]any `json:"hardware"`
		HardwareUpdatedAt *int64         `json:"hardware_updated_at"`
		NetInfo           map[string]any `json:"netinfo"`
		NetInfoUpdatedAt  *int64         `json:"netinfo_updated_at"`
	}
	if got := decode[inv](t, rec); got.Hardware != nil || got.HardwareUpdatedAt != nil || got.NetInfo != nil || got.NetInfoUpdatedAt != nil {
		t.Fatalf("empty inventory = %+v", got)
	}

	ctx := context.Background()
	if err := e.st.SaveInventory(ctx, id, "hardware", []byte(`{"cpu":{"model":"Intel N100","cores":4}}`)); err != nil {
		t.Fatal(err)
	}
	if err := e.st.SaveInventory(ctx, id, "netinfo", []byte(`{"private_ips":["192.168.1.10"],"public_ip":"203.0.113.5"}`)); err != nil {
		t.Fatal(err)
	}
	got := decode[inv](t, e.do(t, viewer, "GET", path, nil))
	if got.Hardware["cpu"].(map[string]any)["model"] != "Intel N100" || got.HardwareUpdatedAt == nil || *got.HardwareUpdatedAt == 0 ||
		got.NetInfo["public_ip"] != "203.0.113.5" || got.NetInfoUpdatedAt == nil {
		t.Fatalf("inventory = %+v", got)
	}
	wantError(t, e.do(t, viewer, "GET", "/api/v1/devices/999/inventory", nil), 404, "not_found")
}

func TestMetricsRangeValidation(t *testing.T) {
	e := newEnv(t)
	viewer := e.actor(t, auth.RoleViewer)
	now := e.clk.Now().UnixMilli()
	id := e.addDevice(t, "web-1", "")
	base := fmt.Sprintf("/api/v1/devices/%d/metrics?metric=cpu.usage", id)
	cross := "/api/v1/metrics?metric=cpu.usage"
	const day = 24 * 3600_000

	for _, q := range map[string]string{
		"to before from":  fmt.Sprintf("&from=%d&to=%d", now, now-1),
		"negative from":   fmt.Sprintf("&from=-5&to=%d", now),
		"negative to":     "&to=-5",
		"span over limit": fmt.Sprintf("&from=%d&to=%d", now-401*day, now),
	} {
		wantError(t, e.do(t, viewer, "GET", base+q, nil), 400, "bad_request")
		wantError(t, e.do(t, viewer, "GET", cross+q, nil), 400, "bad_request")
	}
	// Exactly 400 days is allowed.
	wantStatus(t, e.do(t, viewer, "GET", fmt.Sprintf("%s&from=%d&to=%d", base, now-400*day, now), nil), 200)
}

func TestMetricsFanOutCaps(t *testing.T) {
	e := newEnv(t)
	viewer := e.actor(t, auth.RoleViewer)
	now := e.clk.Now().UnixMilli()
	a, b := e.addDevice(t, "a", ""), e.addDevice(t, "b", "")
	e.addSamples(t,
		store.SamplePoint{DeviceID: a, Metric: "net.rx_bps", TS: now - 1000, Value: 1},
		store.SamplePoint{DeviceID: a, Metric: "net.rx_bps", Label: "eth0", TS: now - 1000, Value: 1},
		store.SamplePoint{DeviceID: b, Metric: "net.rx_bps", TS: now - 1000, Value: 1},
		store.SamplePoint{DeviceID: b, Metric: "net.rx_bps", Label: "eth0", TS: now - 1000, Value: 1},
	)
	// Production values stay fixed.
	if maxQueryDevices != 500 || maxQuerySeries != 300 {
		t.Fatalf("production caps = %d devices, %d series; want 500, 300", maxQueryDevices, maxQuerySeries)
	}
	oldDevices, oldSeries := maxQueryDevices, maxQuerySeries
	t.Cleanup(func() { maxQueryDevices, maxQuerySeries = oldDevices, oldSeries })
	maxQueryDevices, maxQuerySeries = 2, 3

	single := fmt.Sprintf("/api/v1/devices/%d/metrics?metric=net.rx_bps", a)
	cross := "/api/v1/metrics?metric=net.rx_bps"

	// 2 series on one device: within the cap of 3.
	wantStatus(t, e.do(t, viewer, "GET", single, nil), 200)
	// 4 series across both devices: the cross-device route pages instead of refusing.
	rec := e.do(t, viewer, "GET", cross, nil)
	wantStatus(t, rec, 200)
	if got := decode[metricsJSON](t, rec); len(got.Series) != 3 || got.NextCursor == nil {
		t.Fatalf("first page = %d series, next %v; want 3 and a cursor", len(got.Series), got.NextCursor)
	}

	// More than maxQueryDevices device values is rejected before any lookup.
	wantError(t, e.do(t, viewer, "GET", fmt.Sprintf("%s&device=%d&device=%d&device=%d&label=eth0", cross, a, b, a), nil), 400, "bad_request")

	// The per-device route keeps its cap and its refusal.
	maxQuerySeries = 1
	rec = e.do(t, viewer, "GET", single, nil)
	wantError(t, rec, 400, "bad_request")
	if got := decode[errorBody](t, rec).Error.Message; got != "too many series; narrow the devices, metrics or label" {
		t.Fatalf("message = %q", got)
	}
	wantStatus(t, e.do(t, viewer, "GET", single+"&label=eth0", nil), 200)
}

// metricsPage reads one page and returns it with its raw next_cursor.
func metricsPage(t *testing.T, e *env, a *actor, path string) metricsJSON {
	t.Helper()
	rec := e.do(t, a, "GET", path, nil)
	wantStatus(t, rec, 200)
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil {
		t.Fatal(err)
	}
	if _, ok := raw["next_cursor"]; !ok {
		t.Fatalf("%s: no next_cursor in %s", path, rec.Body.String())
	}
	return decode[metricsJSON](t, rec)
}

func TestMetricsPagesInsteadOfRefusing(t *testing.T) {
	e := newEnv(t)
	viewer := e.actor(t, auth.RoleViewer)
	now := e.clk.Now().UnixMilli()
	a, b, c := e.addDevice(t, "a", ""), e.addDevice(t, "b", ""), e.addDevice(t, "c", "")
	e.addSamples(t,
		store.SamplePoint{DeviceID: c, Metric: "net.rx_bps", TS: now - 1000, Value: 5},
		store.SamplePoint{DeviceID: a, Metric: "net.rx_bps", Label: "eth0", TS: now - 1000, Value: 2},
		store.SamplePoint{DeviceID: a, Metric: "net.rx_bps", TS: now - 1000, Value: 1},
		store.SamplePoint{DeviceID: b, Metric: "net.rx_bps", Label: "eth0", TS: now - 1000, Value: 4},
		store.SamplePoint{DeviceID: b, Metric: "net.rx_bps", TS: now - 1000, Value: 3},
		store.SamplePoint{DeviceID: b, Metric: "cpu.usage", TS: now - 1000, Value: 9},
	)
	old := maxQuerySeries
	t.Cleanup(func() { maxQuerySeries = old })
	maxQuerySeries = 2

	base := fmt.Sprintf("/api/v1/metrics?metric=net.rx_bps&from=%d&to=%d", now-3600_000, now)
	type key struct {
		dev   int64
		label string
	}
	var got []key
	var sizes []int
	var from, to []int64
	path := base
	for range 10 {
		page := metricsPage(t, e, viewer, path)
		sizes = append(sizes, len(page.Series))
		from, to = append(from, page.From), append(to, page.To)
		for _, s := range page.Series {
			got = append(got, key{s.DeviceID, s.Label})
			if s.Metric != "net.rx_bps" || len(s.Points) != 1 {
				t.Fatalf("series = %+v", s)
			}
		}
		if page.NextCursor == nil {
			break
		}
		path = base + "&cursor=" + url.QueryEscape(*page.NextCursor)
	}
	if !reflect.DeepEqual(sizes, []int{2, 2, 1}) {
		t.Fatalf("page sizes = %v; want [2 2 1]", sizes)
	}
	if want := []key{{a, ""}, {a, "eth0"}, {b, ""}, {b, "eth0"}, {c, ""}}; !reflect.DeepEqual(got, want) {
		t.Fatalf("series = %v; want %v", got, want)
	}
	for i := range from {
		if from[i] != now-3600_000 || to[i] != now {
			t.Fatalf("page %d window = %d..%d", i, from[i], to[i])
		}
	}

	// The cursor carries only the position: the device and label filters of
	// the request still apply to every page.
	first := metricsPage(t, e, viewer, fmt.Sprintf("%s&device=%d&device=%d", base, c, b))
	if len(first.Series) != 2 || first.Series[0].DeviceID != b || first.Series[1].Label != "eth0" || first.NextCursor == nil {
		t.Fatalf("filtered first page = %+v", first)
	}
	cur := url.QueryEscape(*first.NextCursor)
	rest := metricsPage(t, e, viewer, fmt.Sprintf("%s&device=%d&cursor=%s", base, b, cur))
	if len(rest.Series) != 0 || rest.NextCursor != nil {
		t.Fatalf("device b after its last series = %+v", rest)
	}
	rest = metricsPage(t, e, viewer, fmt.Sprintf("%s&device=%d&device=%d&label=&cursor=%s", base, b, c, cur))
	if len(rest.Series) != 1 || rest.Series[0].DeviceID != c || rest.Series[0].Label != "" || rest.NextCursor != nil {
		t.Fatalf("unlabelled series after the cursor = %+v", rest)
	}

	// Every page needs the same sign-in as the first.
	wantError(t, e.do(t, nil, "GET", base+"&cursor="+url.QueryEscape(*first.NextCursor), nil), 401, "unauthorized")
}

func TestMetricsBadCursor(t *testing.T) {
	e := newEnv(t)
	viewer := e.actor(t, auth.RoleViewer)
	enc := func(s string) string { return base64.RawURLEncoding.EncodeToString([]byte(s)) }
	long := `[1,"cpu.usage","` + strings.Repeat("a", 900) + `"]`
	if len(enc(long)) <= maxCursorLen {
		t.Fatalf("test cursor is only %d bytes", len(enc(long)))
	}
	valid := enc(`[1,"cpu.usage",""]`)
	wantStatus(t, e.do(t, viewer, "GET", "/api/v1/metrics?metric=cpu.usage&cursor="+valid, nil), 200)

	// Every cursor the hub itself can hand out is accepted again, the
	// longest included.
	for _, k := range []store.SeriesKey{
		{DeviceID: 1, Metric: "cpu.usage", Label: strings.Repeat("磁", 128)},
		{DeviceID: 1, Metric: "cpu.usage", Label: strings.Repeat("😀", 128)},
		{DeviceID: 1, Metric: "cpu.usage", Label: strings.Repeat(`<"\&`, 32)},
		{DeviceID: math.MaxInt64, Metric: "m" + strings.Repeat(".", 63), Label: strings.Repeat("\u2028", 128)},
	} {
		c := encodeSeriesCursor(k)
		if len(c) > maxCursorLen {
			t.Fatalf("cursor for %+v is %d bytes; the limit is %d", k, len(c), maxCursorLen)
		}
		wantStatus(t, e.do(t, viewer, "GET", "/api/v1/metrics?metric=cpu.usage&cursor="+c, nil), 200)
		req := httptest.NewRequest("GET", "/api/v1/metrics?cursor="+c, nil)
		if got, err := seriesCursor(req); err != nil || *got != k {
			t.Fatalf("round trip of %+v = %+v, %v", k, got, err)
		}
	}
	if c := encodeSeriesCursor(store.SeriesKey{DeviceID: math.MaxInt64, Metric: "m" + strings.Repeat(".", 63), Label: strings.Repeat("\u2028", 128)}); len(c) != 1146 {
		t.Fatalf("longest cursor = %d bytes; the comment on maxCursorLen says 1146", len(c))
	}

	for name, cursor := range map[string]string{
		"not base64":         "@@@",
		"padded base64":      base64.URLEncoding.EncodeToString([]byte(`[1,"cpu.usage","x"]`)),
		"not JSON":           enc(`hello`),
		"not an array":       enc(`{"device_id":1,"metric":"cpu.usage","label":""}`),
		"two elements":       enc(`[1,"cpu.usage"]`),
		"four elements":      enc(`[1,"cpu.usage","",""]`),
		"device id zero":     enc(`[0,"cpu.usage",""]`),
		"device id negative": enc(`[-3,"cpu.usage",""]`),
		"device id fraction": enc(`[1.5,"cpu.usage",""]`),
		"device id string":   enc(`["1","cpu.usage",""]`),
		"invalid metric":     enc(`[1,"CPU usage",""]`),
		"metric not string":  enc(`[1,7,""]`),
		"label null":         enc(`[1,"cpu.usage",null]`),
		"label too long":     enc(`[1,"cpu.usage","` + strings.Repeat("a", 129) + `"]`),
		"trailing data":      enc(`[1,"cpu.usage",""] []`),
		"over maxCursorLen":  enc(long),
		"two cursors":        valid + "&cursor=" + valid,
	} {
		rec := e.do(t, viewer, "GET", "/api/v1/metrics?metric=cpu.usage&cursor="+cursor, nil)
		if rec.Code != 400 {
			t.Errorf("%s: status = %d; want 400", name, rec.Code)
			continue
		}
		wantError(t, rec, 400, "bad_request")
		if got := decode[errorBody](t, rec).Error.Message; got != "invalid cursor" {
			t.Errorf("%s: message = %q", name, got)
		}
	}
}

func TestDeviceMetricsStillRefusesTooMany(t *testing.T) {
	e := newEnv(t)
	viewer := e.actor(t, auth.RoleViewer)
	now := e.clk.Now().UnixMilli()
	id := e.addDevice(t, "a", "")
	e.addSamples(t,
		store.SamplePoint{DeviceID: id, Metric: "disk.usage", Label: "/", TS: now - 1000, Value: 1},
		store.SamplePoint{DeviceID: id, Metric: "disk.usage", Label: "/data", TS: now - 1000, Value: 2},
	)
	old := maxQuerySeries
	t.Cleanup(func() { maxQuerySeries = old })
	maxQuerySeries = 1

	rec := e.do(t, viewer, "GET", fmt.Sprintf("/api/v1/devices/%d/metrics?metric=disk.usage", id), nil)
	wantError(t, rec, 400, "bad_request")
	if strings.Contains(rec.Body.String(), "next_cursor") {
		t.Fatalf("error body carries next_cursor: %s", rec.Body.String())
	}
	if got := decode[errorBody](t, rec).Error.Message; got != "too many series; narrow the devices, metrics or label" {
		t.Fatalf("message = %q", got)
	}
}

func TestDeviceMetricsNextCursorNull(t *testing.T) {
	e := newEnv(t)
	viewer := e.actor(t, auth.RoleViewer)
	now := e.clk.Now().UnixMilli()
	id := e.addDevice(t, "a", "")
	e.addSamples(t,
		store.SamplePoint{DeviceID: id, Metric: "disk.usage", Label: "/", TS: now - 1000, Value: 1},
		store.SamplePoint{DeviceID: id, Metric: "disk.usage", Label: "/data", TS: now - 1000, Value: 2},
	)
	old := maxQuerySeries
	t.Cleanup(func() { maxQuerySeries = old })
	maxQuerySeries = 2

	// Exactly at the cap, and with a cursor the route does not read.
	for _, q := range []string{"", "&cursor=%25%25%25"} {
		page := metricsPage(t, e, viewer, fmt.Sprintf("/api/v1/devices/%d/metrics?metric=disk.usage%s", id, q))
		if len(page.Series) != 2 || page.NextCursor != nil {
			t.Fatalf("%q: %+v", q, page)
		}
	}
}

// Probes the hub runs itself and their alerts have no device; the summary
// counts them all the same, while no device row does.
func TestOverviewCountsHubProbesAndAlerts(t *testing.T) {
	e := newEnv(t)
	viewer := e.actor(t, auth.RoleViewer)
	web := e.addDevice(t, "web-1", "")
	e.exec(t, `INSERT INTO probes (device_id, runner, name, kind, target, enabled, last_ok, created_at) VALUES
		(?, 'agent', 'a', 'tcp', 'h:1', 1, 0, 1), (NULL, 'hub', 'b', 'tcp', 'h:2', 1, 0, 1),
		(NULL, 'hub', 'c', 'tcp', 'h:3', 0, 0, 1), (NULL, 'hub', 'd', 'tcp', 'h:4', 1, 1, 1)`, web)
	e.exec(t, `INSERT INTO alerts (device_id, key, kind, severity, title, detail, fired_at, resolved_at) VALUES
		(?, 'probe:1', 'probe', 'warning', 't', 'd', 1, NULL), (NULL, 'probe:2', 'probe', 'warning', 't', 'd', 1, NULL),
		(NULL, 'probe:3', 'probe', 'warning', 't', 'd', 1, 2)`, web)

	rec := e.do(t, viewer, "GET", "/api/v1/overview", nil)
	wantStatus(t, rec, 200)
	got := decode[overviewJSON](t, rec)
	if got.Summary.FiringAlerts != 2 || got.Summary.FailingProbes != 2 {
		t.Fatalf("summary = %+v; want 2 firing alerts and 2 failing probes", got.Summary)
	}
	if len(got.Devices) != 1 || got.Devices[0].AlertsFiring != 1 || got.Devices[0].ProbesFailing != 1 || got.Devices[0].ProbesTotal != 1 {
		t.Fatalf("devices = %+v", got.Devices)
	}
}
