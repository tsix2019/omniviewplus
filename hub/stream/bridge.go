package stream

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/tsix2019/omniviewplus/internal/clock"
	"github.com/tsix2019/omniviewplus/proto/metrics"
	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
)

const (
	TopicOverview = "overview"
	TopicAlerts   = "alerts"

	devicePrefix = "device:"

	// SummaryInterval is the minimum spacing of device.summary events per device.
	SummaryInterval = 5 * time.Second
	// BoostInterval is how often a watched device is asked to report every second.
	BoostInterval = 60 * time.Second
	// MaxTopics is the most topics one subscription may name.
	MaxTopics = 32
)

// ErrBadTopics is returned by ParseTopics.
var ErrBadTopics = errors.New("stream: invalid topics")

// DeviceTopic returns "device:<id>".
func DeviceTopic(id int64) string { return devicePrefix + strconv.FormatInt(id, 10) }

// deviceOfTopic extracts the id from "device:<id>".
func deviceOfTopic(topic string) (int64, bool) {
	rest, ok := strings.CutPrefix(topic, devicePrefix)
	if !ok {
		return 0, false
	}
	id, err := strconv.ParseInt(rest, 10, 64)
	if err != nil || id <= 0 || strconv.FormatInt(id, 10) != rest {
		return 0, false
	}
	return id, true
}

// ParseTopics validates the comma-separated topics query parameter:
// "overview", "alerts" and "device:<id>", at least one, at most MaxTopics,
// duplicates removed.
func ParseTopics(raw string) ([]string, error) {
	var out []string
	seen := map[string]bool{}
	for _, t := range strings.Split(raw, ",") {
		t = strings.TrimSpace(t)
		if t == "" || seen[t] {
			continue
		}
		if _, isDevice := deviceOfTopic(t); !isDevice && t != TopicOverview && t != TopicAlerts {
			return nil, ErrBadTopics
		}
		seen[t] = true
		out = append(out, t)
	}
	if len(out) == 0 || len(out) > MaxTopics {
		return nil, ErrBadTopics
	}
	return out, nil
}

// StatusEvent is the data of "device.status" on the overview topic.
type StatusEvent struct {
	ID       int64 `json:"id"`
	Online   bool  `json:"online"`
	LastSeen int64 `json:"last_seen"`
}

// SummaryEvent is the data of "device.summary" on the overview topic.
// A field is null when the report did not carry that metric.
type SummaryEvent struct {
	ID      int64    `json:"id"`
	CPU     *float64 `json:"cpu"`
	Mem     *float64 `json:"mem"`
	DiskMax *float64 `json:"disk_max"`
	RxBps   *float64 `json:"rx_bps"`
	TxBps   *float64 `json:"tx_bps"`
}

// SampleEvent is one sample inside MetricsEvent.
type SampleEvent struct {
	Metric string  `json:"metric"`
	Label  string  `json:"label"`
	Value  float64 `json:"value"`
}

// MetricsEvent is the data of "metrics" on a device topic.
type MetricsEvent struct {
	TS      int64         `json:"ts"`
	Samples []SampleEvent `json:"samples"`
}

// ProbeEvent is the data of "probe" on a device topic.
type ProbeEvent struct {
	ID        int64  `json:"id"`
	OK        bool   `json:"ok"`
	LatencyMS uint32 `json:"latency_ms"`
	CheckedAt int64  `json:"checked_at"`
}

// Bridge turns ingest callbacks into bus events and keeps watched devices in
// fast-report mode.
type Bridge struct {
	bus *Bus
	clk clock.Clock

	mu          sync.Mutex
	lastSummary map[int64]time.Time
	boost       func(deviceID int64)
}

// NewBridge creates the bridge and hooks it to new subscriptions of bus.
func NewBridge(bus *Bus, clk clock.Clock) *Bridge {
	b := &Bridge{bus: bus, clk: clk, lastSummary: map[int64]time.Time{}}
	bus.OnSubscribe(func(topic string) {
		if id, ok := deviceOfTopic(topic); ok {
			b.callBoost(id)
		}
	})
	return b
}

// SetBooster sets the function that asks an agent for 1-second reports
// (ingest.Hub.Boost). It is set after ingest.New because ingest needs the
// bridge callbacks first.
func (b *Bridge) SetBooster(fn func(deviceID int64)) {
	b.mu.Lock()
	b.boost = fn
	b.mu.Unlock()
}

func (b *Bridge) callBoost(id int64) {
	b.mu.Lock()
	fn := b.boost
	b.mu.Unlock()
	if fn != nil {
		fn(id)
	}
}

// OnReport is ingest.Options.OnReport.
func (b *Bridge) OnReport(deviceID int64, tsMS int64, samples []*ovpv1.Sample) {
	if topic := DeviceTopic(deviceID); b.bus.HasSubscribers(topic) {
		ev := MetricsEvent{TS: tsMS, Samples: make([]SampleEvent, 0, len(samples))}
		for _, s := range samples {
			if metrics.IsClient(s.Metric) {
				// The device topic is open to viewers; per-client data
				// (LAN MAC addresses) is served only by hub/clients.
				continue
			}
			ev.Samples = append(ev.Samples, SampleEvent{Metric: s.Metric, Label: s.Label, Value: s.Value})
		}
		b.bus.Publish(topic, "metrics", ev)
	}

	now := b.clk.Now()
	b.mu.Lock()
	last, seen := b.lastSummary[deviceID]
	due := !seen || now.Sub(last) >= SummaryInterval
	if due {
		b.lastSummary[deviceID] = now
	}
	b.mu.Unlock()
	if !due || !b.bus.HasSubscribers(TopicOverview) {
		return
	}
	sum := SummaryEvent{ID: deviceID}
	for _, s := range samples {
		v := s.Value
		switch {
		case s.Metric == metrics.CPUUsage && s.Label == "":
			sum.CPU = &v
		case s.Metric == metrics.MemUsage && s.Label == "":
			sum.Mem = &v
		case s.Metric == metrics.DiskUsage:
			if sum.DiskMax == nil || v > *sum.DiskMax {
				sum.DiskMax = &v
			}
		case s.Metric == metrics.NetRxBPS && s.Label == "":
			sum.RxBps = &v
		case s.Metric == metrics.NetTxBPS && s.Label == "":
			sum.TxBps = &v
		}
	}
	b.bus.Publish(TopicOverview, "device.summary", sum)
}

// OnProbe is ingest.Options.OnProbe.
func (b *Bridge) OnProbe(deviceID int64, r *ovpv1.ProbeResult) {
	b.bus.Publish(DeviceTopic(deviceID), "probe", ProbeEvent{
		ID: r.ProbeId, OK: r.Ok, LatencyMS: r.LatencyMs, CheckedAt: r.CheckedAtMs,
	})
}

// OnStatus is ingest.Options.OnStatus.
func (b *Bridge) OnStatus(deviceID int64, online bool) {
	if !online {
		b.mu.Lock()
		delete(b.lastSummary, deviceID)
		b.mu.Unlock()
	}
	b.bus.Publish(TopicOverview, "device.status", StatusEvent{
		ID: deviceID, Online: online, LastSeen: b.clk.Now().UnixMilli(),
	})
}

// Tick boosts every device whose topic currently has subscribers.
func (b *Bridge) Tick() {
	for _, topic := range b.bus.Topics() {
		if id, ok := deviceOfTopic(topic); ok {
			b.callBoost(id)
		}
	}
}

// Run calls Tick every BoostInterval until ctx is done.
func (b *Bridge) Run(ctx context.Context) {
	t := b.clk.NewTicker(BoostInterval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C():
			b.Tick()
		}
	}
}
