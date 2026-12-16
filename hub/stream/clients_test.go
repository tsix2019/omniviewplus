package stream

import (
	"strings"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/internal/clock"
	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
)

// The device topic is open to viewers: the live "metrics" event never
// carries per-client samples (client.*), whose labels are LAN MAC addresses.
// Per-client data is served only by the operator-only clients endpoints.
func TestMetricsEventsOmitClientSamples(t *testing.T) {
	bus := NewBus()
	b := NewBridge(bus, clock.NewFake(time.UnixMilli(1_790_000_000_000)))
	b.SetBooster(func(int64) {})
	events, cancel := bus.Subscribe([]string{DeviceTopic(7)})
	defer cancel()

	b.OnReport(7, 1_790_000_000_000, []*ovpv1.Sample{
		{Metric: "cpu.usage", Value: 12},
		{Metric: "client.rx_bps", Label: "a4:83:e7:12:34:56", Value: 1e6},
		{Metric: "client.tx_total", Label: "a4:83:e7:12:34:56", Value: 7e8},
		{Metric: "net.rx_bps", Label: "eth0", Value: 5},
	})
	deadline := time.After(5 * time.Second) // failure guard only; the event is published synchronously
	for {
		select {
		case ev := <-events:
			if ev.Name != "metrics" {
				continue
			}
			data := string(ev.Data)
			if !strings.Contains(data, "cpu.usage") || !strings.Contains(data, `"label":"eth0"`) {
				t.Fatalf("metrics event lacks the ordinary samples: %s", data)
			}
			if strings.Contains(data, "client.") || strings.Contains(data, "a4:83:e7") {
				t.Errorf("metrics event carries client data: %s", data)
			}
			return
		case <-deadline:
			t.Fatal("no metrics event")
		}
	}
}

// A report made only of per-client samples still publishes an (empty)
// metrics event, as an empty report always did: the event's timing does not
// change with the filter, and nothing private is in it.
func TestMetricsEventOfOnlyClientSamplesIsEmpty(t *testing.T) {
	bus := NewBus()
	b := NewBridge(bus, clock.NewFake(time.UnixMilli(1_790_000_000_000)))
	events, cancel := bus.Subscribe([]string{DeviceTopic(7)})
	defer cancel()

	b.OnReport(7, 9, []*ovpv1.Sample{{Metric: "client.rx_bps", Label: "a4:83:e7:12:34:56", Value: 1e6}})
	select {
	case ev := <-events:
		if ev.Name != "metrics" || string(ev.Data) != `{"ts":9,"samples":[]}` {
			t.Fatalf("event = %s %s", ev.Name, ev.Data)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no metrics event")
	}
}
