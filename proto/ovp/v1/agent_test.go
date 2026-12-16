package ovpv1

import (
	"testing"

	"google.golang.org/protobuf/proto"
)

func sampleHello() *Hello {
	return &Hello{
		Protocol:           1,
		AgentVersion:       "0.1.0",
		InstallType:        "binary",
		Hostname:           "web-01",
		Os:                 "linux",
		Arch:               "amd64",
		Platform:           "ubuntu 24.04",
		Kernel:             "6.8.0",
		UnsupportedMetrics: []string{"diskio.busy", "load.1"},
		NameHint:           "Web 01",
	}
}

func sampleReport() *Report {
	return &Report{
		CollectedAtMs: 1800000000000,
		AgeMs:         1500,
		Samples: []*Sample{
			{Metric: "cpu.usage", Value: 12.5},
			{Metric: "disk.usage", Label: "/", Value: 71.25},
		},
		ProbeResults: []*ProbeResult{
			{ProbeId: 7, CheckedAtMs: 1800000000000, Ok: true, LatencyMs: 23},
			{ProbeId: 8, CheckedAtMs: 1800000000500, Ok: false, LatencyMs: 10000, Detail: "timeout"},
		},
	}
}

func sampleProbeSpec() *ProbeSpec {
	return &ProbeSpec{
		Id:           7,
		Kind:         "http",
		Target:       "http://127.0.0.1:8080/health",
		IntervalSec:  60,
		TimeoutSec:   10,
		Expect:       "ok",
		ExpectStatus: 200,
	}
}

func sampleUpgrade() *Upgrade {
	return &Upgrade{
		Version: "0.2.0",
		Url:     "https://mon.example.com/dl/ovp-agent_0.2.0_linux_amd64.tar.gz",
		Sha256:  "9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08",
		Size:    7340032,
	}
}

// Every message of the protocol survives Marshal followed by Unmarshal.
func TestRoundTrip(t *testing.T) {
	hardware := &Hardware{Json: []byte(`{"cpu":{"model":"Intel N100","cores":4}}`)}
	netInfo := &NetInfo{Json: []byte(`{"private_ips":["192.168.1.10"]}`)}
	upgradeResult := &UpgradeResult{Version: "0.2.0", Ok: false, Error: "managed install"}
	welcome := &Welcome{DeviceId: 12, IssuedToken: "ovp_dev_example", HubVersion: "0.1.0"}
	config := &Config{IntervalSec: 30, Probes: []*ProbeSpec{sampleProbeSpec()}}
	setRate := &SetRate{IntervalSec: 1, TtlSec: 90}

	tests := []struct {
		name string
		msg  proto.Message
	}{
		{"Hello", sampleHello()},
		{"Sample", &Sample{Metric: "net.rx_bps", Label: "eth0", Value: 123456.5}},
		{"ProbeResult", &ProbeResult{ProbeId: 7, CheckedAtMs: 1800000000000, Ok: true, LatencyMs: 23, Detail: "ok"}},
		{"Report", sampleReport()},
		{"Hardware", hardware},
		{"NetInfo", netInfo},
		{"UpgradeResult", upgradeResult},
		{"Welcome", welcome},
		{"ProbeSpec", sampleProbeSpec()},
		{"Config", config},
		{"SetRate", setRate},
		{"RefreshHardware", &RefreshHardware{}},
		{"Upgrade", sampleUpgrade()},

		{"AgentMessage/hello", &AgentMessage{Body: &AgentMessage_Hello{Hello: sampleHello()}}},
		{"AgentMessage/report", &AgentMessage{Body: &AgentMessage_Report{Report: sampleReport()}}},
		{"AgentMessage/hardware", &AgentMessage{Body: &AgentMessage_Hardware{Hardware: hardware}}},
		{"AgentMessage/net_info", &AgentMessage{Body: &AgentMessage_NetInfo{NetInfo: netInfo}}},
		{"AgentMessage/upgrade_result", &AgentMessage{Body: &AgentMessage_UpgradeResult{UpgradeResult: upgradeResult}}},

		{"HubMessage/welcome", &HubMessage{Body: &HubMessage_Welcome{Welcome: welcome}}},
		{"HubMessage/config", &HubMessage{Body: &HubMessage_Config{Config: config}}},
		{"HubMessage/set_rate", &HubMessage{Body: &HubMessage_SetRate{SetRate: setRate}}},
		{"HubMessage/refresh_hardware", &HubMessage{Body: &HubMessage_RefreshHardware{RefreshHardware: &RefreshHardware{}}}},
		{"HubMessage/upgrade", &HubMessage{Body: &HubMessage_Upgrade{Upgrade: sampleUpgrade()}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			data, err := proto.Marshal(tt.msg)
			if err != nil {
				t.Fatalf("Marshal() error = %v", err)
			}
			got := tt.msg.ProtoReflect().New().Interface()
			if err := proto.Unmarshal(data, got); err != nil {
				t.Fatalf("Unmarshal() error = %v", err)
			}
			if !proto.Equal(tt.msg, got) {
				t.Errorf("round trip changed the message:\n got  %v\n want %v", got, tt.msg)
			}
		})
	}
}

// After decoding, exactly the body that was sent is set.
func TestAgentMessageBody(t *testing.T) {
	tests := []struct {
		name string
		msg  *AgentMessage
		set  func(m *AgentMessage) bool
	}{
		{"hello", &AgentMessage{Body: &AgentMessage_Hello{Hello: &Hello{Protocol: 1}}},
			func(m *AgentMessage) bool { return m.GetHello() != nil }},
		{"report", &AgentMessage{Body: &AgentMessage_Report{Report: &Report{AgeMs: 1}}},
			func(m *AgentMessage) bool { return m.GetReport() != nil }},
		{"hardware", &AgentMessage{Body: &AgentMessage_Hardware{Hardware: &Hardware{Json: []byte(`{}`)}}},
			func(m *AgentMessage) bool { return m.GetHardware() != nil }},
		{"net_info", &AgentMessage{Body: &AgentMessage_NetInfo{NetInfo: &NetInfo{Json: []byte(`{}`)}}},
			func(m *AgentMessage) bool { return m.GetNetInfo() != nil }},
		{"upgrade_result", &AgentMessage{Body: &AgentMessage_UpgradeResult{UpgradeResult: &UpgradeResult{Ok: true}}},
			func(m *AgentMessage) bool { return m.GetUpgradeResult() != nil }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			data, err := proto.Marshal(tt.msg)
			if err != nil {
				t.Fatalf("Marshal() error = %v", err)
			}
			got := &AgentMessage{}
			if err := proto.Unmarshal(data, got); err != nil {
				t.Fatalf("Unmarshal() error = %v", err)
			}
			if !tt.set(got) {
				t.Errorf("body %s is not set after decoding", tt.name)
			}
			set := 0
			for _, present := range []bool{
				got.GetHello() != nil, got.GetReport() != nil, got.GetHardware() != nil,
				got.GetNetInfo() != nil, got.GetUpgradeResult() != nil,
			} {
				if present {
					set++
				}
			}
			if set != 1 {
				t.Errorf("%d bodies set after decoding, want 1", set)
			}
		})
	}
}

func TestHubMessageBody(t *testing.T) {
	tests := []struct {
		name string
		msg  *HubMessage
		set  func(m *HubMessage) bool
	}{
		{"welcome", &HubMessage{Body: &HubMessage_Welcome{Welcome: &Welcome{DeviceId: 1}}},
			func(m *HubMessage) bool { return m.GetWelcome() != nil }},
		{"config", &HubMessage{Body: &HubMessage_Config{Config: &Config{IntervalSec: 30}}},
			func(m *HubMessage) bool { return m.GetConfig() != nil }},
		{"set_rate", &HubMessage{Body: &HubMessage_SetRate{SetRate: &SetRate{IntervalSec: 1, TtlSec: 90}}},
			func(m *HubMessage) bool { return m.GetSetRate() != nil }},
		{"refresh_hardware", &HubMessage{Body: &HubMessage_RefreshHardware{RefreshHardware: &RefreshHardware{}}},
			func(m *HubMessage) bool { return m.GetRefreshHardware() != nil }},
		{"upgrade", &HubMessage{Body: &HubMessage_Upgrade{Upgrade: &Upgrade{Version: "0.2.0"}}},
			func(m *HubMessage) bool { return m.GetUpgrade() != nil }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			data, err := proto.Marshal(tt.msg)
			if err != nil {
				t.Fatalf("Marshal() error = %v", err)
			}
			got := &HubMessage{}
			if err := proto.Unmarshal(data, got); err != nil {
				t.Fatalf("Unmarshal() error = %v", err)
			}
			if !tt.set(got) {
				t.Errorf("body %s is not set after decoding", tt.name)
			}
			set := 0
			for _, present := range []bool{
				got.GetWelcome() != nil, got.GetConfig() != nil, got.GetSetRate() != nil,
				got.GetRefreshHardware() != nil, got.GetUpgrade() != nil,
			} {
				if present {
					set++
				}
			}
			if set != 1 {
				t.Errorf("%d bodies set after decoding, want 1", set)
			}
		})
	}
}

// Field numbers are the wire contract with agents already in the field.
// This test fails when a field is renumbered, renamed, added or removed
// without updating the table, which forces the change to be deliberate.
func TestFieldNumbers(t *testing.T) {
	want := map[string]map[string]int32{
		"ovp.v1.AgentMessage": {"hello": 1, "report": 2, "hardware": 3, "net_info": 4, "upgrade_result": 5, "snapshot": 6, "log_chunk": 7},
		"ovp.v1.Hello": {
			"protocol": 1, "agent_version": 2, "install_type": 3, "hostname": 4, "os": 5,
			"arch": 6, "platform": 7, "kernel": 8, "unsupported_metrics": 9, "name_hint": 10, "capabilities": 11,
		},
		"ovp.v1.Sample":        {"metric": 1, "label": 2, "value": 3},
		"ovp.v1.ProbeResult":   {"probe_id": 1, "checked_at_ms": 2, "ok": 3, "latency_ms": 4, "detail": 5, "value": 6, "has_value": 7},
		"ovp.v1.Report":        {"collected_at_ms": 1, "age_ms": 2, "samples": 3, "probe_results": 4},
		"ovp.v1.Hardware":      {"json": 1},
		"ovp.v1.NetInfo":       {"json": 1},
		"ovp.v1.UpgradeResult": {"version": 1, "ok": 2, "error": 3},
		"ovp.v1.HubMessage":    {"welcome": 1, "config": 2, "set_rate": 3, "refresh_hardware": 4, "upgrade": 5, "log_request": 6, "log_cancel": 7},
		"ovp.v1.Welcome":       {"device_id": 1, "issued_token": 2, "hub_version": 3},
		"ovp.v1.HttpStep": {
			"method": 1, "url": 2, "headers": 3, "body": 4, "expect_status": 5,
			"expect": 6, "json_path": 7, "json_expect": 8, "extract": 9,
		},
		"ovp.v1.ProbeSpec": {
			"id": 1, "kind": 2, "target": 3, "interval_sec": 4, "timeout_sec": 5, "expect": 6, "expect_status": 7,
			"json_path": 8, "json_expect": 9, "steps": 10, "min_days": 11, "count": 12, "dns_type": 13, "dns_server": 14,
		},
		"ovp.v1.Config":          {"interval_sec": 1, "probes": 2},
		"ovp.v1.SetRate":         {"interval_sec": 1, "ttl_sec": 2},
		"ovp.v1.RefreshHardware": {},
		"ovp.v1.Upgrade":         {"version": 1, "url": 2, "sha256": 3, "size": 4, "sums": 5, "sums_sig": 6},
		"ovp.v1.Snapshot":        {"kind": 1, "json": 2},
		"ovp.v1.LogChunk":        {"stream_id": 1, "data": 2, "eof": 3, "error": 4},
		"ovp.v1.LogRequest":      {"stream_id": 1, "source": 2, "name": 3, "tail": 4, "follow": 5, "priority": 6},
		"ovp.v1.LogCancel":       {"stream_id": 1},
	}

	file := File_ovp_v1_agent_proto
	if got := string(file.Package()); got != "ovp.v1" {
		t.Errorf("proto package = %q, want ovp.v1", got)
	}
	msgs := file.Messages()
	if msgs.Len() != len(want) {
		t.Errorf("file defines %d messages, want %d", msgs.Len(), len(want))
	}
	for i := 0; i < msgs.Len(); i++ {
		md := msgs.Get(i)
		name := string(md.FullName())
		wantFields, ok := want[name]
		if !ok {
			t.Errorf("unexpected message %s", name)
			continue
		}
		fields := md.Fields()
		if fields.Len() != len(wantFields) {
			t.Errorf("%s has %d fields, want %d", name, fields.Len(), len(wantFields))
		}
		for j := 0; j < fields.Len(); j++ {
			fd := fields.Get(j)
			wantNumber, ok := wantFields[string(fd.Name())]
			if !ok {
				t.Errorf("%s: unexpected field %s", name, fd.Name())
				continue
			}
			if got := int32(fd.Number()); got != wantNumber {
				t.Errorf("%s.%s has number %d, want %d", name, fd.Name(), got, wantNumber)
			}
		}
	}
}
