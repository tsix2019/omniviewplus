package mcpserver

import (
	"context"
	"encoding/json"
	"slices"
	"strconv"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/proto/metrics"
)

const (
	maxLatest    = 300 // series in get_device and list_metrics
	maxDevices   = 500 // list_devices
	maxAttention = 200 // get_attention
)

func (s *Server) registerTools() {
	addTool(s, &mcp.Tool{
		Name:  "list_devices",
		Title: "List devices",
		Description: "List monitored devices with their online state and key metrics: CPU and memory usage, " +
			"the fullest disk (disk_max_usage_percent and its mount point) and network rates. " +
			"Use it to answer questions such as which machine has the fullest disk. " +
			"At most 500 devices are returned; truncated is true when there are more, then filter by group or status.",
	}, s.listDevices)
	addTool(s, &mcp.Tool{
		Name:  "get_device",
		Title: "Get device details",
		Description: "Details of one device: system information, the latest value of every metric series " +
			"(at most 300; latest_truncated is true when there are more) and a hardware summary.",
	}, s.getDevice)
	addTool(s, &mcp.Tool{
		Name:  "query_metric",
		Title: "Query a metric",
		Description: "History of one metric series of a device over a time range ending now, downsampled to at most 200 points " +
			"(avg and max per point), with min, max and average over the range. Call list_metrics first to see metric names and labels.",
	}, s.queryMetric)
	addTool(s, &mcp.Tool{
		Name:        "list_alerts",
		Title:       "List alerts",
		Description: "Alerts, newest first. By default only alerts that are still firing.",
	}, s.listAlerts)
	addTool(s, &mcp.Tool{
		Name:  "list_probes",
		Title: "List probes",
		Description: "Availability probes (HTTP, TCP, process, DNS, TLS, ...) and the result of their last check. " +
			"At most 500 probes are returned; truncated is true when there are more, then narrow the list with device or failing_only.",
	}, s.listProbes)
	addTool(s, &mcp.Tool{
		Name:  "get_attention",
		Title: "Things that need attention",
		Description: "The hub's needs-attention list: unacknowledged alerts, disks filling up, expiring certificates and similar items. " +
			"At most 200 items; truncated is true when there are more.",
	}, s.getAttention)
	addTool(s, &mcp.Tool{
		Name:  "list_metrics",
		Title: "List metrics of a device",
		Description: "Metric names, units and labels available for one device. An empty label is the unlabelled series. " +
			"At most 300 series are listed; truncated is true when there are more.",
	}, s.listMetrics)
}

// ---------- inputs ----------

type listDevicesIn struct {
	Group  string `json:"group,omitempty" jsonschema:"only devices in this group (exact group name)"`
	Status string `json:"status,omitempty" jsonschema:"online or offline; omit for all devices"`
}

type deviceIn struct {
	Device string `json:"device" jsonschema:"device ID or exact device name"`
}

type queryMetricIn struct {
	Device string  `json:"device" jsonschema:"device ID or exact device name"`
	Metric string  `json:"metric" jsonschema:"metric name such as cpu.usage, mem.usage, disk.usage or net.rx_bps"`
	Label  *string `json:"label,omitempty" jsonschema:"series label such as a mount point or network interface; omit for the unlabelled or only series"`
	Range  string  `json:"range" jsonschema:"time span ending now: a number followed by m, h, d or w, for example 30m, 24h, 7d; 5m to 365d"`
}

type listAlertsIn struct {
	State  string `json:"state,omitempty" jsonschema:"firing (default), resolved or all"`
	Device string `json:"device,omitempty" jsonschema:"device ID or name; omit for all devices"`
	Limit  int    `json:"limit,omitempty" jsonschema:"maximum number of alerts, 1 to 200, default 50"`
}

type listProbesIn struct {
	Device      string `json:"device,omitempty" jsonschema:"device ID or name; omit for all probes including those run by the hub"`
	FailingOnly bool   `json:"failing_only,omitempty" jsonschema:"only enabled probes whose last check failed"`
}

type noInput struct{}

// ---------- outputs ----------

type deviceSummary struct {
	ID                  int64    `json:"id"`
	Name                string   `json:"name"`
	Group               string   `json:"group"`
	Online              bool     `json:"online"`
	OS                  string   `json:"os"`
	Platform            string   `json:"platform"`
	LastSeen            string   `json:"last_seen"`
	CPUUsagePercent     *float64 `json:"cpu_usage_percent"`
	MemUsagePercent     *float64 `json:"mem_usage_percent"`
	DiskMaxUsagePercent *float64 `json:"disk_max_usage_percent"`
	DiskMaxMount        string   `json:"disk_max_mount"`
	NetRxBytesPerSec    *float64 `json:"net_rx_bytes_per_sec"`
	NetTxBytesPerSec    *float64 `json:"net_tx_bytes_per_sec"`
}

type listDevicesOut struct {
	Devices   []deviceSummary `json:"devices"`
	Count     int             `json:"count"`
	Truncated bool            `json:"truncated"`
}

type seriesValue struct {
	Metric string  `json:"metric"`
	Label  string  `json:"label"`
	Value  float64 `json:"value"`
	Unit   string  `json:"unit"`
	At     string  `json:"at"`
}

type hwDisk struct {
	Name       string `json:"name"`
	Model      string `json:"model"`
	SizeBytes  int64  `json:"size_bytes"`
	Rotational bool   `json:"rotational"`
}

type hwNIC struct {
	Name      string `json:"name"`
	SpeedMbps int    `json:"speed_mbps"`
}

type hardwareSummary struct {
	CPUModel       string   `json:"cpu_model"`
	CPUCores       int      `json:"cpu_cores"`
	CPUThreads     int      `json:"cpu_threads"`
	MemoryBytes    int64    `json:"memory_bytes"`
	SwapBytes      int64    `json:"swap_bytes"`
	Virtualization string   `json:"virtualization"`
	Board          string   `json:"board"`
	Disks          []hwDisk `json:"disks"`
	NICs           []hwNIC  `json:"nics"`
	UpdatedAt      string   `json:"updated_at"`
}

type getDeviceOut struct {
	ID                 int64            `json:"id"`
	Name               string           `json:"name"`
	Group              string           `json:"group"`
	Online             bool             `json:"online"`
	Hostname           string           `json:"hostname"`
	OS                 string           `json:"os"`
	Platform           string           `json:"platform"`
	Kernel             string           `json:"kernel"`
	Arch               string           `json:"arch"`
	AgentVersion       string           `json:"agent_version"`
	InstallType        string           `json:"install_type"`
	LastSeen           string           `json:"last_seen"`
	UnsupportedMetrics []string         `json:"unsupported_metrics"`
	Latest             []seriesValue    `json:"latest"`
	LatestTruncated    bool             `json:"latest_truncated"`
	Hardware           *hardwareSummary `json:"hardware"`
}

type point struct {
	At  string  `json:"at"`
	Avg float64 `json:"avg"`
	Max float64 `json:"max"`
}

type queryMetricOut struct {
	DeviceID int64    `json:"device_id"`
	Device   string   `json:"device"`
	Metric   string   `json:"metric"`
	Label    string   `json:"label"`
	Unit     string   `json:"unit"`
	Range    string   `json:"range"`
	From     string   `json:"from"`
	To       string   `json:"to"`
	Points   []point  `json:"points"`
	Min      *float64 `json:"min"`
	Max      *float64 `json:"max"`
	Avg      *float64 `json:"avg"`
}

type alertOut struct {
	ID           int64    `json:"id"`
	DeviceID     int64    `json:"device_id"`
	DeviceName   string   `json:"device_name"`
	State        string   `json:"state"`
	Kind         string   `json:"kind"`
	Severity     string   `json:"severity"`
	Title        string   `json:"title"`
	Detail       string   `json:"detail"`
	Value        *float64 `json:"value"`
	FiredAt      string   `json:"fired_at"`
	ResolvedAt   string   `json:"resolved_at"`
	Acknowledged bool     `json:"acknowledged"`
}

type listAlertsOut struct {
	Alerts []alertOut `json:"alerts"`
	Count  int        `json:"count"`
}

type probeOut struct {
	ID            int64  `json:"id"`
	DeviceID      int64  `json:"device_id"`
	DeviceName    string `json:"device_name"`
	RunBy         string `json:"run_by"`
	Name          string `json:"name"`
	Kind          string `json:"kind"`
	Target        string `json:"target"`
	Status        string `json:"status"`
	LastCheckedAt string `json:"last_checked_at"`
}

type listProbesOut struct {
	Probes    []probeOut `json:"probes"`
	Count     int        `json:"count"`
	Truncated bool       `json:"truncated"`
}

type attentionOut struct {
	Items       []AttentionItem `json:"items"`
	Count       int             `json:"count"`
	Truncated   bool            `json:"truncated"`
	GeneratedAt string          `json:"generated_at"`
}

type metricInfo struct {
	Metric string   `json:"metric"`
	Unit   string   `json:"unit"`
	Labels []string `json:"labels"`
}

type listMetricsOut struct {
	DeviceID           int64        `json:"device_id"`
	Device             string       `json:"device"`
	Metrics            []metricInfo `json:"metrics"`
	Truncated          bool         `json:"truncated"`
	UnsupportedMetrics []string     `json:"unsupported_metrics"`
}

// ---------- handlers ----------

// cleanList cleans every string of xs (cleanText) and never returns nil.
func cleanList(xs []string) []string {
	out := make([]string, 0, len(xs))
	for _, x := range xs {
		out = append(out, cleanText(x))
	}
	return out
}

func (s *Server) latestValue(id int64, metric, label string) *float64 {
	if l, ok := s.d.Store.LatestValue(id, metric, label); ok {
		v := l.Value
		return &v
	}
	return nil
}

func (s *Server) summary(d store.Device, online bool) deviceSummary {
	sum := deviceSummary{
		ID: d.ID, Name: cleanText(d.Name), Group: cleanText(d.Group), Online: online,
		OS: cleanText(d.OS), Platform: cleanText(d.Platform),
		LastSeen:         timeString(d.LastSeen),
		CPUUsagePercent:  s.latestValue(d.ID, metrics.CPUUsage, ""),
		MemUsagePercent:  s.latestValue(d.ID, metrics.MemUsage, ""),
		NetRxBytesPerSec: s.latestValue(d.ID, metrics.NetRxBPS, ""),
		NetTxBytesPerSec: s.latestValue(d.ID, metrics.NetTxBPS, ""),
	}
	var mount string
	for _, l := range s.d.Store.LatestLabels(d.ID, metrics.DiskUsage) {
		// Ties go to the smaller mount point, so the answer does not depend
		// on map order.
		if sum.DiskMaxUsagePercent == nil || l.Value > *sum.DiskMaxUsagePercent ||
			(l.Value == *sum.DiskMaxUsagePercent && l.Label < mount) {
			v := l.Value
			sum.DiskMaxUsagePercent = &v
			mount = l.Label
		}
	}
	sum.DiskMaxMount = cleanText(mount)
	return sum
}

func (s *Server) listDevices(ctx context.Context, in listDevicesIn) (listDevicesOut, error) {
	switch in.Status {
	case "", "online", "offline":
	default:
		return listDevicesOut{}, userErrorf("status must be online or offline")
	}
	devs, err := s.d.Store.ListDevices(ctx)
	if err != nil {
		return listDevicesOut{}, err
	}
	out := listDevicesOut{Devices: []deviceSummary{}}
	for _, d := range devs {
		if in.Group != "" && d.Group != in.Group {
			continue
		}
		online := s.d.Online(d.ID)
		if (in.Status == "online" && !online) || (in.Status == "offline" && online) {
			continue
		}
		if len(out.Devices) == maxDevices {
			out.Truncated = true
			break
		}
		out.Devices = append(out.Devices, s.summary(d, online))
	}
	out.Count = len(out.Devices)
	return out, nil
}

// hardwareDoc is the part of the agent's hardware inventory (phase 1 spec,
// section 6.1) that is passed on. MAC and IP addresses are left out.
type hardwareDoc struct {
	Host struct {
		Virtualization string `json:"virtualization"`
	} `json:"host"`
	CPU struct {
		Model   string `json:"model"`
		Cores   int    `json:"cores"`
		Threads int    `json:"threads"`
	} `json:"cpu"`
	Memory struct {
		Total     int64 `json:"total"`
		SwapTotal int64 `json:"swap_total"`
	} `json:"memory"`
	Disks []struct {
		Name       string `json:"name"`
		Model      string `json:"model"`
		Size       int64  `json:"size"`
		Rotational bool   `json:"rotational"`
	} `json:"disks"`
	NICs []struct {
		Name      string `json:"name"`
		SpeedMbps int    `json:"speed_mbps"`
	} `json:"nics"`
	Board struct {
		Vendor  string `json:"vendor"`
		Product string `json:"product"`
	} `json:"board"`
}

func hardwareSummaryOf(js []byte, updatedAt int64) *hardwareSummary {
	var doc hardwareDoc
	if json.Unmarshal(js, &doc) != nil {
		return nil
	}
	h := &hardwareSummary{
		CPUModel: cleanText(doc.CPU.Model), CPUCores: doc.CPU.Cores, CPUThreads: doc.CPU.Threads,
		MemoryBytes: doc.Memory.Total, SwapBytes: doc.Memory.SwapTotal,
		Virtualization: cleanText(doc.Host.Virtualization),
		Board:          cleanText(doc.Board.Vendor + " " + doc.Board.Product),
		Disks:          []hwDisk{},
		NICs:           []hwNIC{},
		UpdatedAt:      timeString(updatedAt),
	}
	for _, d := range doc.Disks {
		h.Disks = append(h.Disks, hwDisk{Name: cleanText(d.Name), Model: cleanText(d.Model), SizeBytes: d.Size, Rotational: d.Rotational})
	}
	for _, n := range doc.NICs {
		h.NICs = append(h.NICs, hwNIC{Name: cleanText(n.Name), SpeedMbps: n.SpeedMbps})
	}
	return h
}

func (s *Server) getDevice(ctx context.Context, in deviceIn) (getDeviceOut, error) {
	d, err := resolveDevice(ctx, s.d.Store, in.Device)
	if err != nil {
		return getDeviceOut{}, err
	}
	latest, err := s.d.Store.LatestByDevice(ctx, d.ID)
	if err != nil {
		return getDeviceOut{}, err
	}
	out := getDeviceOut{
		ID: d.ID, Name: cleanText(d.Name), Group: cleanText(d.Group), Online: s.d.Online(d.ID),
		Hostname: cleanText(d.Hostname), OS: cleanText(d.OS), Platform: cleanText(d.Platform),
		Kernel: cleanText(d.Kernel), Arch: cleanText(d.Arch),
		AgentVersion: cleanText(d.AgentVersion), InstallType: cleanText(d.InstallType),
		LastSeen:           timeString(d.LastSeen),
		UnsupportedMetrics: cleanList(d.Unsupported),
		Latest:             []seriesValue{},
	}
	for _, l := range latest {
		if len(out.Latest) == maxLatest {
			out.LatestTruncated = true
			break
		}
		out.Latest = append(out.Latest, seriesValue{
			Metric: cleanText(l.Metric), Label: cleanText(l.Label), Value: l.Value, Unit: unitOf(l.Metric), At: timeString(l.TS),
		})
	}
	js, at, ok, err := s.d.Store.MCPInventory(ctx, d.ID, "hardware")
	if err != nil {
		return getDeviceOut{}, err
	}
	if ok {
		out.Hardware = hardwareSummaryOf(js, at)
	}
	return out, nil
}

// quoteList quotes the first max items (cleaned) for an error message.
func quoteList(items []string, max int) string {
	var parts []string
	for i, it := range items {
		if i == max {
			parts = append(parts, "…")
			break
		}
		parts = append(parts, strconv.Quote(cleanText(it)))
	}
	return strings.Join(parts, ", ")
}

func (s *Server) queryMetric(ctx context.Context, in queryMetricIn) (queryMetricOut, error) {
	d, err := resolveDevice(ctx, s.d.Store, in.Device)
	if err != nil {
		return queryMetricOut{}, err
	}
	span, err := parseRange(cutRunes(in.Range, 32))
	if err != nil {
		return queryMetricOut{}, err
	}
	latest, err := s.d.Store.LatestByDevice(ctx, d.ID)
	if err != nil {
		return queryMetricOut{}, err
	}
	var labels []string
	for _, l := range latest {
		if l.Metric == in.Metric {
			labels = append(labels, l.Label)
		}
	}
	name, metric := cleanText(d.Name), cutRunes(in.Metric, maxTextRunes)
	if len(labels) == 0 {
		return queryMetricOut{}, userErrorf("device %s has no metric %q; call list_metrics to see its metrics", name, metric)
	}
	var label string
	switch {
	case in.Label != nil:
		label = *in.Label
		if !slices.Contains(labels, label) {
			return queryMetricOut{}, userErrorf("metric %q of device %s has no label %q; labels: %s",
				metric, name, cutRunes(label, maxTextRunes), quoteList(labels, 20))
		}
	case slices.Contains(labels, ""):
		label = ""
	case len(labels) == 1:
		label = labels[0]
	default:
		return queryMetricOut{}, userErrorf("metric %q of device %s has several series; pass label, one of: %s", metric, name, quoteList(labels, 20))
	}

	to := s.d.Clock.Now().UnixMilli()
	from := to - span.Milliseconds()
	series, err := s.d.Store.QueryRange(ctx, []int64{d.ID}, []string{in.Metric}, &label, from, to)
	if err != nil {
		return queryMetricOut{}, err
	}
	var pts []store.Point
	if len(series) > 0 {
		pts = series[0].Points
	}
	out := queryMetricOut{
		DeviceID: d.ID, Device: name, Metric: cleanText(in.Metric), Label: cleanText(label), Unit: unitOf(in.Metric),
		Range: in.Range, From: timeString(from), To: timeString(to), Points: []point{},
	}
	for _, p := range downsample(pts, maxPoints) {
		out.Points = append(out.Points, point{At: timeString(p.TS), Avg: p.Avg, Max: p.Max})
	}
	if st, ok := statsOf(pts); ok {
		out.Min, out.Max, out.Avg = &st.Min, &st.Max, &st.Avg
	}
	return out, nil
}

func (s *Server) listAlerts(ctx context.Context, in listAlertsIn) (listAlertsOut, error) {
	state := in.State
	if state == "" {
		state = "firing"
	}
	switch state {
	case "firing", "resolved", "all":
	default:
		return listAlertsOut{}, userErrorf("state must be firing, resolved or all")
	}
	if in.Limit < 0 || in.Limit > 200 {
		return listAlertsOut{}, userErrorf("limit must be between 1 and 200")
	}
	var deviceID int64
	if in.Device != "" {
		d, err := resolveDevice(ctx, s.d.Store, in.Device)
		if err != nil {
			return listAlertsOut{}, err
		}
		deviceID = d.ID
	}
	rows, err := s.d.Store.MCPAlerts(ctx, store.MCPAlertFilter{State: state, DeviceID: deviceID, Limit: in.Limit})
	if err != nil {
		return listAlertsOut{}, err
	}
	out := listAlertsOut{Alerts: []alertOut{}}
	for _, a := range rows {
		o := alertOut{
			ID: a.ID, DeviceID: a.DeviceID, DeviceName: cleanText(a.DeviceName), State: "firing",
			Kind: cleanText(a.Kind), Severity: cleanText(a.Severity),
			Title: cleanFreeText(a.Title), Detail: cleanFreeDetail(a.Detail), Value: a.Value,
			FiredAt: timeString(a.FiredAt), Acknowledged: a.AckedAt != nil,
		}
		if a.ResolvedAt != nil {
			o.State = "resolved"
			o.ResolvedAt = timeString(*a.ResolvedAt)
		}
		out.Alerts = append(out.Alerts, o)
	}
	out.Count = len(out.Alerts)
	return out, nil
}

func (s *Server) listProbes(ctx context.Context, in listProbesIn) (listProbesOut, error) {
	var deviceID int64
	if in.Device != "" {
		d, err := resolveDevice(ctx, s.d.Store, in.Device)
		if err != nil {
			return listProbesOut{}, err
		}
		deviceID = d.ID
	}
	all, err := s.d.Store.MCPProbes(ctx, deviceID, in.FailingOnly)
	if err != nil {
		return listProbesOut{}, err
	}
	rows, truncated := capList(all, maxProbes)
	out := listProbesOut{Probes: []probeOut{}, Truncated: truncated}
	for _, p := range rows {
		o := probeOut{
			ID: p.ID, DeviceID: p.DeviceID, DeviceName: cleanText(p.DeviceName), RunBy: "agent",
			Name: cleanText(p.Name), Kind: cleanText(p.Kind),
			Target: redactTarget(p.Target), LastCheckedAt: timeString(p.LastCheckedAt),
		}
		if p.DeviceID == 0 {
			o.RunBy = "hub"
		}
		switch {
		case !p.Enabled:
			o.Status = "disabled"
		case p.LastOK == nil:
			o.Status = "unknown"
		case *p.LastOK:
			o.Status = "ok"
		default:
			o.Status = "failing"
		}
		out.Probes = append(out.Probes, o)
	}
	out.Count = len(out.Probes)
	return out, nil
}

func (s *Server) getAttention(ctx context.Context, _ noInput) (attentionOut, error) {
	if s.d.Attention == nil {
		return attentionOut{}, userErrorf("the needs-attention list is not available on this hub")
	}
	items, at, err := s.d.Attention(ctx)
	if err != nil {
		return attentionOut{}, err
	}
	base := strings.TrimRight(s.d.PublicURL, "/")
	items, truncated := capList(items, maxAttention)
	out := attentionOut{Items: []AttentionItem{}, Truncated: truncated, GeneratedAt: timeString(at)}
	for _, it := range items {
		it.Kind, it.Severity = cleanText(it.Kind), cleanText(it.Severity)
		it.Title, it.Detail = cleanFreeText(it.Title), cleanFreeDetail(it.Detail)
		it.Link = cleanText(it.Link)
		if base != "" && strings.HasPrefix(it.Link, "/") {
			it.Link = base + it.Link
		}
		out.Items = append(out.Items, it)
	}
	out.Count = len(out.Items)
	return out, nil
}

func (s *Server) listMetrics(ctx context.Context, in deviceIn) (listMetricsOut, error) {
	d, err := resolveDevice(ctx, s.d.Store, in.Device)
	if err != nil {
		return listMetricsOut{}, err
	}
	latest, err := s.d.Store.LatestByDevice(ctx, d.ID)
	if err != nil {
		return listMetricsOut{}, err
	}
	out := listMetricsOut{
		DeviceID: d.ID, Device: cleanText(d.Name), Metrics: []metricInfo{}, UnsupportedMetrics: cleanList(d.Unsupported),
	}
	latest, out.Truncated = capList(latest, maxLatest)
	for _, l := range latest { // sorted by metric, then label
		n := len(out.Metrics)
		if n == 0 || out.Metrics[n-1].Metric != cleanText(l.Metric) {
			out.Metrics = append(out.Metrics, metricInfo{Metric: cleanText(l.Metric), Unit: unitOf(l.Metric), Labels: []string{}})
			n++
		}
		out.Metrics[n-1].Labels = append(out.Metrics[n-1].Labels, cleanText(l.Label))
	}
	return out, nil
}
