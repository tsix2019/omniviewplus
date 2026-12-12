// Package promexport serves the hub's aggregated Prometheus endpoint, GET /metrics.
package promexport

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"sort"
	"strconv"
	"time"

	"github.com/tsix2019/omniviewplus/hub/api"
	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/clock"
	"github.com/tsix2019/omniviewplus/internal/promtext"
)

// MaxAge bounds which series are exported: only those updated within this
// window. The slowest collector reports every 6 hours.
const MaxAge = 24 * time.Hour

const (
	nameDeviceUp     = "ovp_device_up"
	nameProbeUp      = "ovp_probe_up"
	nameProbeLatency = "ovp_probe_latency_ms"
	nameAlertsFiring = "ovp_alerts_firing"
)

var fixedNames = map[string]bool{
	nameDeviceUp: true, nameProbeUp: true, nameProbeLatency: true, nameAlertsFiring: true,
}

// Options configures an Exporter.
type Options struct {
	Store  *store.Store
	Clock  clock.Clock
	Online func(deviceID int64) bool
}

// Exporter renders the latest value of every series in the text exposition format.
type Exporter struct{ opt Options }

// New returns an Exporter.
func New(o Options) *Exporter { return &Exporter{opt: o} }

// RegisterRoutes adds GET /metrics. Any role may scrape, but only with an API token.
func (e *Exporter) RegisterRoutes(srv *api.Server) {
	srv.Handle("GET /metrics", auth.RoleViewer, e.handle)
}

func (e *Exporter) handle(w http.ResponseWriter, r *http.Request) error {
	p, ok := auth.FromContext(r.Context())
	if !ok || !p.ViaToken {
		return api.Error(http.StatusForbidden, "token_required",
			"GET /metrics needs an API token: Authorization: Bearer ovp_pat_...")
	}
	var buf bytes.Buffer
	if err := e.Export(r.Context(), &buf); err != nil {
		return err
	}
	w.Header().Set("Content-Type", promtext.ContentType)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(buf.Bytes())
	return nil
}

// Export writes the whole exposition to w.
func (e *Exporter) Export(ctx context.Context, out io.Writer) error {
	// One read transaction, so devices, probes and series agree.
	snap, err := e.opt.Store.PromSnapshot(ctx, e.opt.Clock.Now().Add(-MaxAge).UnixMilli())
	if err != nil {
		return err
	}
	rows, devices, probes := snap.Series, snap.Devices, snap.Probes
	latencies, firing := snap.Latencies, snap.Firing

	w := promtext.NewWriter(out)

	// ---- series ----
	// rows is filtered and sorted in place; names[i] is the exported name of rows[i].
	names := make([]string, 0, len(rows))
	kept := rows[:0]
	for _, r := range rows {
		if n := promtext.MetricName(r.Metric); !fixedNames[n] {
			kept = append(kept, r)
			names = append(names, n)
		}
	}
	series := seriesOrder{rows: kept, names: names}
	sort.Sort(series)
	for start := 0; start < len(kept); {
		end := start + 1
		for end < len(kept) && names[end] == names[start] {
			end++
		}
		writeSeriesFamily(w, names[start], kept[start:end])
		start = end
	}

	// ---- devices ----
	sort.Slice(devices, func(i, j int) bool { return devices[i].ID < devices[j].ID })
	deviceName := make(map[int64]string, len(devices))
	w.Family(nameDeviceUp, "gauge", "Whether the device's agent is connected to the hub (1) or not (0).")
	for _, d := range devices {
		deviceName[d.ID] = d.Name
		up := 0.0
		if e.opt.Online != nil && e.opt.Online(d.ID) {
			up = 1
		}
		w.Sample(nameDeviceUp, []promtext.Label{
			{Name: "device", Value: d.Name},
			{Name: "device_id", Value: strconv.FormatInt(d.ID, 10)},
		}, up, 0)
	}

	// ---- probes ----
	sort.Slice(probes, func(i, j int) bool { return probes[i].ID < probes[j].ID })
	probeLabels := func(p store.Probe) []promtext.Label {
		dev, devID := "", ""
		if p.DeviceID != 0 { // 0: executed by the hub itself
			dev, devID = deviceName[p.DeviceID], strconv.FormatInt(p.DeviceID, 10)
		}
		return []promtext.Label{
			{Name: "probe", Value: p.Name},
			{Name: "probe_id", Value: strconv.FormatInt(p.ID, 10)},
			{Name: "kind", Value: p.Kind},
			{Name: "device", Value: dev},
			{Name: "device_id", Value: devID},
		}
	}
	active := probes[:0:0]
	for _, p := range probes {
		if p.Enabled && p.LastOK != nil {
			active = append(active, p)
		}
	}
	w.Family(nameProbeUp, "gauge", "Result of the probe's most recent check: 1 passed, 0 failed.")
	for _, p := range active {
		v := 0.0
		if *p.LastOK {
			v = 1
		}
		w.Sample(nameProbeUp, probeLabels(p), v, 0)
	}
	w.Family(nameProbeLatency, "gauge", "Latency of the probe's most recent check in milliseconds.")
	for _, p := range active {
		if ms, ok := latencies[p.ID]; ok {
			w.Sample(nameProbeLatency, probeLabels(p), float64(ms), 0)
		}
	}

	// ---- alerts ----
	w.Family(nameAlertsFiring, "gauge", "Number of alerts currently firing, by severity.")
	for _, sev := range []string{"info", "warning", "critical"} {
		w.Sample(nameAlertsFiring, []promtext.Label{{Name: "severity", Value: sev}}, float64(firing[sev]), 0)
	}

	return w.Flush()
}

// seriesOrder sorts series rows by exported name, device, label and internal
// name, swapping the rows and their exported names together.
type seriesOrder struct {
	rows  []store.LatestRow
	names []string
}

func (o seriesOrder) Len() int { return len(o.rows) }
func (o seriesOrder) Swap(i, j int) {
	o.rows[i], o.rows[j] = o.rows[j], o.rows[i]
	o.names[i], o.names[j] = o.names[j], o.names[i]
}
func (o seriesOrder) Less(i, j int) bool {
	a, b := &o.rows[i], &o.rows[j]
	switch {
	case o.names[i] != o.names[j]:
		return o.names[i] < o.names[j]
	case a.DeviceID != b.DeviceID:
		return a.DeviceID < b.DeviceID
	case a.Label != b.Label:
		return a.Label < b.Label
	default:
		return a.Metric < b.Metric
	}
}

// writeSeriesFamily writes one family from its rows, sorted by seriesOrder.
// Several internal names can map to one exported name (net.rx_total and
// net_rx.total). The smallest internal name of the family, which is the
// dotted one because '.' sorts before '_', sets TYPE and HELP, and rows of
// a different type are dropped, so no device's look-alike name decides the
// type of another device's series. Of the remaining rows, one per device
// and label is kept: the one with the smallest internal name.
func writeSeriesFamily(w *promtext.Writer, name string, rows []store.LatestRow) {
	canon := rows[0].Metric
	for i := range rows {
		canon = min(canon, rows[i].Metric)
	}
	typ := promtext.TypeFor(canon)
	w.Family(name, typ, "OmniViewPlus metric "+canon)
	var prev *store.LatestRow
	for i := range rows {
		r := &rows[i]
		if r.Metric != canon && promtext.TypeFor(r.Metric) != typ {
			continue
		}
		if prev != nil && r.DeviceID == prev.DeviceID && r.Label == prev.Label {
			continue
		}
		prev = r
		w.Sample(name, []promtext.Label{
			{Name: "device", Value: r.Device},
			{Name: "device_id", Value: strconv.FormatInt(r.DeviceID, 10)},
			{Name: "label", Value: r.Label},
		}, r.Value, r.TS)
	}
}
