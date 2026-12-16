package report

import (
	"context"
	"math"
	"sort"
	"strconv"
	"time"

	"github.com/tsix2019/omniviewplus/hub/attention"
	"github.com/tsix2019/omniviewplus/hub/display"
	"github.com/tsix2019/omniviewplus/hub/statuspage"
	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/hub/traffic"
	"github.com/tsix2019/omniviewplus/proto/metrics"
)

// Metric names read by the report (phase 1 spec, section 5).
const (
	metricCPU  = metrics.CPUUsage
	metricMem  = metrics.MemUsage
	metricDisk = metrics.DiskUsage
)

// The same limits as the attention list (hub/attention: forecastWindow,
// forecastHorizon, staleAfter, expiryDays), so that the report and the panel
// flag the same disks, certificates and domains.
const (
	forecastWindow     = 7 * 24 * time.Hour
	forecastHorizon    = 14.0 // days
	forecastStaleAfter = 24 * time.Hour
	expiryWithinDays   = 30.0
	topAlertDevices    = 5
)

// round rounds v to the given number of decimals.
func round(v float64, decimals int) float64 {
	p := math.Pow(10, float64(decimals))
	return math.Round(v*p) / p
}

func ptr(v float64) *float64 { return &v }

// clean is a name as shown (decision D2): names are cleaned where they are
// stored; clean again so that no control or bidi character reaches a mail
// or chat message, whichever path stored the text.
func clean(s string) string { return display.Clean(s, len(s)) }

// inScope returns the devices a report covers, ordered by name and id, and
// whether the hub's own probes and alerts belong to it (global scope only).
func inScope(all []store.Device, r *store.Report) (devices []store.Device, withHub bool) {
	for _, d := range all {
		switch r.ScopeType {
		case "global":
			devices = append(devices, d)
		case "group":
			if d.Group == r.ScopeValue {
				devices = append(devices, d)
			}
		case "device":
			if strconv.FormatInt(d.ID, 10) == r.ScopeValue {
				devices = append(devices, d)
			}
		}
	}
	sort.Slice(devices, func(i, j int) bool {
		if devices[i].Name != devices[j].Name {
			return devices[i].Name < devices[j].Name
		}
		return devices[i].ID < devices[j].ID
	})
	return devices, r.ScopeType == "global"
}

// seriesStat returns the arithmetic mean of the points' Avg (in point order,
// not weighted by sample count) and the largest Max. ok is false without points.
func seriesStat(points []store.Point) (avg, peak float64, ok bool) {
	if len(points) == 0 {
		return 0, 0, false
	}
	var sum float64
	peak = math.Inf(-1)
	for _, p := range points {
		sum += p.Avg
		peak = math.Max(peak, p.Max)
	}
	return sum / float64(len(points)), peak, true
}

// rawStat is an unrounded average and peak.
type rawStat struct {
	avg, peak float64
	ok        bool
}

// merge keeps the larger average and the larger peak (used for the mounts of a disk).
func (a rawStat) merge(avg, peak float64) rawStat {
	if !a.ok {
		return rawStat{avg, peak, true}
	}
	return rawStat{math.Max(a.avg, avg), math.Max(a.peak, peak), true}
}

// statsByDevice reduces query results to one rawStat per device and metric.
func statsByDevice(series []store.SeriesData) map[int64]map[string]rawStat {
	out := map[int64]map[string]rawStat{}
	for _, sd := range series {
		avg, peak, ok := seriesStat(sd.Points)
		if !ok {
			continue
		}
		if (sd.Metric == metricCPU || sd.Metric == metricMem) && sd.Label != "" {
			continue
		}
		m := out[sd.DeviceID]
		if m == nil {
			m = map[string]rawStat{}
			out[sd.DeviceID] = m
		}
		m[sd.Metric] = m[sd.Metric].merge(avg, peak)
	}
	return out
}

// stat rounds the current values and computes the change against prev.
func stat(cur, prev rawStat) Stat {
	if !cur.ok {
		return Stat{}
	}
	s := Stat{Avg: ptr(round(cur.avg, 2)), Peak: ptr(round(cur.peak, 2))}
	if prev.ok {
		s.AvgChange = ptr(round(cur.avg-prev.avg, 2))
		s.PeakChange = ptr(round(cur.peak-prev.peak, 2))
	}
	return s
}

// addAlerts adds the count c to total and to the counter of its severity.
func addAlerts(total, critical, warning, info *int, c store.AlertCount) {
	switch c.Severity {
	case "critical":
		*critical += c.N
	case "warning":
		*warning += c.N
	case "info":
		*info += c.N
	}
	*total += c.N
}

// newestTS returns the latest timestamp of points (0 without points).
func newestTS(points []store.Point) int64 {
	var ts int64
	for _, p := range points {
		ts = max(ts, p.TS)
	}
	return ts
}

// Build assembles the report r for period p from the store. now is the
// generation time; every number depends on p alone, except the certificate
// and domain expiry, which is the value of the most recent check, and the
// traffic, which is the billing cycle containing now.
//
// Each figure comes from the store query the panel uses for it, so that the
// report shows what the panel shows for the same period (see the comments
// at each step).
func Build(ctx context.Context, st *store.Store, r *store.Report, p Period, now time.Time) (*Doc, error) {
	start, end, prevStart := p.Start.UnixMilli(), p.End.UnixMilli(), p.PrevStart.UnixMilli()
	doc := &Doc{
		Version: DocVersion, ReportID: r.ID, Name: clean(r.Name), Period: r.Period, TZ: r.TZ, Locale: r.Locale,
		ScopeType: r.ScopeType, ScopeValue: r.ScopeValue,
		PeriodStart: start, PeriodEnd: end, PrevStart: prevStart, GeneratedAt: now.UnixMilli(),
		Availability: []AvailabilityRow{}, Alerts: AlertSummary{TopDevices: []AlertDeviceRow{}},
		Resources: []ResourceRow{}, DiskForecasts: []ForecastRow{}, Expiring: []ExpiryRow{}, Traffic: []TrafficRow{},
	}

	all, err := st.ListDevices(ctx)
	if err != nil {
		return nil, err
	}
	devices, withHub := inScope(all, r)
	doc.DeviceCount = len(devices)
	ids := make([]int64, 0, len(devices))
	names := make(map[int64]string, len(devices))
	for _, d := range devices {
		ids = append(ids, d.ID)
		names[d.ID] = clean(d.Name)
	}
	switch r.ScopeType {
	case "group":
		doc.ScopeName = clean(r.ScopeValue)
	case "device":
		doc.ScopeName = clean(r.ScopeValue) // the id, if the device no longer exists
		if len(devices) == 1 {
			doc.ScopeName = names[devices[0].ID]
		}
	}

	// Availability: the public status page's algorithm and query
	// (statuspage view: OfflineIntervals + deviceUptime) over [start, end).
	for _, d := range devices {
		down, err := st.OfflineIntervals(ctx, d.ID, start, end)
		if err != nil {
			return nil, err
		}
		if pct := statuspage.DeviceUptime(down, d.CreatedAt, start, end); pct != nil {
			doc.Availability = append(doc.Availability, AvailabilityRow{DeviceID: d.ID, DeviceName: names[d.ID], Percent: *pct})
		}
	}
	sort.SliceStable(doc.Availability, func(i, j int) bool {
		return doc.Availability[i].Percent < doc.Availability[j].Percent // devices are already ordered by name
	})

	// Alerts fired during the period: the alerts the panel lists
	// (GET /api/v1/alerts) with start <= fired_at < end.
	counts, err := st.AlertCountsFired(ctx, start, end)
	if err != nil {
		return nil, err
	}
	byDevice := map[int64]*AlertDeviceRow{}
	for _, c := range counts {
		_, known := names[c.DeviceID]
		if !known && !(c.DeviceID == 0 && withHub) {
			continue
		}
		if c.Severity != "critical" && c.Severity != "warning" && c.Severity != "info" {
			continue
		}
		row := byDevice[c.DeviceID]
		if row == nil {
			row = &AlertDeviceRow{DeviceID: c.DeviceID, DeviceName: names[c.DeviceID]}
			byDevice[c.DeviceID] = row
		}
		addAlerts(&row.Total, &row.Critical, &row.Warning, &row.Info, c)
		addAlerts(&doc.Alerts.Total, &doc.Alerts.Critical, &doc.Alerts.Warning, &doc.Alerts.Info, c)
	}
	for id, row := range byDevice {
		if id != 0 {
			doc.Alerts.TopDevices = append(doc.Alerts.TopDevices, *row)
		}
	}
	sort.Slice(doc.Alerts.TopDevices, func(i, j int) bool {
		a, b := doc.Alerts.TopDevices[i], doc.Alerts.TopDevices[j]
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
	if len(doc.Alerts.TopDevices) > topAlertDevices {
		doc.Alerts.TopDevices = doc.Alerts.TopDevices[:topAlertDevices]
	}

	if len(ids) > 0 {
		// CPU, memory, disk: the same query as GET /api/v1/devices/{id}/metrics
		// with from=start and to=end-1 (QueryRange includes to).
		metricList := []string{metricCPU, metricMem, metricDisk}
		cur, err := st.QueryRange(ctx, ids, metricList, nil, start, end-1)
		if err != nil {
			return nil, err
		}
		prev, err := st.QueryRange(ctx, ids, metricList, nil, prevStart, start-1)
		if err != nil {
			return nil, err
		}
		curStats, prevStats := statsByDevice(cur), statsByDevice(prev)
		for _, d := range devices {
			c, ok := curStats[d.ID]
			if !ok {
				continue
			}
			pv := prevStats[d.ID]
			doc.Resources = append(doc.Resources, ResourceRow{
				DeviceID: d.ID, DeviceName: names[d.ID],
				CPU:  stat(c[metricCPU], pv[metricCPU]),
				Mem:  stat(c[metricMem], pv[metricMem]),
				Disk: stat(c[metricDisk], pv[metricDisk]),
			})
		}

		// Disk-full forecasts: the attention list's query, staleness check
		// and limits, taken at the end of the period instead of now.
		disks, err := st.QueryRange(ctx, ids, []string{metricDisk}, nil, end-forecastWindow.Milliseconds(), end)
		if err != nil {
			return nil, err
		}
		for _, sd := range disks {
			if end-newestTS(sd.Points) > forecastStaleAfter.Milliseconds() {
				continue
			}
			days, ok := attention.DaysUntilFull(sd.Points, end)
			if !ok || days > forecastHorizon {
				continue
			}
			doc.DiskForecasts = append(doc.DiskForecasts, ForecastRow{
				DeviceID: sd.DeviceID, DeviceName: names[sd.DeviceID], Mount: clean(sd.Label), Days: round(days, 1)})
		}
		sort.SliceStable(doc.DiskForecasts, func(i, j int) bool { return doc.DiskForecasts[i].Days < doc.DiskForecasts[j].Days })
	}

	// Certificates and domains, as of their most recent check: the attention
	// list's query and limit.
	probes, err := st.ListExpiryProbes(ctx)
	if err != nil {
		return nil, err
	}
	for _, pr := range probes {
		_, known := names[pr.DeviceID]
		if pr.DaysLeft >= expiryWithinDays || !(known || (pr.DeviceID == 0 && withHub)) {
			continue
		}
		doc.Expiring = append(doc.Expiring, ExpiryRow{ProbeID: pr.ID, Name: clean(pr.Name), Kind: pr.Kind,
			DeviceID: pr.DeviceID, DeviceName: names[pr.DeviceID], DaysLeft: round(pr.DaysLeft, 1)})
	}
	sort.SliceStable(doc.Expiring, func(i, j int) bool { return doc.Expiring[i].DaysLeft < doc.Expiring[j].DaysLeft })

	// Traffic of the billing cycle containing now: what
	// GET /api/v1/devices/{id}/traffic shows (traffic.StatusAt).
	plans, err := st.ListTrafficPlans(ctx)
	if err != nil {
		return nil, err
	}
	nowMS := now.UnixMilli()
	for i := range plans {
		pl := &plans[i]
		if _, known := names[pl.DeviceID]; !known {
			continue
		}
		latest, err := st.LatestTrafficUsage(ctx, pl.DeviceID)
		if err != nil {
			return nil, err
		}
		s := traffic.StatusAt(pl, latest, nowMS)
		row := TrafficRow{DeviceID: pl.DeviceID, DeviceName: names[pl.DeviceID], CycleStart: s.Usage.CycleStart,
			UsedBytes: s.Used, QuotaBytes: pl.QuotaBytes}
		if s.QuotaPct != nil {
			row.Percent = ptr(round(*s.QuotaPct, 2))
		}
		doc.Traffic = append(doc.Traffic, row)
	}
	sort.SliceStable(doc.Traffic, func(i, j int) bool {
		if doc.Traffic[i].DeviceName != doc.Traffic[j].DeviceName {
			return doc.Traffic[i].DeviceName < doc.Traffic[j].DeviceName
		}
		return doc.Traffic[i].DeviceID < doc.Traffic[j].DeviceID
	})
	return doc, nil
}
