// Package promexport serves the hub's aggregated Prometheus endpoint, GET /metrics.
package promexport

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"sort"
	"strconv"
	"sync"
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
//
// Scrapes that overlap share one build: while a build is in flight, further
// scrapes wait for it and write the same body, so parallel scrapes by any
// number of token holders cost one set of store reads and one buffer. There
// is no cache: a scrape that starts after a build has finished reads again.
type Exporter struct {
	opt  Options
	load func(ctx context.Context, sinceMS int64) (*store.PromData, error)

	mu     sync.Mutex
	flight *build // the build in flight, nil if none

	onJoin func() // test hook: a scrape joined the build in flight
}

// build is one shared rendering of the exposition.
type build struct {
	done chan struct{} // closed when body and err are set
	body []byte
	err  error
}

// buildTimeout bounds a shared build. The build is detached from the
// request that started it (others may be waiting for it), so without a
// bound a stuck store read would hold the flight, and every later scrape,
// forever. Like network deadlines it is real time, not the injected clock:
// it limits wall-clock work, and a fake clock that never advances would
// never fire it. A variable so tests can shorten it.
var buildTimeout = 60 * time.Second

var errBuildPanicked = errors.New("promexport: building the exposition panicked")

// New returns an Exporter.
func New(o Options) *Exporter {
	return &Exporter{opt: o, load: o.Store.PromSnapshot}
}

// RegisterRoutes adds GET /metrics. Any role may scrape, but only with a
// bearer token: an API token (ovp_pat_) or a phone token (ovp_mob_). A
// cookie session gets 403 token_required; a widget token is refused by
// authentication itself.
func (e *Exporter) RegisterRoutes(srv *api.Server) {
	srv.Handle("GET /metrics", auth.RoleViewer, e.handle)
}

func (e *Exporter) handle(w http.ResponseWriter, r *http.Request) error {
	p, ok := auth.FromContext(r.Context())
	if !ok || !p.ViaToken {
		return api.Error(http.StatusForbidden, "token_required",
			"GET /metrics needs a token: Authorization: Bearer ovp_pat_... (or a phone token, ovp_mob_...)")
	}
	body, err := e.shared(r.Context())
	if err != nil {
		return err
	}
	w.Header().Set("Content-Type", promtext.ContentType)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body)
	return nil
}

// Export writes the whole exposition to out.
func (e *Exporter) Export(ctx context.Context, out io.Writer) error {
	body, err := e.shared(ctx)
	if err != nil {
		return err
	}
	_, err = out.Write(body)
	return err
}

// shared returns the body of the build in flight, or starts one. The build
// runs without the starting request's cancellation, because other scrapes
// may be waiting for it, but for at most buildTimeout; a waiting scrape
// still gives up when its own ctx ends. The returned body is shared and must not be modified.
func (e *Exporter) shared(ctx context.Context) ([]byte, error) {
	e.mu.Lock()
	if b := e.flight; b != nil {
		e.mu.Unlock()
		if e.onJoin != nil {
			e.onJoin()
		}
		select {
		case <-b.done:
			return b.body, b.err
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	b := &build{done: make(chan struct{}), err: errBuildPanicked}
	e.flight = b
	e.mu.Unlock()
	defer func() {
		e.mu.Lock()
		e.flight = nil
		e.mu.Unlock()
		close(b.done)
	}()
	// Detached from the starting request (others may wait for this build),
	// but bounded by buildTimeout.
	bctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), buildTimeout)
	defer cancel()
	var buf bytes.Buffer
	if err := e.render(bctx, &buf); err != nil {
		b.body, b.err = nil, err
	} else {
		b.body, b.err = buf.Bytes(), nil
	}
	return b.body, b.err
}

// render writes the whole exposition to out.
func (e *Exporter) render(ctx context.Context, out io.Writer) error {
	// One read transaction, so devices, probes and series agree.
	snap, err := e.load(ctx, e.opt.Clock.Now().Add(-MaxAge).UnixMilli())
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
// Several internal names can map to one exported name (net.rx_total,
// net_rx.total, net.rx.total). No internal name decides for the others:
// TYPE depends on the exported name only (familyType), and HELP names the
// proto/metrics registry metric of the family, or the smallest internal name
// when the family has none. Every row therefore fits the family's type and
// none is dropped for it, so a look-alike sent by one device cannot change
// or remove another device's series. Per device and label one row is kept,
// the one with the smallest internal name: a look-alike can only shadow its
// own device's rows.
func writeSeriesFamily(w *promtext.Writer, name string, rows []store.LatestRow) {
	help, ok := registered[name]
	if !ok {
		help = rows[0].Metric
		for i := range rows {
			help = min(help, rows[i].Metric)
		}
	}
	w.Family(name, familyType(name, rows[0].Metric), "OmniViewPlus metric "+help)
	var prev *store.LatestRow
	for i := range rows {
		r := &rows[i]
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
