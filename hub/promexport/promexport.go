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
	st := e.opt.Store
	rows, err := st.LatestAll(ctx, e.opt.Clock.Now().Add(-MaxAge).UnixMilli())
	if err != nil {
		return err
	}
	devices, err := st.ListDevices(ctx)
	if err != nil {
		return err
	}
	probes, err := st.ListProbes(ctx, 0)
	if err != nil {
		return err
	}
	latencies, err := st.LatestProbeLatencies(ctx)
	if err != nil {
		return err
	}
	firing, err := st.FiringAlertCountsBySeverity(ctx)
	if err != nil {
		return err
	}

	w := promtext.NewWriter(out)

	// ---- series ----
	type item struct {
		name string
		row  store.LatestRow
	}
	items := make([]item, 0, len(rows))
	for _, r := range rows {
		if n := promtext.MetricName(r.Metric); !fixedNames[n] {
			items = append(items, item{name: n, row: r})
		}
	}
	sort.Slice(items, func(i, j int) bool {
		a, b := items[i], items[j]
		switch {
		case a.name != b.name:
			return a.name < b.name
		case a.row.DeviceID != b.row.DeviceID:
			return a.row.DeviceID < b.row.DeviceID
		case a.row.Label != b.row.Label:
			return a.row.Label < b.row.Label
		default:
			return a.row.Metric < b.row.Metric
		}
	})
	var prevName string
	var prevDevice int64
	var prevLabel string
	for _, it := range items {
		newFamily := it.name != prevName
		if newFamily {
			w.Family(it.name, promtext.TypeFor(it.row.Metric), "OmniViewPlus metric "+it.row.Metric)
		} else if it.row.DeviceID == prevDevice && it.row.Label == prevLabel {
			continue // two internal metrics map to the same exported name; keep the first
		}
		prevName, prevDevice, prevLabel = it.name, it.row.DeviceID, it.row.Label
		w.Sample(it.name, []promtext.Label{
			{Name: "device", Value: it.row.Device},
			{Name: "device_id", Value: strconv.FormatInt(it.row.DeviceID, 10)},
			{Name: "label", Value: it.row.Label},
		}, it.row.Value, it.row.TS)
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
