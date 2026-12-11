package ingest

import (
	"slices"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
	"github.com/tsix2019/omniviewplus/proto/validate"
)

func bigMultistep(id int64, bodyBytes int) *ovpv1.ProbeSpec {
	return &ovpv1.ProbeSpec{Id: id, Kind: "multistep", IntervalSec: 60, TimeoutSec: 10, Steps: []*ovpv1.HttpStep{
		{Method: "POST", Url: "http://h/", Body: strings.Repeat("b", bodyBytes)},
	}}
}

func TestFitConfigKeepsTheConfigInOneFrame(t *testing.T) {
	cfg := &ovpv1.Config{IntervalSec: 30}
	for id := int64(1); id <= 20; id++ {
		cfg.Probes = append(cfg.Probes, bigMultistep(id, validate.MaxMultistepBytes-64))
	}
	small := &ovpv1.ProbeSpec{Id: 99, Kind: "tcp", Target: "127.0.0.1:22", IntervalSec: 60, TimeoutSec: 5}
	cfg.Probes = append(cfg.Probes, small)

	dropped := fitConfig(cfg, configBudget)
	msg := &ovpv1.HubMessage{Body: &ovpv1.HubMessage_Config{Config: cfg}}
	if n := proto.Size(msg); n > validate.MaxFrameBytes {
		t.Fatalf("Config frame is %d bytes, over the agent's limit %d", n, validate.MaxFrameBytes)
	}
	if len(dropped) == 0 || len(cfg.Probes)+len(dropped) != 21 {
		t.Fatalf("kept %d, dropped %v; want some of the 21 probes dropped", len(cfg.Probes), dropped)
	}
	if cfg.Probes[0].GetId() != 1 || slices.Contains(dropped, 99) {
		t.Fatalf("probes that fit must be kept in order: kept first %d, dropped %v", cfg.Probes[0].GetId(), dropped)
	}
	for _, p := range cfg.Probes {
		if slices.Contains(dropped, p.GetId()) {
			t.Fatalf("probe %d both kept and dropped", p.GetId())
		}
	}
}

func TestFitConfigLeavesSmallConfigsAlone(t *testing.T) {
	cfg := &ovpv1.Config{IntervalSec: 30, Probes: []*ovpv1.ProbeSpec{bigMultistep(1, 100), bigMultistep(2, 100)}}
	if dropped := fitConfig(cfg, configBudget); len(dropped) != 0 || len(cfg.Probes) != 2 {
		t.Fatalf("dropped %v, kept %d; want nothing dropped", dropped, len(cfg.Probes))
	}
}

func TestProbeResultDetailLosesBidiControls(t *testing.T) {
	e := newEnv(t)
	id, tok := e.addDevice(t, "web-1")
	p := e.addProbe(t, id, "p1", "http", true)
	c, _, _ := e.connect(t, bearer(tok), helloMsg())

	e.clk.Advance(10 * time.Second)
	m := reportMsg(0)
	m.GetReport().ProbeResults = []*ovpv1.ProbeResult{
		{ProbeId: p, CheckedAtMs: 5_000_000, Detail: "x509: certificate is valid for \u202egnp.live\u202c, not h"},
	}
	send(t, c, m)
	e.waitFrames(t, 1)
	if len(e.probes) != 1 {
		t.Fatalf("OnProbe fired %d times, want 1", len(e.probes))
	}
	if got := (<-e.probes).r.GetDetail(); got != "x509: certificate is valid for gnp.live, not h" {
		t.Fatalf("detail = %q, want the bidi controls removed", got)
	}
}
