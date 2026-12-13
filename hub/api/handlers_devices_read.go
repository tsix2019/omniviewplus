package api

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"sort"
	"strconv"
	"unicode/utf8"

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
	maxQuerySeries  = 300 // most series one request may match; one page of /api/v1/metrics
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

// DeviceStatus is the overview's status of a device: "online" while its
// agent is connected, "never" before its first connection, "offline"
// otherwise. The phone summary counts devices by it too.
func DeviceStatus(d *store.Device, connected bool) string {
	switch {
	case connected:
		return "online"
	case d.LastSeen == 0:
		return "never"
	}
	return "offline"
}

// DeviceLoad returns the latest cpu.usage, mem.usage and highest disk.usage
// of any mount point of the device, as the overview shows them; each is nil
// when the hub has no value. Show them for online devices only: the stale
// numbers of an offline device would mislead.
func DeviceLoad(st *store.Store, deviceID int64) (cpu, mem, diskMax *float64) {
	if l, ok := st.LatestValue(deviceID, metrics.CPUUsage, ""); ok {
		cpu = &l.Value
	}
	if l, ok := st.LatestValue(deviceID, metrics.MemUsage, ""); ok {
		mem = &l.Value
	}
	for _, l := range st.LatestLabels(deviceID, metrics.DiskUsage) {
		if v := l.Value; diskMax == nil || v > *diskMax {
			diskMax = &v
		}
	}
	return cpu, mem, diskMax
}

// deviceStatus derives online and status ("online" | "offline" | "never").
func (s *Server) deviceStatus(d *store.Device) (bool, string) {
	status := DeviceStatus(d, s.ing.Online(d.ID))
	return status == "online", status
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
			row.CPU, row.Mem, row.DiskMax = DeviceLoad(s.d.Store, d.ID)
			row.RxBps = s.latestOf(d.ID, metrics.NetRxBPS, "")
			row.TxBps = s.latestOf(d.ID, metrics.NetTxBPS, "")
			row.Uptime = s.latestOf(d.ID, metrics.Uptime, "")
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
	From       int64              `json:"from"`
	To         int64              `json:"to"`
	Series     []metricSeriesJSON `json:"series"`
	NextCursor *string            `json:"next_cursor"`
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

// maxCursorLen bounds the encoded cursor of /api/v1/metrics. It must admit
// every cursor encodeSeriesCursor can produce for a real series. The longest
// is 1146 bytes: a 19-digit id, a 64-character metric name and 128 label
// characters that JSON writes as six bytes each (U+2028 and U+2029 become
// \u2028 and \u2029; labels hold no control characters). 512 bytes, as first
// planned, would refuse the cursor after a label of 128 CJK characters.
const maxCursorLen = 1200

// encodeSeriesCursor turns the key of the last series of a page into the
// opaque next_cursor: base64url (no padding) of the JSON [device_id, metric, label].
func encodeSeriesCursor(k store.SeriesKey) string {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)                             // keep <, > and & at one byte
	_ = enc.Encode([]any{k.DeviceID, k.Metric, k.Label}) // cannot fail for these types
	return base64.RawURLEncoding.EncodeToString(bytes.TrimSuffix(b.Bytes(), []byte("\n")))
}

// seriesCursor reads the optional ?cursor= of /api/v1/metrics; nil means
// "from the start". Anything that encodeSeriesCursor could not have produced
// for a real series is refused, so a crafted cursor can only move the start
// of the page, never widen the query.
func seriesCursor(r *http.Request) (*store.SeriesKey, error) {
	vs := r.URL.Query()["cursor"]
	if len(vs) == 0 || (len(vs) == 1 && vs[0] == "") {
		return nil, nil
	}
	bad := badRequest("invalid cursor")
	if len(vs) > 1 || len(vs[0]) > maxCursorLen {
		return nil, bad
	}
	raw, err := base64.RawURLEncoding.Strict().DecodeString(vs[0])
	if err != nil {
		return nil, bad
	}
	var parts []json.RawMessage
	if err := json.Unmarshal(raw, &parts); err != nil || len(parts) != 3 {
		return nil, bad
	}
	var k store.SeriesKey
	if json.Unmarshal(parts[0], &k.DeviceID) != nil || k.DeviceID <= 0 {
		return nil, bad
	}
	// A JSON null would decode into "" without an error; require strings.
	if !isJSONString(parts[1]) || !isJSONString(parts[2]) ||
		json.Unmarshal(parts[1], &k.Metric) != nil || json.Unmarshal(parts[2], &k.Label) != nil {
		return nil, bad
	}
	if !validate.MetricName(k.Metric) || utf8.RuneCountInString(k.Label) > metrics.MaxLabelLen {
		return nil, bad
	}
	return &k, nil
}

func isJSONString(raw json.RawMessage) bool {
	return len(raw) > 0 && raw[0] == '"'
}

// writeMetrics answers a metrics query. paged selects the cross-device
// behaviour: at most maxQuerySeries series after the cursor, with a
// next_cursor when more follow. Otherwise (the per-device route) a query
// matching more than maxQuerySeries series is refused and next_cursor is null.
func (s *Server) writeMetrics(w http.ResponseWriter, r *http.Request, deviceIDs []int64, metricList []string, paged bool, after *store.SeriesKey) error {
	from, to, err := rangeParams(r, s.d.Clock.Now().UnixMilli())
	if err != nil {
		return err
	}
	if to-from > maxQuerySpanMS {
		return badRequest("time range too long; at most 400 days")
	}
	label := labelParam(r)
	out := metricsJSON{From: from, To: to}
	var data []store.SeriesData
	if paged {
		var next *store.SeriesKey
		data, next, err = s.d.Store.QueryRangePage(r.Context(), deviceIDs, metricList, label, from, to, after, maxQuerySeries)
		if err != nil {
			return err
		}
		if next != nil {
			c := encodeSeriesCursor(*next)
			out.NextCursor = &c
		}
	} else {
		n, err := s.d.Store.CountSeries(r.Context(), deviceIDs, metricList, label)
		if err != nil {
			return err
		}
		if n > maxQuerySeries {
			return badRequest("too many series; narrow the devices, metrics or label")
		}
		if data, err = s.d.Store.QueryRange(r.Context(), deviceIDs, metricList, label, from, to); err != nil {
			return err
		}
	}
	out.Series = make([]metricSeriesJSON, 0, len(data))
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
	return s.writeMetrics(w, r, []int64{d.ID}, metrics, false, nil)
}

// handleMetrics is the cross-device history (the board, dashboard charts).
// It pages by series; every page passes the same RoleViewer check.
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
	after, err := seriesCursor(r)
	if err != nil {
		return err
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
	return s.writeMetrics(w, r, ids, metrics, true, after)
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
