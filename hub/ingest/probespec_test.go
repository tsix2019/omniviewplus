package ingest

import (
	"bytes"
	"context"
	"log/slog"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/tsix2019/omniviewplus/hub/store"
	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
)

func TestAgentSupports(t *testing.T) {
	all := []string{"probe.icmp", "probe.dns", "probe.tls", "probe.container", "probe.multistep", "probe.http_json", "logs.container"}
	tests := []struct {
		name string
		p    store.Probe
		caps []string
		want bool
	}{
		{"http on a phase-1 agent", store.Probe{DeviceID: 1, Runner: "agent", Kind: "http"}, nil, true},
		{"tcp on a phase-1 agent", store.Probe{DeviceID: 1, Runner: "agent", Kind: "tcp"}, nil, true},
		{"process on a phase-1 agent", store.Probe{DeviceID: 1, Runner: "agent", Kind: "process"}, nil, true},
		{"http with JSON condition needs the capability", store.Probe{DeviceID: 1, Runner: "agent", Kind: "http", Params: store.ProbeParams{JSONPath: "a"}}, nil, false},
		{"http with JSON condition", store.Probe{DeviceID: 1, Runner: "agent", Kind: "http", Params: store.ProbeParams{JSONPath: "a"}}, all, true},
		{"icmp without capability", store.Probe{DeviceID: 1, Runner: "agent", Kind: "icmp"}, []string{"probe.dns"}, false},
		{"icmp", store.Probe{DeviceID: 1, Runner: "agent", Kind: "icmp"}, all, true},
		{"dns", store.Probe{DeviceID: 1, Runner: "agent", Kind: "dns"}, all, true},
		{"tls", store.Probe{DeviceID: 1, Runner: "agent", Kind: "tls"}, all, true},
		{"container", store.Probe{DeviceID: 1, Runner: "agent", Kind: "container"}, all, true},
		{"multistep", store.Probe{DeviceID: 1, Runner: "agent", Kind: "multistep"}, all, true},
		{"domain is hub-only", store.Probe{DeviceID: 1, Runner: "agent", Kind: "domain"}, all, false},
		{"push is hub-only", store.Probe{DeviceID: 1, Runner: "agent", Kind: "push"}, all, false},
		{"hub probe", store.Probe{Runner: "hub", Kind: "tcp"}, all, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := AgentSupports(&tt.p, tt.caps); got != tt.want {
				t.Errorf("AgentSupports = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestSpecsForDevice(t *testing.T) {
	probes := []store.Probe{
		{ID: 1, DeviceID: 5, Runner: "agent", Kind: "http", Target: "http://h/", IntervalSec: 30, TimeoutSec: 5, Enabled: true},
		{ID: 2, DeviceID: 5, Runner: "agent", Kind: "tcp", Target: "h:22", IntervalSec: 30, TimeoutSec: 5, Enabled: false},
		{ID: 3, DeviceID: 5, Runner: "agent", Kind: "tls", Target: "h:443", IntervalSec: 300, TimeoutSec: 10, Enabled: true, Params: store.ProbeParams{MinDays: 14}},
		{ID: 4, DeviceID: 5, Runner: "agent", Kind: "icmp", Target: "h", IntervalSec: 60, TimeoutSec: 5, Enabled: true},
	}

	old := SpecsForDevice(probes, nil)
	if len(old) != 1 || old[0].GetId() != 1 {
		t.Fatalf("a phase-1 agent must get only the http probe, got %v", old)
	}

	got := SpecsForDevice(probes, []string{"probe.tls"})
	if len(got) != 2 || got[0].GetId() != 1 || got[1].GetId() != 3 {
		t.Fatalf("specs = %v, want probes 1 and 3", got)
	}
	if got[1].GetKind() != "tls" || got[1].GetTarget() != "h:443" || got[1].GetMinDays() != 14 || got[1].GetIntervalSec() != 300 {
		t.Errorf("tls spec = %v", got[1])
	}
}

// The Config an agent receives holds only the kinds it declared, and results
// for the other probes of the device are not accepted from it.
func TestConfigFollowsDeclaredCapabilities(t *testing.T) {
	e := newEnv(t)
	id, tok := e.addDevice(t, "web-1")
	httpP := e.addProbe(t, id, "web", "http", true)
	tlsP := e.addProbe(t, id, "cert", "tls", true)
	icmpP := e.addProbe(t, id, "ping", "icmp", true)

	hello := helloMsg()
	hello.GetHello().Capabilities = []string{"probe.tls"}
	c, _, cfg := e.connect(t, bearer(tok), hello)
	var ids []int64
	for _, p := range cfg.GetProbes() {
		ids = append(ids, p.GetId())
	}
	if len(ids) != 2 || ids[0] != httpP || ids[1] != tlsP {
		t.Fatalf("config probes = %v, want [%d %d] (icmp was not declared)", ids, httpP, tlsP)
	}

	e.clk.Advance(10 * time.Second)
	m := reportMsg(0)
	m.GetReport().ProbeResults = []*ovpv1.ProbeResult{
		{ProbeId: icmpP, CheckedAtMs: 5_000_000, Ok: true},
		{ProbeId: tlsP, CheckedAtMs: 5_000_000, Ok: true},
	}
	send(t, c, m)
	e.waitFrames(t, 1)
	if len(e.probes) != 1 {
		t.Fatalf("OnProbe fired %d times, want 1 (the icmp result is not accepted)", len(e.probes))
	}
	if got := (<-e.probes).r.GetProbeId(); got != tlsP {
		t.Fatalf("accepted result for probe %d, want %d", got, tlsP)
	}
}

type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.String()
}

// A device deleted while its agent is connected has no capabilities any
// more: the agent gets an empty Config, as in phase 1, not a 1011 close.
func TestConfigForDeletedDeviceIsEmpty(t *testing.T) {
	e := newEnv(t)
	var logs syncBuffer
	e.hub.log = slog.New(slog.NewTextHandler(&logs, nil))
	id, tok := e.addDevice(t, "web-1")
	e.addProbe(t, id, "web", "http", true)
	c, _, cfg := e.connect(t, bearer(tok), helloMsg())
	if len(cfg.GetProbes()) != 1 {
		t.Fatalf("config probes = %v, want 1", cfg.GetProbes())
	}

	e.exec(t, `DELETE FROM devices WHERE id = ?`, id)
	e.hub.PushConfig(id)
	cfg = recv(t, c).GetConfig()
	if cfg == nil || len(cfg.GetProbes()) != 0 || cfg.GetIntervalSec() != 30 {
		t.Fatalf("pushed config = %v, want an empty Config", cfg)
	}
	if out := logs.String(); bytes.Contains([]byte(out), []byte("level=ERROR")) {
		t.Fatalf("unexpected error log: %s", out)
	}
}

// An agent rebuilds its Hello on every reconnect, so its capability list can
// grow (a container runtime that started after the agent). The hub keeps the
// latest list: the new connection's Config includes the probes of the new
// kind, and the stored capabilities are replaced.
func TestReconnectWithMoreCapabilitiesUpdatesConfig(t *testing.T) {
	e := newEnv(t)
	id, tok := e.addDevice(t, "web-1")
	httpP := e.addProbe(t, id, "web", "http", true)
	icmpP := e.addProbe(t, id, "ping", "icmp", true)

	c, _, cfg := e.connect(t, bearer(tok), helloMsg())
	if len(cfg.GetProbes()) != 1 || cfg.GetProbes()[0].GetId() != httpP {
		t.Fatalf("first config probes = %v, want only %d", cfg.GetProbes(), httpP)
	}
	if s := e.waitStatus(t); !s.online {
		t.Fatalf("status = %+v", s)
	}
	c.Close(websocket.StatusNormalClosure, "")
	if s := e.waitStatus(t); s.online {
		t.Fatalf("status = %+v", s)
	}

	hello := helloMsg()
	hello.GetHello().Capabilities = []string{"probe.icmp", "snapshot.containers"}
	_, _, cfg = e.connect(t, bearer(tok), hello)
	var ids []int64
	for _, p := range cfg.GetProbes() {
		ids = append(ids, p.GetId())
	}
	if len(ids) != 2 || ids[0] != httpP || ids[1] != icmpP {
		t.Fatalf("config probes after the reconnect = %v, want [%d %d]", ids, httpP, icmpP)
	}
	caps, err := e.st.DeviceCapabilities(context.Background(), id)
	if err != nil || !reflect.DeepEqual(caps, []string{"probe.icmp", "snapshot.containers"}) {
		t.Fatalf("stored capabilities = %v, %v", caps, err)
	}
}
