package api

import (
	"encoding/json"
	"net/http"
	"sort"
	"strconv"

	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/proto/metrics"
	"github.com/tsix2019/omniviewplus/proto/validate"
)

func init() { registrars = append(registrars, (*Server).registerDeviceReadRoutes) }

func (s *Server) registerDeviceReadRoutes() {
	s.Handle("GET /api/v1/overview", auth.RoleViewer, s.handleOverview)
	s.Handle("GET /api/v1/devices/{id}", auth.RoleViewer, s.handleGetDevice)
	s.Handle("GET /api/v1/devices/{id}/series", auth.RoleViewer, s.handleDeviceSeries)
	s.Handle("GET /api/v1/devices/{id}/metrics", auth.RoleViewer, s.handleDeviceMetrics)
	s.Handle("GET /api/v1/metrics", auth.RoleViewer, s.handleMetrics)
	s.Handle("GET /api/v1/devices/{id}/inventory", auth.RoleViewer, s.handleDeviceInventory)
}

const (
	maxMetricsPerQuery = 20
	maxQuerySpanMS     = 400 * 24 * 3600_000 // longest history range one request may ask for
)

// Fan-out caps of a metrics request. QueryRange's raw tier has no point cap,
// so the number of series must be bounded before any sample is read. They are
// variables only so that tests can lower them; production values are fixed.
var (
	maxQueryDevices = 500 // most `device` values one request may name
	maxQuerySeries  = 300 // most series one request may match
)

// deviceJSON is the Device schema.
type deviceJSON struct {
	ID           int64    `json:"id"`
	Name         string   `json:"name"`
	Group        string   `json:"group"`
	Note         string   `json:"note"`
	Hostname     string   `json:"hostname"`
	OS           string   `json:"os"`
	Arch         string   `json:"arch"`
	Platform     string   `json:"platform"`
	Kernel       string   `json:"kernel"`
	AgentVersion string   `json:"agent_version"`
	InstallType  string   `json:"install_type"`
	Unsupported  []string `json:"unsupported"`
	LastSeen     int64    `json:"last_seen"`
	LastIP       string   `json:"last_ip"`
	CreatedAt    int64    `json:"created_at"`
	Online       bool     `json:"online"`
	Status       string   `json:"status"`
	Capabilities []string `json:"capabilities"` // v0.2; never null
}

// deviceStatus derives online and status ("online" | "offline" | "never").
func (s *Server) deviceStatus(d *store.Device) (bool, string) {
	switch {
	case s.ing.Online(d.ID):
		return true, "online"
	case d.LastSeen == 0:
		return false, "never"
	}
	return false, "offline"
}

func (s *Server) toDeviceJSON(d *store.Device) deviceJSON {
	online, status := s.deviceStatus(d)
	uns := d.Unsupported
	if uns == nil {
		uns = []string{}
	}
	return deviceJSON{
		ID: d.ID, Name: d.Name, Group: d.Group, Note: d.Note, Hostname: d.Hostname, OS: d.OS, Arch: d.Arch,
		Platform: d.Platform, Kernel: d.Kernel, AgentVersion: d.AgentVersion, InstallType: d.InstallType,
		Unsupported: uns, LastSeen: d.LastSeen, LastIP: d.LastIP, CreatedAt: d.CreatedAt,
		Online: online, Status: status, Capabilities: []string{},
	}
}

// deviceSummaryJSON is the DeviceSummary schema.
type deviceSummaryJSON struct {
	ID            int64    `json:"id"`
	Name          string   `json:"name"`
	Group         string   `json:"group"`
	Note          string   `json:"note"`
	Hostname      string   `json:"hostname"`
	OS            string   `json:"os"`
	Arch          string   `json:"arch"`
	Platform      string   `json:"platform"`
	AgentVersion  string   `json:"agent_version"`
	LastIP        string   `json:"last_ip"`
	LastSeen      int64    `json:"last_seen"`
	Online        bool     `json:"online"`
	Status        string   `json:"status"`
	CPU           *float64 `json:"cpu"`
	Mem           *float64 `json:"mem"`
	DiskMax       *float64 `json:"disk_max"`
	RxBps         *float64 `json:"rx_bps"`
	TxBps         *float64 `json:"tx_bps"`
	Uptime        *float64 `json:"uptime"`
	ProbesTotal   int      `json:"probes_total"`
	ProbesFailing int      `json:"probes_failing"`
	AlertsFiring  int      `json:"alerts_firing"`
}

type overviewSummaryJSON struct {
	Total          int `json:"total"`
	Online         int `json:"online"`
	Offline        int `json:"offline"`
	NeverConnected int `json:"never_connected"`
	FiringAlerts   int `json:"firing_alerts"`
	FailingProbes  int `json:"failing_probes"`
}

type overviewJSON struct {
	Summary overviewSummaryJSON `json:"summary"`
	Groups  []string            `json:"groups"`
	Devices []deviceSummaryJSON `json:"devices"`
}

// latestOf reads one cached latest value; nil when the series does not exist.
func (s *Server) latestOf(deviceID int64, metric, label string) *float64 {
	l, ok := s.d.Store.LatestValue(deviceID, metric, label)
	if !ok {
		return nil
	}
	v := l.Value
	return &v
}

func (s *Server) handleOverview(w http.ResponseWriter, r *http.Request) error {
	ctx := r.Context()
	devices, err := s.d.Store.ListDevices(ctx)
	if err != nil {
		return err
	}
	probes, err := s.d.Store.ListProbes(ctx, 0)
	if err != nil {
		return err
	}
	alerts, err := s.d.Store.FiringAlertCounts(ctx)
	if err != nil {
		return err
	}
	probesTotal, probesFailing := map[int64]int{}, map[int64]int{}
	for _, p := range probes {
		if !p.Enabled {
			continue
		}
		probesTotal[p.DeviceID]++
		if p.LastOK != nil && !*p.LastOK {
			probesFailing[p.DeviceID]++
		}
	}

	out := overviewJSON{Groups: []string{}, Devices: make([]deviceSummaryJSON, 0, len(devices))}
	groups := map[string]bool{}
	for i := range devices {
		d := &devices[i]
		online, status := s.deviceStatus(d)
		row := deviceSummaryJSON{
			ID: d.ID, Name: d.Name, Group: d.Group, Note: d.Note, Hostname: d.Hostname, OS: d.OS, Arch: d.Arch,
			Platform: d.Platform, AgentVersion: d.AgentVersion, LastIP: d.LastIP, LastSeen: d.LastSeen,
			Online: online, Status: status,
			ProbesTotal: probesTotal[d.ID], ProbesFailing: probesFailing[d.ID], AlertsFiring: alerts[d.ID],
		}
		if online { // stale numbers of an offline device would mislead
			row.CPU = s.latestOf(d.ID, metrics.CPUUsage, "")
			row.Mem = s.latestOf(d.ID, metrics.MemUsage, "")
			row.RxBps = s.latestOf(d.ID, metrics.NetRxBPS, "")
			row.TxBps = s.latestOf(d.ID, metrics.NetTxBPS, "")
			row.Uptime = s.latestOf(d.ID, metrics.Uptime, "")
			for _, l := range s.d.Store.LatestLabels(d.ID, metrics.DiskUsage) {
				if v := l.Value; row.DiskMax == nil || v > *row.DiskMax {
					row.DiskMax = &v
				}
			}
		}
		out.Devices = append(out.Devices, row)

		out.Summary.Total++
		switch status {
		case "online":
			out.Summary.Online++
		case "offline":
			out.Summary.Offline++
		default:
			out.Summary.NeverConnected++
		}
		out.Summary.FiringAlerts += row.AlertsFiring
		out.Summary.FailingProbes += row.ProbesFailing
		if d.Group != "" && !groups[d.Group] {
			groups[d.Group] = true
			out.Groups = append(out.Groups, d.Group)
		}
	}
	// Probes the hub runs itself and their alerts have no device (key 0);
	// they belong to no row but count in the totals.
	out.Summary.FiringAlerts += alerts[0]
	out.Summary.FailingProbes += probesFailing[0]
	sort.Strings(out.Groups)
	WriteJSON(w, http.StatusOK, out)
	return nil
}

type latestJSON struct {
	Metric string  `json:"metric"`
	Label  string  `json:"label"`
	TS     int64   `json:"ts"`
	Value  float64 `json:"value"`
}

// deviceFromPath loads the device named by the {id} wildcard.
func (s *Server) deviceFromPath(r *http.Request) (*store.Device, error) {
	id, err := pathID(r, "id")
	if err != nil {
		return nil, err
	}
	return s.d.Store.GetDevice(r.Context(), id)
}

func (s *Server) handleGetDevice(w http.ResponseWriter, r *http.Request) error {
	d, err := s.deviceFromPath(r)
	if err != nil {
		return err
	}
	dev, err := s.toDeviceJSONWithCaps(r.Context(), d)
	if err != nil {
		return err
	}
	latest, err := s.d.Store.LatestByDevice(r.Context(), d.ID)
	if err != nil {
		return err
	}
	items := make([]latestJSON, 0, len(latest))
	for _, l := range latest {
		items = append(items, latestJSON{Metric: l.Metric, Label: l.Label, TS: l.TS, Value: l.Value})
	}
	WriteJSON(w, http.StatusOK, map[string]any{"device": dev, "latest": items})
	return nil
}

type seriesInfoJSON struct {
	Metric    string  `json:"metric"`
	Label     string  `json:"label"`
	LastTS    int64   `json:"last_ts"`
	LastValue float64 `json:"last_value"`
}

func (s *Server) handleDeviceSeries(w http.ResponseWriter, r *http.Request) error {
	d, err := s.deviceFromPath(r)
	if err != nil {
		return err
	}
	latest, err := s.d.Store.LatestByDevice(r.Context(), d.ID)
	if err != nil {
		return err
	}
	items := make([]seriesInfoJSON, 0, len(latest))
	for _, l := range latest {
		items = append(items, seriesInfoJSON{Metric: l.Metric, Label: l.Label, LastTS: l.TS, LastValue: l.Value})
	}
	WriteJSON(w, http.StatusOK, newList(items))
	return nil
}

type metricPointJSON struct {
	TS  int64   `json:"ts"`
	Avg float64 `json:"avg"`
	Max float64 `json:"max"`
}

type metricSeriesJSON struct {
	DeviceID int64             `json:"device_id"`
	Metric   string            `json:"metric"`
	Label    string            `json:"label"`
	Points   []metricPointJSON `json:"points"`
}

type metricsJSON struct {
	From   int64              `json:"from"`
	To     int64              `json:"to"`
	Series []metricSeriesJSON `json:"series"`
}

// labelParam distinguishes "no label parameter" (nil: every label) from
// "label=" (pointer to "": the unlabeled series).
func labelParam(r *http.Request) *string {
	vs, ok := r.URL.Query()["label"]
	if !ok || len(vs) == 0 {
		return nil
	}
	return &vs[0]
}

func metricNames(r *http.Request, max int) ([]string, error) {
	names := r.URL.Query()["metric"]
	if len(names) == 0 || len(names) > max {
		return nil, badRequest("metric is required (at most " + strconv.Itoa(max) + ")")
	}
	for _, n := range names {
		if !validate.MetricName(n) {
			return nil, badRequest("invalid metric name")
		}
	}
	return names, nil
}

func (s *Server) writeMetrics(w http.ResponseWriter, r *http.Request, deviceIDs []int64, metrics []string) error {
	from, to, err := rangeParams(r, s.d.Clock.Now().UnixMilli())
	if err != nil {
		return err
	}
	if to-from > maxQuerySpanMS {
		return badRequest("time range too long; at most 400 days")
	}
	n, err := s.d.Store.CountSeries(r.Context(), deviceIDs, metrics, labelParam(r))
	if err != nil {
		return err
	}
	if n > maxQuerySeries {
		return badRequest("too many series; narrow the devices, metrics or label")
	}
	data, err := s.d.Store.QueryRange(r.Context(), deviceIDs, metrics, labelParam(r), from, to)
	if err != nil {
		return err
	}
	out := metricsJSON{From: from, To: to, Series: make([]metricSeriesJSON, 0, len(data))}
	for _, sd := range data {
		pts := make([]metricPointJSON, 0, len(sd.Points))
		for _, p := range sd.Points {
			pts = append(pts, metricPointJSON{TS: p.TS, Avg: p.Avg, Max: p.Max})
		}
		out.Series = append(out.Series, metricSeriesJSON{DeviceID: sd.DeviceID, Metric: sd.Metric, Label: sd.Label, Points: pts})
	}
	WriteJSON(w, http.StatusOK, out)
	return nil
}

func (s *Server) handleDeviceMetrics(w http.ResponseWriter, r *http.Request) error {
	d, err := s.deviceFromPath(r)
	if err != nil {
		return err
	}
	metrics, err := metricNames(r, maxMetricsPerQuery)
	if err != nil {
		return err
	}
	return s.writeMetrics(w, r, []int64{d.ID}, metrics)
}

func (s *Server) handleMetrics(w http.ResponseWriter, r *http.Request) error {
	metrics, err := metricNames(r, 1)
	if err != nil {
		return err
	}
	var ids []int64
	if len(r.URL.Query()["device"]) > maxQueryDevices {
		return badRequest("too many devices; at most " + strconv.Itoa(maxQueryDevices))
	}
	for _, raw := range r.URL.Query()["device"] {
		id, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || id <= 0 {
			return badRequest("device must be a device id")
		}
		ids = append(ids, id)
	}
	if len(ids) == 0 {
		devices, err := s.d.Store.ListDevices(r.Context())
		if err != nil {
			return err
		}
		for _, d := range devices {
			ids = append(ids, d.ID)
		}
	}
	return s.writeMetrics(w, r, ids, metrics)
}

type inventoryJSON struct {
	Hardware          json.RawMessage `json:"hardware"`
	HardwareUpdatedAt *int64          `json:"hardware_updated_at"`
	NetInfo           json.RawMessage `json:"netinfo"`
	NetInfoUpdatedAt  *int64          `json:"netinfo_updated_at"`
}

func (s *Server) handleDeviceInventory(w http.ResponseWriter, r *http.Request) error {
	d, err := s.deviceFromPath(r)
	if err != nil {
		return err
	}
	items, err := s.d.Store.GetInventory(r.Context(), d.ID)
	if err != nil {
		return err
	}
	out := inventoryJSON{Hardware: json.RawMessage("null"), NetInfo: json.RawMessage("null")}
	for _, it := range items {
		if !json.Valid([]byte(it.JSON)) {
			continue
		}
		at := it.UpdatedAt
		switch it.Kind {
		case "hardware":
			out.Hardware, out.HardwareUpdatedAt = json.RawMessage(it.JSON), &at
		case "netinfo":
			out.NetInfo, out.NetInfoUpdatedAt = json.RawMessage(it.JSON), &at
		}
	}
	WriteJSON(w, http.StatusOK, out)
	return nil
}
