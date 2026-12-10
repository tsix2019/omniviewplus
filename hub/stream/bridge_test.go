package stream

import (
	"context"
	"reflect"
	"runtime"
	"sync"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/internal/clock"
	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
)

// eventually spins (yielding, never sleeping) until cond is true or 5 s pass.
func eventually(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		runtime.Gosched()
	}
}

type boostLog struct {
	mu  sync.Mutex
	ids []int64
}

func (l *boostLog) add(id int64) {
	l.mu.Lock()
	l.ids = append(l.ids, id)
	l.mu.Unlock()
}

func (l *boostLog) take() []int64 {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := l.ids
	l.ids = nil
	return out
}

func sample(metric, label string, v float64) *ovpv1.Sample {
	return &ovpv1.Sample{Metric: metric, Label: label, Value: v}
}

func TestParseTopics(t *testing.T) {
	got, err := ParseTopics("overview, alerts,device:12,overview")
	if err != nil || !reflect.DeepEqual(got, []string{"overview", "alerts", "device:12"}) {
		t.Fatalf("ParseTopics = %v, %v", got, err)
	}
	for _, bad := range []string{"", ",", "devices", "device:", "device:0", "device:-1", "device:abc", "device:012", "overview,secret"} {
		if _, err := ParseTopics(bad); err != ErrBadTopics {
			t.Errorf("ParseTopics(%q) err = %v; want ErrBadTopics", bad, err)
		}
	}
	many := ""
	for i := 1; i <= MaxTopics+1; i++ {
		many += DeviceTopic(int64(i)) + ","
	}
	if _, err := ParseTopics(many); err != ErrBadTopics {
		t.Errorf("%d topics accepted", MaxTopics+1)
	}
}

func TestBridgeMetricsOnlyWhenWatched(t *testing.T) {
	bus := NewBus()
	br := NewBridge(bus, clock.NewFake(time.UnixMilli(1_790_000_000_000)))

	br.OnReport(7, 1000, []*ovpv1.Sample{sample("cpu.usage", "", 12.5)}) // nobody subscribed: no panic, no event

	ch, cancel := bus.Subscribe([]string{"device:7"})
	defer cancel()
	br.OnReport(7, 2000, []*ovpv1.Sample{sample("cpu.usage", "", 12.5), sample("disk.usage", "/", 40)})
	br.OnReport(8, 2000, []*ovpv1.Sample{sample("cpu.usage", "", 99)})

	ev := recv(t, ch)
	want := `{"ts":2000,"samples":[{"metric":"cpu.usage","label":"","value":12.5},{"metric":"disk.usage","label":"/","value":40}]}`
	if ev.Topic != "device:7" || ev.Name != "metrics" || string(ev.Data) != want {
		t.Fatalf("event = %s %s", ev.Name, ev.Data)
	}
	if len(ch) != 0 {
		t.Fatal("received another device's metrics")
	}
}

func TestBridgeSummaryThrottle(t *testing.T) {
	clk := clock.NewFake(time.UnixMilli(1_790_000_000_000))
	bus := NewBus()
	br := NewBridge(bus, clk)
	ch, cancel := bus.Subscribe([]string{"overview"})
	defer cancel()

	full := []*ovpv1.Sample{
		sample("cpu.usage", "", 10), sample("cpu.core.usage", "0", 90), sample("mem.usage", "", 20),
		sample("disk.usage", "/", 30), sample("disk.usage", "/data", 70), sample("disk.usage", "/boot", 5),
		sample("net.rx_bps", "", 1000), sample("net.rx_bps", "eth0", 999), sample("net.tx_bps", "", 2000),
	}
	br.OnReport(7, 1, full)
	ev := recv(t, ch)
	if ev.Name != "device.summary" || string(ev.Data) != `{"id":7,"cpu":10,"mem":20,"disk_max":70,"rx_bps":1000,"tx_bps":2000}` {
		t.Fatalf("summary = %s %s", ev.Name, ev.Data)
	}

	// Reports every second: only one summary per 5 seconds per device.
	for i := 0; i < 4; i++ {
		clk.Advance(time.Second)
		br.OnReport(7, 1, full)
	}
	if len(ch) != 0 {
		t.Fatalf("%d summaries inside the 5 s window", len(ch))
	}
	br.OnReport(8, 1, []*ovpv1.Sample{sample("cpu.usage", "", 55)}) // another device is not throttled by device 7
	if ev := recv(t, ch); string(ev.Data) != `{"id":8,"cpu":55,"mem":null,"disk_max":null,"rx_bps":null,"tx_bps":null}` {
		t.Fatalf("partial summary = %s", ev.Data)
	}
	clk.Advance(time.Second)
	br.OnReport(7, 1, full)
	if ev := recv(t, ch); ev.Name != "device.summary" {
		t.Fatalf("no summary after 5 s: %+v", ev)
	}
}

func TestBridgeStatusAndProbe(t *testing.T) {
	clk := clock.NewFake(time.UnixMilli(1_790_000_000_000))
	bus := NewBus()
	br := NewBridge(bus, clk)
	ch, cancel := bus.Subscribe([]string{"overview", "device:7"})
	defer cancel()

	br.OnStatus(7, true)
	if ev := recv(t, ch); ev.Topic != "overview" || ev.Name != "device.status" || string(ev.Data) != `{"id":7,"online":true,"last_seen":1790000000000}` {
		t.Fatalf("status = %s %s", ev.Name, ev.Data)
	}
	br.OnProbe(7, &ovpv1.ProbeResult{ProbeId: 3, CheckedAtMs: 1789999999000, Ok: false, LatencyMs: 250, Detail: "timeout"})
	if ev := recv(t, ch); ev.Topic != "device:7" || ev.Name != "probe" || string(ev.Data) != `{"id":3,"ok":false,"latency_ms":250,"checked_at":1789999999000}` {
		t.Fatalf("probe = %s %s", ev.Name, ev.Data)
	}

	// Going offline clears the throttle, so the first report after a reconnect is summarised at once.
	br.OnReport(7, 1, []*ovpv1.Sample{sample("cpu.usage", "", 1)})
	for len(ch) > 0 {
		<-ch
	}
	br.OnStatus(7, false)
	recv(t, ch)
	br.OnReport(7, 1, []*ovpv1.Sample{sample("cpu.usage", "", 2)})
	var names []string
	for len(ch) > 0 {
		names = append(names, (<-ch).Name)
	}
	if !reflect.DeepEqual(names, []string{"metrics", "device.summary"}) {
		t.Fatalf("events after reconnect = %v", names)
	}
}

func TestBridgeBoostsWatchedDevices(t *testing.T) {
	clk := clock.NewFake(time.UnixMilli(1_790_000_000_000))
	bus := NewBus()
	br := NewBridge(bus, clk)

	_, cancelEarly := bus.Subscribe([]string{"device:5"}) // before SetBooster: must not panic
	var log boostLog
	br.SetBooster(log.add)

	_, cancel7 := bus.Subscribe([]string{"overview", "device:7"})
	if got := log.take(); !reflect.DeepEqual(got, []int64{7}) {
		t.Fatalf("boost on subscribe = %v; want [7]", got)
	}
	_, cancel7b := bus.Subscribe([]string{"device:7"})
	log.take()

	br.Tick()
	if got := log.take(); !reflect.DeepEqual(got, []int64{5, 7}) {
		t.Fatalf("Tick boosted %v; want [5 7] (each watched device once)", got)
	}
	cancelEarly()
	cancel7()
	br.Tick()
	if got := log.take(); !reflect.DeepEqual(got, []int64{7}) {
		t.Fatalf("Tick boosted %v; want [7]", got)
	}
	cancel7b()
	br.Tick()
	if got := log.take(); len(got) != 0 {
		t.Fatalf("Tick boosted %v after everyone left", got)
	}
}

func TestBridgeRunTicksEveryMinute(t *testing.T) {
	clk := clock.NewFake(time.UnixMilli(1_790_000_000_000))
	bus := NewBus()
	br := NewBridge(bus, clk)
	var log boostLog
	br.SetBooster(log.add)
	_, cancel := bus.Subscribe([]string{"device:9"})
	defer cancel()
	log.take()

	ctx, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { br.Run(ctx); close(done) }()

	// Run creates its ticker asynchronously, so keep advancing the fake clock
	// a full interval at a time until the first tick lands.
	eventually(t, "a boost from Run", func() bool {
		clk.Advance(BoostInterval)
		return len(log.take()) > 0
	})
	stop()
	<-done
}
