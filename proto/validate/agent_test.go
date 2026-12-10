package validate

import (
	"errors"
	"fmt"
	"math"
	"strings"
	"testing"

	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
)

func goodHello() *ovpv1.Hello {
	return &ovpv1.Hello{
		Protocol:           1,
		AgentVersion:       "0.1.0",
		InstallType:        "binary",
		Hostname:           "web-01",
		Os:                 "linux",
		Arch:               "amd64",
		Platform:           "ubuntu 24.04",
		Kernel:             "6.8.0-45-generic",
		UnsupportedMetrics: []string{"diskio.busy"},
		NameHint:           "Web 01",
	}
}

func TestHelloAcceptsCleanMessage(t *testing.T) {
	h := goodHello()
	if err := Hello(h); err != nil {
		t.Fatalf("Hello() error = %v", err)
	}
	if h.Hostname != "web-01" || h.Platform != "ubuntu 24.04" || h.NameHint != "Web 01" ||
		h.Kernel != "6.8.0-45-generic" || h.AgentVersion != "0.1.0" {
		t.Errorf("clean message was modified: %+v", h)
	}
	if len(h.UnsupportedMetrics) != 1 || h.UnsupportedMetrics[0] != "diskio.busy" {
		t.Errorf("UnsupportedMetrics = %q, want [diskio.busy]", h.UnsupportedMetrics)
	}
}

func TestHelloCleansFields(t *testing.T) {
	h := goodHello()
	h.Hostname = "web\n01" + strings.Repeat("x", 300)
	h.Platform = "ubuntu\t" + strings.Repeat("p", 200)
	h.Kernel = strings.Repeat("k", 200)
	h.AgentVersion = "0.1.0\x00" + strings.Repeat("v", 100)
	h.NameHint = "Web\r\n01" + strings.Repeat("n", 300)
	h.Os = "linux\n"
	h.Arch = "amd64\x00"
	h.InstallType = "docker\n"

	if err := Hello(h); err != nil {
		t.Fatalf("Hello() error = %v", err)
	}
	if want := "web01" + strings.Repeat("x", 250); h.Hostname != want {
		t.Errorf("Hostname = %q (len %d), want len 255 without control characters", h.Hostname, len(h.Hostname))
	}
	if want := "ubuntu" + strings.Repeat("p", 122); h.Platform != want {
		t.Errorf("Platform len = %d, want 128", len(h.Platform))
	}
	if len(h.Kernel) != 128 {
		t.Errorf("Kernel len = %d, want 128", len(h.Kernel))
	}
	if want := "0.1.0" + strings.Repeat("v", 59); h.AgentVersion != want {
		t.Errorf("AgentVersion len = %d, want 64", len(h.AgentVersion))
	}
	if want := "Web01" + strings.Repeat("n", 250); h.NameHint != want {
		t.Errorf("NameHint len = %d, want 255", len(h.NameHint))
	}
	if h.Os != "linux" || h.Arch != "amd64" || h.InstallType != "docker" {
		t.Errorf("Os, Arch, InstallType = %q, %q, %q; want linux, amd64, docker", h.Os, h.Arch, h.InstallType)
	}
}

func TestHelloFiltersUnsupportedMetrics(t *testing.T) {
	h := goodHello()
	h.UnsupportedMetrics = []string{"load.1", "Bad Name", "load.1", "", "diskio.busy"}
	if err := Hello(h); err != nil {
		t.Fatalf("Hello() error = %v", err)
	}
	want := []string{"load.1", "diskio.busy"}
	if fmt.Sprint(h.UnsupportedMetrics) != fmt.Sprint(want) {
		t.Errorf("UnsupportedMetrics = %q, want %q", h.UnsupportedMetrics, want)
	}

	h = goodHello()
	h.UnsupportedMetrics = nil
	for i := 0; i < 300; i++ {
		h.UnsupportedMetrics = append(h.UnsupportedMetrics, fmt.Sprintf("m%d", i))
	}
	if err := Hello(h); err != nil {
		t.Fatalf("Hello() error = %v", err)
	}
	if len(h.UnsupportedMetrics) != 256 {
		t.Errorf("len(UnsupportedMetrics) = %d, want 256", len(h.UnsupportedMetrics))
	}
}

func TestHelloBoundsUnsupportedMetricsWork(t *testing.T) {
	h := goodHello()
	h.UnsupportedMetrics = make([]string, 0, 100000)
	for i := 0; i < 100000; i++ {
		switch {
		case i%1000 == 0:
			h.UnsupportedMetrics = append(h.UnsupportedMetrics, fmt.Sprintf("m%d", i%300)) // valid, often duplicated
		case i%3 == 0:
			h.UnsupportedMetrics = append(h.UnsupportedMetrics, fmt.Sprintf("m%d", i)) // valid, unique
		default:
			h.UnsupportedMetrics = append(h.UnsupportedMetrics, "Bad Name") // invalid
		}
	}
	if err := Hello(h); err != nil {
		t.Fatalf("Hello() error = %v", err)
	}
	if len(h.UnsupportedMetrics) != 256 {
		t.Errorf("len(UnsupportedMetrics) = %d, want 256", len(h.UnsupportedMetrics))
	}
	seen := make(map[string]bool)
	for _, m := range h.UnsupportedMetrics {
		if !MetricName(m) {
			t.Errorf("kept invalid metric %q", m)
		}
		if seen[m] {
			t.Errorf("kept duplicate metric %q", m)
		}
		seen[m] = true
	}
}

func TestHelloRejects(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(h *ovpv1.Hello)
	}{
		{"zero protocol", func(h *ovpv1.Hello) { h.Protocol = 0 }},
		{"empty install type", func(h *ovpv1.Hello) { h.InstallType = "" }},
		{"unknown install type", func(h *ovpv1.Hello) { h.InstallType = "snap" }},
		{"empty os", func(h *ovpv1.Hello) { h.Os = "" }},
		{"upper-case os", func(h *ovpv1.Hello) { h.Os = "Linux" }},
		{"os with space", func(h *ovpv1.Hello) { h.Os = "linux x" }},
		{"empty arch", func(h *ovpv1.Hello) { h.Arch = "" }},
		{"arch with slash", func(h *ovpv1.Hello) { h.Arch = "arm/v7" }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := goodHello()
			tt.mutate(h)
			err := Hello(h)
			if !errors.Is(err, ErrInvalid) {
				t.Errorf("Hello() error = %v, want ErrInvalid", err)
			}
		})
	}
	if err := Hello(nil); !errors.Is(err, ErrInvalid) {
		t.Errorf("Hello(nil) error = %v, want ErrInvalid", err)
	}
}

func TestHelloAcceptsFutureProtocolAndPlatforms(t *testing.T) {
	h := goodHello()
	h.Protocol = 7 // the hub decides which versions it supports, not this package
	h.Os = "freebsd"
	h.Arch = "riscv64"
	h.InstallType = "package"
	h.Hostname = ""
	if err := Hello(h); err != nil {
		t.Errorf("Hello() error = %v, want nil", err)
	}
}

func TestReportSamples(t *testing.T) {
	r := &ovpv1.Report{
		CollectedAtMs: 1800000000000,
		AgeMs:         1500,
		Samples: []*ovpv1.Sample{
			{Metric: "cpu.usage", Value: 42.5},                                 // kept
			{Metric: "cpu.usage", Value: math.NaN()},                           // dropped: NaN
			{Metric: "mem.used", Value: math.Inf(1)},                           // dropped: +Inf
			{Metric: "mem.used", Value: math.Inf(-1)},                          // dropped: -Inf
			{Metric: "Bad Name", Value: 1},                                     // dropped: name
			{Metric: "", Value: 1},                                             // dropped: name
			nil,                                                                // dropped: nil
			{Metric: "cpu.usage", Value: 104.2},                                // clamped to 100
			{Metric: "disk.usage", Label: "/", Value: -3},                      // clamped to 0
			{Metric: "cpu.core.usage", Label: "0", Value: 250},                 // clamped to 100
			{Metric: "mem.usage", Value: 100.0001},                             // clamped to 100
			{Metric: "diskio.busy", Label: "sda", Value: 1e9},                  // clamped to 100
			{Metric: "net.rx_bps", Label: "eth0\n", Value: 1e12},               // label cleaned, value kept
			{Metric: "disk.used", Label: strings.Repeat("m", 200), Value: 5e9}, // label truncated
			{Metric: "custom.usage", Value: 250},                               // unknown metric: not clamped
			{Metric: "load.1", Value: -1},                                      // not a percentage: kept as is
		},
	}
	if err := Report(r); err != nil {
		t.Fatalf("Report() error = %v", err)
	}
	want := []struct {
		metric, label string
		value         float64
	}{
		{"cpu.usage", "", 42.5},
		{"cpu.usage", "", 100},
		{"disk.usage", "/", 0},
		{"cpu.core.usage", "0", 100},
		{"mem.usage", "", 100},
		{"diskio.busy", "sda", 100},
		{"net.rx_bps", "eth0", 1e12},
		{"disk.used", strings.Repeat("m", 128), 5e9},
		{"custom.usage", "", 250},
		{"load.1", "", -1},
	}
	if len(r.Samples) != len(want) {
		t.Fatalf("len(Samples) = %d, want %d", len(r.Samples), len(want))
	}
	for i, w := range want {
		g := r.Samples[i]
		if g.Metric != w.metric || g.Label != w.label || g.Value != w.value {
			t.Errorf("Samples[%d] = {%q %q %v}, want {%q %q %v}", i, g.Metric, g.Label, g.Value, w.metric, w.label, w.value)
		}
	}
	if r.CollectedAtMs != 1800000000000 || r.AgeMs != 1500 {
		t.Errorf("CollectedAtMs, AgeMs = %d, %d; want unchanged", r.CollectedAtMs, r.AgeMs)
	}
}

func TestReportProbeResults(t *testing.T) {
	r := &ovpv1.Report{
		ProbeResults: []*ovpv1.ProbeResult{
			{ProbeId: 7, CheckedAtMs: 1800000000000, Ok: true, LatencyMs: 12},
			{ProbeId: 0, Ok: true},  // dropped: no probe id
			{ProbeId: -4, Ok: true}, // dropped: negative probe id
			nil,                     // dropped: nil
			{ProbeId: 8, Ok: false, Detail: "dial tcp:\nconnection refused" + strings.Repeat("d", 300)},
		},
	}
	if err := Report(r); err != nil {
		t.Fatalf("Report() error = %v", err)
	}
	if len(r.ProbeResults) != 2 {
		t.Fatalf("len(ProbeResults) = %d, want 2", len(r.ProbeResults))
	}
	if p := r.ProbeResults[0]; p.ProbeId != 7 || !p.Ok || p.LatencyMs != 12 || p.CheckedAtMs != 1800000000000 {
		t.Errorf("ProbeResults[0] = %+v, want the first result unchanged", p)
	}
	wantDetail := ("dial tcp:connection refused" + strings.Repeat("d", 300))[:256]
	if p := r.ProbeResults[1]; p.ProbeId != 8 || p.Detail != wantDetail {
		t.Errorf("ProbeResults[1].Detail = %q (len %d), want len 256 without the newline", p.Detail, len(p.Detail))
	}
}

func TestReportLimits(t *testing.T) {
	samples := func(n int) []*ovpv1.Sample {
		out := make([]*ovpv1.Sample, n)
		for i := range out {
			out[i] = &ovpv1.Sample{Metric: "cpu.usage", Value: 1}
		}
		return out
	}
	results := func(n int) []*ovpv1.ProbeResult {
		out := make([]*ovpv1.ProbeResult, n)
		for i := range out {
			out[i] = &ovpv1.ProbeResult{ProbeId: int64(i + 1), Ok: true}
		}
		return out
	}

	r := &ovpv1.Report{Samples: samples(MaxSamples), ProbeResults: results(MaxProbeResults)}
	if err := Report(r); err != nil {
		t.Errorf("Report() at the limits: error = %v, want nil", err)
	}
	if len(r.Samples) != MaxSamples || len(r.ProbeResults) != MaxProbeResults {
		t.Errorf("at the limits kept %d samples and %d results, want all", len(r.Samples), len(r.ProbeResults))
	}
	if err := Report(&ovpv1.Report{Samples: samples(MaxSamples + 1)}); !errors.Is(err, ErrInvalid) {
		t.Errorf("Report() with %d samples: error = %v, want ErrInvalid", MaxSamples+1, err)
	}
	if err := Report(&ovpv1.Report{ProbeResults: results(MaxProbeResults + 1)}); !errors.Is(err, ErrInvalid) {
		t.Errorf("Report() with %d probe results: error = %v, want ErrInvalid", MaxProbeResults+1, err)
	}
	if err := Report(nil); !errors.Is(err, ErrInvalid) {
		t.Errorf("Report(nil) error = %v, want ErrInvalid", err)
	}
	if err := Report(&ovpv1.Report{}); err != nil {
		t.Errorf("Report() of an empty report: error = %v, want nil", err)
	}
}

func TestHardwareAndNetInfo(t *testing.T) {
	object := func(size int) []byte {
		// {"k":"xxx…"} padded to exactly size bytes
		return []byte(`{"k":"` + strings.Repeat("x", size-8) + `"}`)
	}
	tests := []struct {
		name string
		json []byte
		hwOK bool
		niOK bool
	}{
		{"object", []byte(`{"host":{"os":"linux"}}`), true, true},
		{"object with leading space", []byte(" \n\t{\"a\":1}"), true, true},
		{"empty object", []byte(`{}`), true, true},
		{"nil", nil, false, false},
		{"empty", []byte{}, false, false},
		{"whitespace only", []byte("  "), false, false},
		{"array", []byte(`[1,2]`), false, false},
		{"string", []byte(`"x"`), false, false},
		{"number", []byte(`12`), false, false},
		{"null", []byte(`null`), false, false},
		{"truncated", []byte(`{"a":`), false, false},
		{"trailing garbage", []byte(`{"a":1}x`), false, false},
		{"raw control character in string", []byte("{\"a\":\"b\nc\"}"), false, false},
		{"8 KiB", object(8 << 10), true, true},
		{"8 KiB + 1", object(8<<10 + 1), true, false},
		{"64 KiB", object(64 << 10), true, false},
		{"64 KiB + 1", object(64<<10 + 1), false, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := Hardware(&ovpv1.Hardware{Json: tt.json}); (err == nil) != tt.hwOK {
				t.Errorf("Hardware() error = %v, want ok = %v", err, tt.hwOK)
			} else if err != nil && !errors.Is(err, ErrInvalid) {
				t.Errorf("Hardware() error = %v, want it to wrap ErrInvalid", err)
			}
			if err := NetInfo(&ovpv1.NetInfo{Json: tt.json}); (err == nil) != tt.niOK {
				t.Errorf("NetInfo() error = %v, want ok = %v", err, tt.niOK)
			} else if err != nil && !errors.Is(err, ErrInvalid) {
				t.Errorf("NetInfo() error = %v, want it to wrap ErrInvalid", err)
			}
		})
	}
	if err := Hardware(nil); !errors.Is(err, ErrInvalid) {
		t.Errorf("Hardware(nil) error = %v, want ErrInvalid", err)
	}
	if err := NetInfo(nil); !errors.Is(err, ErrInvalid) {
		t.Errorf("NetInfo(nil) error = %v, want ErrInvalid", err)
	}
	if MaxHardwareBytes != 65536 || MaxNetInfoBytes != 8192 {
		t.Errorf("MaxHardwareBytes, MaxNetInfoBytes = %d, %d; want 65536, 8192", MaxHardwareBytes, MaxNetInfoBytes)
	}
}
