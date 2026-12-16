package report

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"reflect"
	"sort"
	"strconv"
	"testing"

	"github.com/tsix2019/omniviewplus/hub/alert"
	"github.com/tsix2019/omniviewplus/hub/attention"
	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/notify"
	"github.com/tsix2019/omniviewplus/hub/statuspage"
	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/hub/traffic"
)

// The panel's view of the data, decoded from the public REST API.
type apiMetrics struct {
	Series []struct {
		DeviceID int64  `json:"device_id"`
		Metric   string `json:"metric"`
		Label    string `json:"label"`
		Points   []struct {
			TS  int64   `json:"ts"`
			Avg float64 `json:"avg"`
			Max float64 `json:"max"`
		} `json:"points"`
	} `json:"series"`
}

type apiAlert struct {
	DeviceID   int64  `json:"device_id"` // 0: no device (hub-run probes)
	Key        string `json:"key"`
	Severity   string `json:"severity"`
	FiredAt    int64  `json:"fired_at"`
	ResolvedAt *int64 `json:"resolved_at"`
}

type apiAlerts struct {
	Items      []apiAlert `json:"items"`
	NextCursor *string    `json:"next_cursor"`
}

type apiOverview struct {
	Devices []struct {
		ID       int64  `json:"id"`
		Name     string `json:"name"`
		Group    string `json:"group"`
		LastSeen int64  `json:"last_seen"`
	} `json:"devices"`
}

type apiDevice struct {
	Device struct {
		CreatedAt int64 `json:"created_at"`
	} `json:"device"`
}

type apiAttention struct {
	Items []struct {
		Kind     string   `json:"kind"`
		DeviceID *int64   `json:"device_id"`
		Title    string   `json:"title"`
		Value    *float64 `json:"value"`
	} `json:"items"`
}

type apiTraffic struct {
	Configured bool `json:"configured"`
	Plan       *struct {
		QuotaBytes int64 `json:"quota_bytes"`
	} `json:"plan"`
	Usage *struct {
		CycleStart int64    `json:"cycle_start"`
		UsedBytes  int64    `json:"used_bytes"`
		QuotaPct   *float64 `json:"quota_pct"`
	} `json:"usage"`
}

func round1(v float64) float64 { return math.Round(v*10) / 10 }
func round2(v float64) float64 { return math.Round(v*100) / 100 }

// newPanelEnv is a route environment that also serves the panel's own
// routes, registered by the same packages and constructors as ovp-hub
// serve: alerts (hub/alert), traffic (hub/traffic) and the attention list
// (hub/attention); devices and metrics come with hubtest's API server.
func newPanelEnv(t *testing.T) *routeEnv {
	t.Helper()
	e := newRouteEnv(t)
	disp := notify.NewDispatcher(e.h.Store, e.h.Secret, e.h.Clock)
	t.Cleanup(disp.Close)
	alert.NewEngine(e.h.Store, e.h.Ingest, disp, e.h.Bus, e.h.Clock, "").RegisterRoutes(e.h.Server)
	ledger, err := traffic.NewLedger(context.Background(), e.h.Store, e.h.Clock)
	if err != nil {
		t.Fatal(err)
	}
	ledger.RegisterRoutes(e.h.Server)
	attention.New(e.h.Store, e.h.Clock, "test", e.h.Ingest.Online).RegisterRoutes(e.h.Server)
	return e
}

func (e *routeEnv) get(path string, v any) {
	e.t.Helper()
	res := e.do(auth.RoleViewer, http.MethodGet, path, nil)
	if res.Status != http.StatusOK {
		e.t.Fatalf("GET %s: %d %s", path, res.Status, res.Body)
	}
	res.JSON(v)
}

// panelSeries returns the points of one metric of one device as the
// device page's chart gets them, from..to inclusive.
func (e *routeEnv) panelSeries(deviceID int64, metric string, from, to int64) apiMetrics {
	e.t.Helper()
	var m apiMetrics
	e.get(fmt.Sprintf("/api/v1/devices/%d/metrics?metric=%s&from=%d&to=%d", deviceID, url.QueryEscape(metric), from, to), &m)
	return m
}

// panelStat recomputes avg and peak of one metric of one device from the
// metrics API, the way a user reading the chart would: mean of the plotted
// averages, highest plotted maximum; for disks the fullest mount point.
func (e *routeEnv) panelStat(deviceID int64, metric string, from, to int64) (avg, peak float64, ok bool) {
	e.t.Helper()
	avg, peak = math.Inf(-1), math.Inf(-1)
	for _, s := range e.panelSeries(deviceID, metric, from, to).Series {
		if len(s.Points) == 0 || (metric != "disk.usage" && s.Label != "") {
			continue
		}
		var sum float64
		top := math.Inf(-1)
		for _, p := range s.Points {
			sum += p.Avg
			top = math.Max(top, p.Max)
		}
		avg, peak, ok = math.Max(avg, sum/float64(len(s.Points))), math.Max(peak, top), true
	}
	return avg, peak, ok
}

// panelAlerts reads the whole alert list of the panel, page by page.
func (e *routeEnv) panelAlerts() []apiAlert {
	e.t.Helper()
	var out []apiAlert
	path := "/api/v1/alerts?state=all&limit=200"
	for {
		var page apiAlerts
		e.get(path, &page)
		out = append(out, page.Items...)
		if page.NextCursor == nil {
			return out
		}
		path = "/api/v1/alerts?state=all&limit=200&cursor=" + url.QueryEscape(*page.NextCursor)
	}
}

type panelDevice struct {
	id                  int64
	name, group         string
	lastSeen, createdAt int64
}

// panelDevices lists the devices of the overview page in a report's scope,
// ordered by name and id like the report.
func (e *routeEnv) panelDevices(scopeType, scopeValue string) []panelDevice {
	e.t.Helper()
	var ov apiOverview
	e.get("/api/v1/overview", &ov)
	var out []panelDevice
	for _, d := range ov.Devices {
		in := scopeType == "global" || (scopeType == "group" && d.Group == scopeValue) ||
			(scopeType == "device" && strconv.FormatInt(d.ID, 10) == scopeValue)
		if !in {
			continue
		}
		var detail apiDevice
		e.get(fmt.Sprintf("/api/v1/devices/%d", d.ID), &detail)
		out = append(out, panelDevice{d.ID, d.Name, d.Group, d.LastSeen, detail.Device.CreatedAt})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].name != out[j].name {
			return out[i].name < out[j].name
		}
		return out[i].id < out[j].id
	})
	return out
}

// TestReportNumbersMatchTheAPI is acceptance criterion 4 of the phase 5 spec:
// every number in a report equals what the panel shows for the same period.
// The report comes from POST /send-now; the comparison values are recomputed
// here from the panel's routes only, following the statistic -> panel table
// of Task 9:
//   - devices: GET /overview and GET /devices/{id};
//   - availability: the offline alerts of GET /alerts through the status
//     page's own rule (statuspage.DeviceUptime: floored to two decimals, no
//     row for a device that never connected or did not exist yet);
//   - alerts: GET /alerts (every page), fired inside the period;
//   - CPU, memory, disk: GET /devices/{id}/metrics of the period ("to" is
//     inclusive, so end-1) and of the period before;
//   - disk forecasts: the same route over the attention window ending at
//     end-1, through attention.DiskForecast at the period end;
//   - certificates and domains: GET /attention at the generation time;
//   - traffic: GET /devices/{id}/traffic at the generation time.
func TestReportNumbersMatchTheAPI(t *testing.T) {
	e := newPanelEnv(t)
	f := e.seed()
	addPanelEdges(t, e, f)
	scopes := []struct {
		name, scopeType, scopeValue string
		wantResources               int
	}{
		{"global", "global", "", 2},
		{"group", "group", "prod", 2}, // idle-1 has no data
		{"device", "device", strconv.FormatInt(f.db, 10), 1},
	}
	for _, sc := range scopes {
		t.Run(sc.name, func(t *testing.T) {
			e.t = t
			created := e.create(map[string]any{"name": "Weekly " + sc.name, "period": "weekly",
				"scope_type": sc.scopeType, "scope_value": sc.scopeValue})
			doc := decodeAs[Doc](t, e.do(auth.RoleOperator, http.MethodPost,
				fmt.Sprintf("/api/v1/reports/%d/send-now", created.ID), nil), http.StatusOK)
			e.out.one(t)
			if doc.PeriodStart != f.start || doc.PeriodEnd != f.end || doc.PrevStart != f.prev ||
				doc.GeneratedAt != e.h.Clock.Now().UnixMilli() || len(doc.Resources) != sc.wantResources {
				t.Fatalf("unexpected report: %s", showDoc(&doc))
			}
			checkAgainstPanel(t, e, &doc)
		})
	}
	e.t = t
}

// addPanelEdges adds data on the edges of the fixture week, where a report
// and the panel could disagree: a device of the group that never connected
// (no availability on the status page), samples and an alert exactly at
// the period end (not part of the period), a sample and an alert exactly at
// its start (part of it, not of the period before) and an offline alert of
// db-1 that is still open.
func addPanelEdges(t *testing.T, e *routeEnv, f fixture) {
	t.Helper()
	ctx := context.Background()
	idle, err := e.h.Store.CreateDevice(ctx, "idle-1", "prod", "hash-idle-1", "")
	if err != nil {
		t.Fatal(err)
	}
	fxExec(t, e.h.Store, `UPDATE devices SET created_at = ? WHERE id = ?`, f.end-28*24*hourMS, idle)
	var cpu int64
	if err := e.h.Store.Reader().QueryRow(`SELECT id FROM series WHERE device_id = ? AND metric = 'cpu.usage' AND label = ''`,
		f.web).Scan(&cpu); err != nil {
		t.Fatal(err)
	}
	fxExec(t, e.h.Store, `INSERT INTO samples_1h (series_id, ts, avg, max, n) VALUES (?, ?, 99, 100, 60)`, cpu, f.end)
	fxExec(t, e.h.Store, `INSERT INTO samples_1h (series_id, ts, avg, max, n) VALUES (?, ?, 5, 6, 60)`, cpu, f.start)
	var disk int64
	if err := e.h.Store.Reader().QueryRow(`SELECT id FROM series WHERE device_id = ? AND metric = 'disk.usage' AND label = '/var'`,
		f.db).Scan(&disk); err != nil {
		t.Fatal(err)
	}
	fxExec(t, e.h.Store, `INSERT INTO samples_1h (series_id, ts, avg, max, n) VALUES (?, ?, 10, 10, 60)`, disk, f.end)
	alert := func(dev int64, key, severity string, fired int64, resolved any) {
		fxExec(t, e.h.Store, `INSERT INTO alerts (device_id, "key", kind, severity, title, detail, fired_at, resolved_at)
			VALUES (?, ?, 'metric', ?, 'title', 'detail', ?, ?)`, dev, key, severity, fired, resolved)
	}
	alert(f.db, "edge-end", "critical", f.end, nil)
	alert(f.db, "edge-start", "critical", f.start, f.start+hourMS)
	alert(f.db, fmt.Sprintf("offline:dev:%d", f.db), "critical", f.end-2*hourMS, nil)
}

// checkAgainstPanel compares every number of doc with the panel's routes.
func checkAgainstPanel(t *testing.T, e *routeEnv, doc *Doc) {
	start, end := doc.PeriodStart, doc.PeriodEnd
	devices := e.panelDevices(doc.ScopeType, doc.ScopeValue)
	withHub := doc.ScopeType == "global"
	names := map[int64]string{}
	for _, d := range devices {
		names[d.id] = d.name
	}
	if doc.DeviceCount != len(devices) {
		t.Errorf("device_count %d, the overview lists %d devices in scope", doc.DeviceCount, len(devices))
	}
	switch doc.ScopeType {
	case "group":
		if doc.ScopeName != doc.ScopeValue {
			t.Errorf("scope_name %q", doc.ScopeName)
		}
	case "device":
		if len(devices) != 1 || doc.ScopeName != devices[0].name {
			t.Errorf("scope_name %q", doc.ScopeName)
		}
	}
	alerts := e.panelAlerts()

	// Availability.
	wantAvail := []AvailabilityRow{}
	for _, d := range devices {
		if d.lastSeen == 0 {
			continue // never connected: the status page shows no availability
		}
		var down []store.DownInterval
		for _, a := range alerts {
			if a.Key != fmt.Sprintf("offline:dev:%d", d.id) || a.FiredAt >= end || (a.ResolvedAt != nil && *a.ResolvedAt <= start) {
				continue
			}
			iv := store.DownInterval{From: a.FiredAt}
			if a.ResolvedAt != nil {
				iv.To = *a.ResolvedAt
			}
			down = append(down, iv)
		}
		sort.Slice(down, func(i, j int) bool { return down[i].From < down[j].From })
		if pct := statuspage.DeviceUptime(down, d.createdAt, start, end); pct != nil {
			wantAvail = append(wantAvail, AvailabilityRow{DeviceID: d.id, DeviceName: d.name, Percent: *pct})
		}
	}
	sort.SliceStable(wantAvail, func(i, j int) bool { return wantAvail[i].Percent < wantAvail[j].Percent })
	if !reflect.DeepEqual(doc.Availability, wantAvail) {
		t.Errorf("availability: report %+v, panel %+v", doc.Availability, wantAvail)
	}

	// Alerts fired during the period.
	wantAlerts := AlertSummary{TopDevices: []AlertDeviceRow{}}
	byDevice := map[int64]*AlertDeviceRow{}
	for _, a := range alerts {
		_, known := names[a.DeviceID]
		if a.FiredAt < start || a.FiredAt >= end || !(known || (a.DeviceID == 0 && withHub)) {
			continue
		}
		row := byDevice[a.DeviceID]
		if row == nil {
			row = &AlertDeviceRow{DeviceID: a.DeviceID, DeviceName: names[a.DeviceID]}
			byDevice[a.DeviceID] = row
		}
		for _, sum := range []struct{ total, critical, warning, info *int }{
			{&wantAlerts.Total, &wantAlerts.Critical, &wantAlerts.Warning, &wantAlerts.Info},
			{&row.Total, &row.Critical, &row.Warning, &row.Info},
		} {
			switch a.Severity {
			case "critical":
				*sum.critical++
			case "warning":
				*sum.warning++
			case "info":
				*sum.info++
			default:
				continue
			}
			*sum.total++
		}
	}
	for id, row := range byDevice {
		if id != 0 {
			wantAlerts.TopDevices = append(wantAlerts.TopDevices, *row)
		}
	}
	sort.Slice(wantAlerts.TopDevices, func(i, j int) bool {
		a, b := wantAlerts.TopDevices[i], wantAlerts.TopDevices[j]
		if a.Total != b.Total {
			return a.Total > b.Total
		}
		if a.Critical != b.Critical {
			return a.Critical > b.Critical
		}
		if a.DeviceName != b.DeviceName {
			return a.DeviceName < b.DeviceName
		}
		return a.DeviceID < b.DeviceID
	})
	if len(wantAlerts.TopDevices) > 5 {
		wantAlerts.TopDevices = wantAlerts.TopDevices[:5]
	}
	if !reflect.DeepEqual(doc.Alerts, wantAlerts) {
		t.Errorf("alerts: report %+v, panel %+v", doc.Alerts, wantAlerts)
	}

	// CPU, memory and disk, against the previous period.
	wantRes := []ResourceRow{}
	for _, d := range devices {
		row := ResourceRow{DeviceID: d.id, DeviceName: d.name}
		has := false
		for _, c := range []struct {
			metric string
			stat   *Stat
		}{{"cpu.usage", &row.CPU}, {"mem.usage", &row.Mem}, {"disk.usage", &row.Disk}} {
			avg, peak, ok := e.panelStat(d.id, c.metric, start, end-1)
			if !ok {
				continue
			}
			has = true
			*c.stat = Stat{Avg: ptr(round2(avg)), Peak: ptr(round2(peak))}
			if pAvg, pPeak, pOK := e.panelStat(d.id, c.metric, doc.PrevStart, start-1); pOK {
				c.stat.AvgChange, c.stat.PeakChange = ptr(round2(avg-pAvg)), ptr(round2(peak-pPeak))
			}
		}
		if has {
			wantRes = append(wantRes, row)
		}
	}
	if !reflect.DeepEqual(doc.Resources, wantRes) {
		t.Errorf("resources: report\n%s\npanel\n%s", showDoc(&Doc{Resources: doc.Resources}), showDoc(&Doc{Resources: wantRes}))
	}

	// Disk-full forecasts.
	wantFc := []ForecastRow{}
	for _, d := range devices {
		m := e.panelSeries(d.id, "disk.usage", end-attention.ForecastWindow.Milliseconds(), end-1)
		for _, s := range m.Series {
			pts := make([]store.Point, len(s.Points))
			for i, p := range s.Points {
				pts[i] = store.Point{TS: p.TS, Avg: p.Avg, Max: p.Max}
			}
			if days, ok := attention.DiskForecast(pts, end); ok {
				wantFc = append(wantFc, ForecastRow{DeviceID: d.id, DeviceName: d.name, Mount: s.Label, Days: round1(days)})
			}
		}
	}
	gotFc := append([]ForecastRow(nil), doc.DiskForecasts...)
	byForecast := func(rows []ForecastRow) func(i, j int) bool {
		return func(i, j int) bool {
			if rows[i].Days != rows[j].Days {
				return rows[i].Days < rows[j].Days
			}
			if rows[i].DeviceID != rows[j].DeviceID {
				return rows[i].DeviceID < rows[j].DeviceID
			}
			return rows[i].Mount < rows[j].Mount
		}
	}
	if !sort.SliceIsSorted(doc.DiskForecasts, func(i, j int) bool { return doc.DiskForecasts[i].Days < doc.DiskForecasts[j].Days }) {
		t.Errorf("disk forecasts are not ordered by days: %+v", doc.DiskForecasts)
	}
	sort.Slice(gotFc, byForecast(gotFc))
	sort.Slice(wantFc, byForecast(wantFc))
	if len(gotFc) != len(wantFc) || (len(wantFc) > 0 && !reflect.DeepEqual(gotFc, wantFc)) {
		t.Errorf("disk forecasts: report %+v, panel %+v", gotFc, wantFc)
	}

	// Certificates and domains: the attention list at the generation time.
	type expiry struct {
		kind, name string
		device     int64
		days       float64
	}
	var wantExp, gotExp []expiry
	var att apiAttention
	e.get("/api/v1/attention", &att)
	for _, it := range att.Items {
		if it.Kind != attention.KindCertExpiring && it.Kind != attention.KindDomainExpiring {
			continue
		}
		var dev int64
		if it.DeviceID != nil {
			dev = *it.DeviceID
		}
		if _, known := names[dev]; !(known || (dev == 0 && withHub)) {
			continue
		}
		kind := "tls"
		if it.Kind == attention.KindDomainExpiring {
			kind = "domain"
		}
		wantExp = append(wantExp, expiry{kind, it.Title, dev, round1(*it.Value)})
	}
	for _, x := range doc.Expiring {
		gotExp = append(gotExp, expiry{x.Kind, x.Name, x.DeviceID, x.DaysLeft})
		if x.DeviceName != names[x.DeviceID] {
			t.Errorf("expiring %s: device name %q, want %q", x.Name, x.DeviceName, names[x.DeviceID])
		}
	}
	if !sort.SliceIsSorted(doc.Expiring, func(i, j int) bool { return doc.Expiring[i].DaysLeft < doc.Expiring[j].DaysLeft }) {
		t.Errorf("expiring is not ordered by days: %+v", doc.Expiring)
	}
	byExpiry := func(rows []expiry) func(i, j int) bool {
		return func(i, j int) bool {
			if rows[i].days != rows[j].days {
				return rows[i].days < rows[j].days
			}
			return rows[i].name < rows[j].name
		}
	}
	sort.Slice(wantExp, byExpiry(wantExp))
	sort.Slice(gotExp, byExpiry(gotExp))
	if !reflect.DeepEqual(gotExp, wantExp) {
		t.Errorf("expiring: report %+v, attention list %+v", gotExp, wantExp)
	}

	// Traffic of the current cycle.
	wantTr := []TrafficRow{}
	for _, d := range devices {
		var tr apiTraffic
		e.get(fmt.Sprintf("/api/v1/devices/%d/traffic", d.id), &tr)
		if !tr.Configured {
			continue
		}
		row := TrafficRow{DeviceID: d.id, DeviceName: d.name, CycleStart: tr.Usage.CycleStart, UsedBytes: tr.Usage.UsedBytes,
			QuotaBytes: tr.Plan.QuotaBytes}
		if tr.Usage.QuotaPct != nil {
			row.Percent = ptr(round2(*tr.Usage.QuotaPct))
		}
		wantTr = append(wantTr, row)
	}
	if !reflect.DeepEqual(doc.Traffic, wantTr) {
		t.Errorf("traffic: report\n%s\npanel\n%s", showDoc(&Doc{Traffic: doc.Traffic}), showDoc(&Doc{Traffic: wantTr}))
	}

	// The comparison must not be vacuous: the fixture has data in every section.
	if doc.ScopeType == "global" && (len(doc.Availability) != 2 || doc.DeviceCount != 4 || doc.Alerts.Total == 0 || len(doc.Alerts.TopDevices) == 0 ||
		len(doc.DiskForecasts) == 0 || len(doc.Expiring) == 0 || len(doc.Traffic) == 0) {
		t.Errorf("the global report misses a section: %s", showDoc(doc))
	}
}
