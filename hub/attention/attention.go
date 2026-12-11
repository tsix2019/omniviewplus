package attention

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/tsix2019/omniviewplus/hub/display"
	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/clock"
	"github.com/tsix2019/omniviewplus/internal/semver"
	"github.com/tsix2019/omniviewplus/proto/metrics"
)

// Item kinds, in the order used to break severity ties.
const (
	KindDiskForecast   = "disk_forecast"
	KindCertExpiring   = "cert_expiring"
	KindDomainExpiring = "domain_expiring"
	KindSmartWarning   = "smart_warning"
	KindPoolDegraded   = "pool_degraded"
	KindAgentOffline   = "agent_offline"
	KindAgentOutdated  = "agent_outdated"
	KindTrafficHigh    = "traffic_high"
	KindPkgUpdates     = "pkg_updates"
	KindFiringAlert    = "firing_alert"
)

const (
	SeverityCritical = "critical"
	SeverityWarning  = "warning"
	SeverityInfo     = "info"
)

// Metric names as defined by the phase 1 and phase 2 specs.
const (
	metricDiskUsage        = metrics.DiskUsage
	metricSmartHealth      = metrics.SmartHealth
	metricSmartReallocated = metrics.SmartReallocated
	metricSmartPending     = metrics.SmartPending
	metricSmartMediaErrors = metrics.SmartMediaErrors
	metricSmartWear        = metrics.SmartWearPct
	metricPoolHealth       = metrics.PoolHealth
	metricTrafficQuotaPct  = metrics.TrafficQuotaPct
	metricPkgUpdates       = metrics.PkgUpdates
)

const (
	cacheTTL        = 60 * time.Second
	forecastWindow  = 7 * 24 * time.Hour
	forecastHorizon = 14.0 // days
	offlineAfter    = 5 * time.Minute
	staleAfter      = 24 * time.Hour
	// derivedStaleAfter applies to traffic.quota_pct, which the hub's
	// traffic ledger rewrites at least once a minute (traffic.DeriveInterval)
	// while a plan has a quota, whether or not the agent is connected. A
	// value it stopped refreshing belongs to a deleted plan or a removed
	// quota and must not keep an item alive for a day.
	derivedStaleAfter = 10 * time.Minute
	expiryDays        = 30.0
)

var kindRank = map[string]int{
	KindDiskForecast: 0, KindCertExpiring: 1, KindDomainExpiring: 2, KindSmartWarning: 3,
	KindPoolDegraded: 4, KindAgentOffline: 5, KindAgentOutdated: 6, KindTrafficHigh: 7,
	KindPkgUpdates: 8, KindFiringAlert: 9,
}

var severityRank = map[string]int{SeverityCritical: 0, SeverityWarning: 1, SeverityInfo: 2}

// Item is one entry of the list, serialised as-is by the API.
type Item struct {
	Kind     string   `json:"kind"`
	Severity string   `json:"severity"`
	DeviceID *int64   `json:"device_id"`
	Title    string   `json:"title"`
	Detail   string   `json:"detail"`
	Value    *float64 `json:"value"`
	Link     string   `json:"link"`
}

// Source is the data the list is computed from. *store.Store satisfies it.
//
// Hub-run probes have no device: their expiry items and alerts carry a nil
// DeviceID (store reports device 0 for them).
type Source interface {
	ListDevices(ctx context.Context) ([]store.Device, error)
	LatestLabels(deviceID int64, metric string) []store.Latest
	QueryRange(ctx context.Context, deviceIDs []int64, metrics []string, label *string, fromMS, toMS int64) ([]store.SeriesData, error)
	ListExpiryProbes(ctx context.Context) ([]store.ExpiryProbe, error)
	ListUnackedFiringAlerts(ctx context.Context) ([]store.OpenAlert, error)
}

var _ Source = (*store.Store)(nil)

// Service computes the list and caches it for cacheTTL.
//
// One cache serves every caller. That is safe because the list does not
// depend on who asks: Items takes no principal, and every field comes from
// data that viewers and read-only tokens already see elsewhere (device,
// probe and alert names; decision D3 restricts only log streams). If an
// item kind is ever added that some roles may not see, the cache must be
// keyed per role or the item filtered after the cache.
type Service struct {
	src        Source
	clk        clock.Clock
	hubVersion string
	online     func(deviceID int64) bool

	mu       sync.Mutex
	items    []Item
	cachedAt time.Time
	valid    bool
}

// New returns a Service. online reports whether a device's agent is
// connected right now (ingest.Hub.Online); a connected device is never
// listed as offline, because last_seen only moves on reports and a report
// interval may be as long as the 5-minute offline threshold. A nil online
// leaves last_seen as the only signal.
func New(src Source, clk clock.Clock, hubVersion string, online func(deviceID int64) bool) *Service {
	return &Service{src: src, clk: clk, hubVersion: hubVersion, online: online}
}

// Items returns the cached list and the Unix-millisecond time it was
// computed. Callers must not modify the returned slice. Holding the lock
// while computing makes concurrent callers share one computation.
func (s *Service) Items(ctx context.Context) ([]Item, int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.clk.Now()
	if s.valid && now.Sub(s.cachedAt) < cacheTTL {
		return s.items, s.cachedAt.UnixMilli(), nil
	}
	items, err := s.compute(ctx, now)
	if err != nil {
		return nil, 0, err
	}
	s.items, s.cachedAt, s.valid = items, now, true
	return items, now.UnixMilli(), nil
}

func (s *Service) compute(ctx context.Context, now time.Time) ([]Item, error) {
	nowMS := now.UnixMilli()
	devices, err := s.src.ListDevices(ctx)
	if err != nil {
		return nil, err
	}
	items := []Item{}
	ids := make([]int64, 0, len(devices))
	names := make(map[int64]string, len(devices))
	for _, d := range devices {
		ids = append(ids, d.ID)
		names[d.ID] = d.Name
	}

	if len(ids) > 0 {
		// A 7-day range is served from the hourly tier (phase 1 spec 8.5).
		series, err := s.src.QueryRange(ctx, ids, []string{metricDiskUsage}, nil, nowMS-forecastWindow.Milliseconds(), nowMS)
		if err != nil {
			return nil, err
		}
		for _, sd := range series {
			// A device that stopped reporting days ago still has enough
			// hourly points; do not extrapolate its old trend to now.
			if nowMS-newestTS(sd.Points) > staleAfter.Milliseconds() {
				continue
			}
			days, ok := DaysUntilFull(sd.Points, nowMS)
			if !ok || days > forecastHorizon {
				continue
			}
			sev := SeverityWarning
			if days <= 3 {
				sev = SeverityCritical
			}
			items = append(items, Item{
				Kind: KindDiskForecast, Severity: sev, DeviceID: i64(sd.DeviceID),
				Title:  subject(names[sd.DeviceID], sd.Label),
				Detail: fmt.Sprintf("projected to reach 100%% in %.1f days", days),
				Value:  f64(math.Round(days*10) / 10),
				Link:   deviceLink(sd.DeviceID),
			})
		}
	}

	probes, err := s.src.ListExpiryProbes(ctx)
	if err != nil {
		return nil, err
	}
	for _, p := range probes {
		if p.DaysLeft >= expiryDays {
			continue
		}
		kind := KindCertExpiring
		if p.Kind == "domain" {
			kind = KindDomainExpiring
		}
		sev := SeverityWarning
		if p.DaysLeft < 7 {
			sev = SeverityCritical
		}
		var dev *int64
		if p.DeviceID != 0 {
			dev = i64(p.DeviceID)
		}
		items = append(items, Item{
			Kind: kind, Severity: sev, DeviceID: dev, Title: p.Name,
			Detail: fmt.Sprintf("%.0f days left", math.Floor(p.DaysLeft)),
			Value:  f64(p.DaysLeft), Link: "/probes",
		})
	}

	for _, d := range devices {
		link := deviceLink(d.ID)
		items = append(items, s.smartItems(d, nowMS)...)

		for _, l := range s.fresh(d.ID, metricPoolHealth, nowMS) {
			if l.Value <= 0 {
				continue
			}
			detail := "pool is degraded"
			if l.Value >= 2 {
				detail = "pool is faulted"
			}
			items = append(items, Item{
				Kind: KindPoolDegraded, Severity: SeverityCritical, DeviceID: i64(d.ID),
				Title: subject(d.Name, l.Label), Detail: detail, Value: f64(l.Value), Link: link,
			})
		}

		connected := s.online != nil && s.online(d.ID)
		if !connected && d.LastSeen > 0 && nowMS-d.LastSeen > offlineAfter.Milliseconds() {
			minutes := math.Floor(float64(nowMS-d.LastSeen) / 60_000)
			items = append(items, Item{
				Kind: KindAgentOffline, Severity: SeverityCritical, DeviceID: i64(d.ID), Title: d.Name,
				Detail: fmt.Sprintf("offline for %.0f minutes", minutes), Value: f64(minutes), Link: link,
			})
		}

		if semver.Valid(d.AgentVersion) && semver.Valid(s.hubVersion) && semver.Compare(d.AgentVersion, s.hubVersion) < 0 {
			items = append(items, Item{
				Kind: KindAgentOutdated, Severity: SeverityInfo, DeviceID: i64(d.ID), Title: d.Name,
				Detail: fmt.Sprintf("agent %s is older than hub %s", d.AgentVersion, s.hubVersion), Link: link,
			})
		}

		for _, l := range s.freshWithin(d.ID, metricTrafficQuotaPct, nowMS, derivedStaleAfter) {
			if l.Value <= 80 {
				continue
			}
			sev := SeverityWarning
			if l.Value > 95 {
				sev = SeverityCritical
			}
			items = append(items, Item{
				Kind: KindTrafficHigh, Severity: sev, DeviceID: i64(d.ID), Title: d.Name,
				Detail: fmt.Sprintf("%.0f%% of the traffic quota used", l.Value), Value: f64(l.Value), Link: link,
			})
		}

		for _, l := range s.fresh(d.ID, metricPkgUpdates, nowMS) {
			if l.Value <= 0 {
				continue
			}
			items = append(items, Item{
				Kind: KindPkgUpdates, Severity: SeverityInfo, DeviceID: i64(d.ID), Title: d.Name,
				Detail: fmt.Sprintf("%.0f package updates available", l.Value), Value: f64(l.Value), Link: link,
			})
		}
	}

	alerts, err := s.src.ListUnackedFiringAlerts(ctx)
	if err != nil {
		return nil, err
	}
	for _, a := range alerts {
		sev := a.Severity
		if _, known := severityRank[sev]; !known {
			sev = SeverityWarning
		}
		var dev *int64
		if a.DeviceID != 0 {
			dev = i64(a.DeviceID)
		}
		items = append(items, Item{
			Kind: KindFiringAlert, Severity: sev, DeviceID: dev,
			Title: a.Title, Detail: a.Detail, Value: a.Value, Link: "/alerts",
		})
	}

	// Decision D2: names, labels, probe names and alert texts are cleaned
	// where they are stored; clean again here so that no control or bidi
	// character reaches the list, whichever path stored the text.
	for i := range items {
		items[i].Title = cleanText(items[i].Title)
		items[i].Detail = cleanText(items[i].Detail)
	}

	sort.SliceStable(items, func(i, j int) bool {
		a, b := items[i], items[j]
		if severityRank[a.Severity] != severityRank[b.Severity] {
			return severityRank[a.Severity] < severityRank[b.Severity]
		}
		if kindRank[a.Kind] != kindRank[b.Kind] {
			return kindRank[a.Kind] < kindRank[b.Kind]
		}
		if da, db := deref(a.DeviceID), deref(b.DeviceID); da != db {
			return da < db
		}
		return a.Title < b.Title
	})
	return items, nil
}

// fresh returns the device's latest values of metric that were updated
// within staleAfter.
func (s *Service) fresh(deviceID int64, metric string, nowMS int64) []store.Latest {
	return s.freshWithin(deviceID, metric, nowMS, staleAfter)
}

// freshWithin returns the device's latest values of metric that were
// updated within maxAge.
func (s *Service) freshWithin(deviceID int64, metric string, nowMS int64, maxAge time.Duration) []store.Latest {
	var out []store.Latest
	for _, l := range s.src.LatestLabels(deviceID, metric) {
		if nowMS-l.TS <= maxAge.Milliseconds() {
			out = append(out, l)
		}
	}
	return out
}

// smartItems folds every SMART finding of one disk into one item.
func (s *Service) smartItems(d store.Device, nowMS int64) []Item {
	type finding struct {
		failed  bool
		reasons []string
	}
	byDisk := map[string]*finding{}
	get := func(label string) *finding {
		f := byDisk[label]
		if f == nil {
			f = &finding{}
			byDisk[label] = f
		}
		return f
	}

	for _, l := range s.fresh(d.ID, metricSmartHealth, nowMS) {
		if l.Value == 0 {
			f := get(l.Label)
			f.failed = true
			f.reasons = append(f.reasons, "health check failed")
		}
	}
	counters := []struct{ metric, name string }{
		{metricSmartReallocated, "reallocated sectors"},
		{metricSmartPending, "pending sectors"},
		{metricSmartMediaErrors, "media errors"},
	}
	for _, c := range counters {
		for _, l := range s.fresh(d.ID, c.metric, nowMS) {
			if l.Value > 0 {
				f := get(l.Label)
				f.reasons = append(f.reasons, fmt.Sprintf("%s: %.0f", c.name, l.Value))
			}
		}
	}
	for _, l := range s.fresh(d.ID, metricSmartWear, nowMS) {
		if l.Value > 80 {
			f := get(l.Label)
			f.reasons = append(f.reasons, fmt.Sprintf("wear: %.0f%%", l.Value))
		}
	}

	labels := make([]string, 0, len(byDisk))
	for label := range byDisk {
		labels = append(labels, label)
	}
	sort.Strings(labels)
	items := make([]Item, 0, len(labels))
	for _, label := range labels {
		f := byDisk[label]
		sev := SeverityWarning
		if f.failed {
			sev = SeverityCritical
		}
		items = append(items, Item{
			Kind: KindSmartWarning, Severity: sev, DeviceID: i64(d.ID),
			Title: subject(d.Name, label), Detail: strings.Join(f.reasons, "; "), Link: deviceLink(d.ID),
		})
	}
	return items
}

// newestTS returns the latest timestamp of points, or 0 when there are none.
func newestTS(points []store.Point) int64 {
	var ts int64
	for _, p := range points {
		ts = max(ts, p.TS)
	}
	return ts
}

// lineBreaks turns line breaks and tabs into spaces before cleaning, so that
// a multi-line alert detail stays readable on one line.
var lineBreaks = strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ", "\t", " ")

// cleanText removes control and bidi characters (display.Clean) and
// surrounding space. len(s) bytes is at least the rune count, so it never
// truncates.
func cleanText(s string) string {
	s = lineBreaks.Replace(s)
	return strings.TrimSpace(display.Clean(s, len(s)))
}

func subject(device, label string) string {
	if label == "" {
		return device
	}
	return device + ": " + label
}

func deviceLink(id int64) string { return "/devices/" + strconv.FormatInt(id, 10) }

func i64(v int64) *int64     { return &v }
func f64(v float64) *float64 { return &v }

func deref(p *int64) int64 {
	if p == nil {
		return 0
	}
	return *p
}
