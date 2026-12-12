package main

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/agent/collector"
	"github.com/tsix2019/omniviewplus/agent/config"
	"github.com/tsix2019/omniviewplus/internal/clock"
	"github.com/tsix2019/omniviewplus/proto/capability"
	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
)

// resetDeep restores the process-wide v0.2 collector options after a test,
// so that no fake clock or ended context leaks into later tests (A4-1).
func resetDeep(t *testing.T) {
	t.Helper()
	t.Cleanup(func() { collector.SetDeepOptions(collector.DeepOptions{}) })
}

func TestNewExtensionWithoutCollectors(t *testing.T) {
	resetDeep(t)
	var sent []*ovpv1.AgentMessage
	send := func(m *ovpv1.AgentMessage) bool { sent = append(sent, m); return true }
	clk := clock.NewFake(time.UnixMilli(1790000000000))
	ctx := context.Background()

	setupDeep(ctx, deepSettings{}, clk) // must accept the zero value
	ext := newExtension(ctx, deepSettings{ContainerLogs: true}, nil, send, clk, nil)

	if caps := ext.Capabilities(); caps == nil || len(caps) != 0 {
		t.Fatalf("Capabilities = %#v, want empty non-nil", caps)
	}
	// Without a containers collector, log requests are refused, not ignored.
	req := &ovpv1.HubMessage{Body: &ovpv1.HubMessage_LogRequest{
		LogRequest: &ovpv1.LogRequest{StreamId: 9, Source: "container", Name: "web"},
	}}
	if !ext.HandleHub(req) {
		t.Fatal("LogRequest must be consumed by the extension")
	}
	if len(sent) != 1 || !sent[0].GetLogChunk().GetEof() || sent[0].GetLogChunk().GetStreamId() != 9 {
		t.Fatalf("sent = %v", sent)
	}
}

func TestDeepSettingsFromConfig(t *testing.T) {
	cfg := &config.Config{DockerHost: "unix:///p.sock", Smartctl: "/s", ContainerLogs: true}
	if s := deepSettingsFrom(cfg, true); s != (deepSettings{DockerHost: "unix:///p.sock", Smartctl: "/s", ContainerLogs: true, Inline: true}) {
		t.Errorf("deepSettingsFrom = %+v", s)
	}
}

// setupDeep hands the shutdown context and the settings to the collectors.
func TestSetupDeepPassesContextAndSettings(t *testing.T) {
	resetDeep(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	clk := clock.NewFake(time.UnixMilli(1790000000000))
	var got collector.DeepOptions
	orig := setDeepOptions
	setDeepOptions = func(o collector.DeepOptions) { got = o }
	t.Cleanup(func() { setDeepOptions = orig })
	setupDeep(ctx, deepSettings{Smartctl: "/x/smartctl", Inline: true}, clk)
	if got.Context != ctx || got.Clock != clk || got.Smartctl != "/x/smartctl" || !got.Inline ||
		got.DockerHost != config.DefaultDockerHost || got.Runner == nil {
		t.Errorf("deep options = %+v", got)
	}
}

func TestBuildHelloCarriesCapabilities(t *testing.T) {
	caps := []string{capability.ForSnapshot(capability.KindSmart), capability.LogsContainer}
	h, err := buildHello(context.Background(), &config.Config{}, nil, caps)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(h.GetCapabilities(), caps) {
		t.Errorf("Hello.Capabilities = %v, want %v", h.GetCapabilities(), caps)
	}
}

// The transport asks for a fresh Hello on every dial: the capabilities and
// the unsupported metrics are evaluated again, the rest of the Hello stays.
func TestHelloBuilderReevaluatesOnEveryCall(t *testing.T) {
	base, err := buildHello(context.Background(), &config.Config{Name: "box"}, []string{"gpu.util"}, []string{"probe.dns"})
	if err != nil {
		t.Fatal(err)
	}
	caps := []string{"probe.dns"}
	unsupported := []string{"gpu.util", "container.cpu"}
	build := helloBuilder(base, func() []string { return unsupported }, func() []string { return caps }, nil)

	h := build()
	if !slices.Equal(h.GetCapabilities(), []string{"probe.dns"}) || !slices.Equal(h.GetUnsupportedMetrics(), unsupported) {
		t.Fatalf("first Hello = %v", h)
	}
	caps = []string{"probe.dns", "snapshot.containers", "logs.container", "probe.container"}
	unsupported = []string{"gpu.util"}
	h = build()
	if !slices.Equal(h.GetCapabilities(), caps) || !slices.Equal(h.GetUnsupportedMetrics(), unsupported) {
		t.Fatalf("Hello after the runtime appeared = %v", h)
	}
	if h.GetHostname() != base.GetHostname() || h.GetNameHint() != "box" || h.GetAgentVersion() != base.GetAgentVersion() {
		t.Fatalf("the rest of the Hello changed: %v", h)
	}
	if slices.Equal(base.GetCapabilities(), caps) {
		t.Fatal("building a Hello must not modify the base Hello")
	}

	// The Hello is validated like the first one: an unknown capability is
	// dropped, and the caller's slices are not rewritten in place.
	caps = []string{"not a capability!", "probe.dns"}
	unsupported = []string{"gpu.util", "gpu.util"}
	if h := build(); !slices.Equal(h.GetCapabilities(), []string{"probe.dns"}) || !slices.Equal(h.GetUnsupportedMetrics(), []string{"gpu.util"}) {
		t.Fatalf("validated Hello = %v", h)
	}
	if !slices.Equal(caps, []string{"not a capability!", "probe.dns"}) || !slices.Equal(unsupported, []string{"gpu.util", "gpu.util"}) {
		t.Fatalf("the builder changed its inputs: %v %v", caps, unsupported)
	}
}

// fakeDenied is a collector that lacks rights.
type fakeDenied struct {
	name   string
	denied bool
}

func (f fakeDenied) Name() string              { return f.name }
func (f fakeDenied) Unsupported() []string     { return []string{f.name + ".x"} }
func (f fakeDenied) UnsupportedReason() string { return "permission denied" }
func (f fakeDenied) AccessDenied() bool        { return f.denied }
func (f fakeDenied) Collect(_ context.Context, _ time.Duration, out []collector.Sample) ([]collector.Sample, error) {
	return out, nil
}

// diagnose suggests a grant only where one exists (a systemd service) and
// only for a permission problem.
func TestCollectorStatusGrantHints(t *testing.T) {
	orig := systemdService
	t.Cleanup(func() { systemdService = orig })
	cases := []struct {
		name    string
		systemd bool
		c       collector.Collector
		cfg     config.Config
		want    string
		notWant string
	}{
		{"smart, systemd, no grant", true, fakeDenied{"smart", true}, config.Config{}, "--enable-smart", ""},
		{"smart, systemd, granted", true, fakeDenied{"smart", true}, config.Config{EnableSmart: true}, "NVMe", "with --enable"},
		{"docker, systemd, no grant", true, fakeDenied{"containers", true}, config.Config{}, "--enable-docker", ""},
		{"docker, systemd, granted", true, fakeDenied{"containers", true}, config.Config{EnableDocker: true}, "docker group", "with --enable"},
		{"smart, other service manager", false, fakeDenied{"smart", true}, config.Config{}, "permission denied", "--enable"},
		{"not a permission problem", true, fakeDenied{"smart", false}, config.Config{}, "permission denied", "--enable"},
	}
	for _, tc := range cases {
		systemdService = func() bool { return tc.systemd }
		got := collectorStatus(tc.c, &tc.cfg)
		if !strings.Contains(got, tc.want) || tc.notWant != "" && strings.Contains(got, tc.notWant) {
			t.Errorf("%s: status = %q, want %q and not %q", tc.name, got, tc.want, tc.notWant)
		}
	}
}
