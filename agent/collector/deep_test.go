package collector

import (
	"context"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/internal/clock"
)

func sampleValue(t *testing.T, ss []Sample, metric, label string) float64 {
	t.Helper()
	for _, s := range ss {
		if s.Metric == metric && s.Label == label {
			return s.Value
		}
	}
	t.Fatalf("sample %s{%s} not found in %v", metric, label, ss)
	return 0
}

func hasSample(ss []Sample, metric, label string) bool {
	for _, s := range ss {
		if s.Metric == metric && s.Label == label {
			return true
		}
	}
	return false
}

func near(a, b float64) bool { return math.Abs(a-b) < 1e-6 }

func fixture(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", filepath.FromSlash(name)))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	return string(b)
}

func testClock() *clock.Fake { return clock.NewFake(time.UnixMilli(1790000000000)) }

func TestRefresherHonoursInterval(t *testing.T) {
	clk := testClock()
	r := &refresher{interval: 10 * time.Second}
	n := 0
	fn := func(context.Context) { n++ }

	r.kick(clk, true, fn)
	r.kick(clk, true, fn)
	if n != 1 {
		t.Fatalf("after two immediate kicks n = %d, want 1", n)
	}
	clk.Advance(9 * time.Second)
	r.kick(clk, true, fn)
	if n != 1 {
		t.Fatalf("kick before the interval elapsed ran fn (n = %d)", n)
	}
	clk.Advance(time.Second)
	r.kick(clk, true, fn)
	if n != 2 {
		t.Fatalf("kick after the interval did not run fn (n = %d)", n)
	}
}

func TestRefresherZeroIntervalRunsEveryTime(t *testing.T) {
	clk := testClock()
	r := &refresher{}
	n := 0
	for i := 0; i < 3; i++ {
		r.kick(clk, true, func(context.Context) { n++ })
	}
	if n != 3 {
		t.Fatalf("n = %d, want 3", n)
	}
}

func TestRefresherSkipsWhileRunning(t *testing.T) {
	clk := testClock()
	r := &refresher{}
	started, release, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
	r.kick(clk, false, func(context.Context) {
		close(started)
		<-release
		close(done)
	})
	<-started
	ran := false
	r.kick(clk, false, func(context.Context) { ran = true }) // skipped: returns without starting anything
	close(release)
	<-done
	if ran {
		t.Fatal("a second refresh started while the first was still running")
	}
}

func TestSampleCache(t *testing.T) {
	var c sampleCache
	if got := c.appendTo(nil); len(got) != 0 || c.snapshot() != nil {
		t.Fatal("empty cache must yield nothing")
	}
	c.set([]Sample{{Metric: "m", Label: "l", Value: 1}}, []byte(`{}`))
	out := c.appendTo([]Sample{{Metric: "x"}})
	if len(out) != 2 || out[1].Metric != "m" {
		t.Fatalf("appendTo = %v", out)
	}
	if string(c.snapshot()) != `{}` {
		t.Fatalf("snapshot = %q", c.snapshot())
	}
	c.kill()
	if !c.isDead() || len(c.appendTo(nil)) != 0 || c.snapshot() != nil {
		t.Fatal("a dead cache must yield nothing")
	}
}

func TestDeepOptionsDefaults(t *testing.T) {
	t.Setenv("HOST_SYS", "")
	t.Setenv("HOST_PROC", "/host/proc")
	o := DeepOptions{}.withDefaults()
	if o.Runner == nil || o.Clock == nil {
		t.Fatal("Runner and Clock must default to non-nil")
	}
	if o.SysRoot != "/sys" || o.ProcRoot != "/host/proc" {
		t.Fatalf("roots = %q %q", o.SysRoot, o.ProcRoot)
	}
	if o.DockerHost != "unix:///var/run/docker.sock" || o.Smartctl != "smartctl" {
		t.Fatalf("defaults = %q %q", o.DockerHost, o.Smartctl)
	}
}

func TestUnsupportedOnly(t *testing.T) {
	u := unsupportedOnly{name: "gpu", metrics: gpuMetrics}
	if u.Name() != "gpu" || len(u.Unsupported()) != len(gpuMetrics) {
		t.Fatalf("stub = %v %v", u.Name(), u.Unsupported())
	}
	out, err := u.Collect(context.Background(), 0, nil)
	if err != nil || len(out) != 0 {
		t.Fatalf("Collect = %v, %v", out, err)
	}
}

func TestClipLabel(t *testing.T) {
	long := make([]rune, 200)
	for i := range long {
		long[i] = '温'
	}
	if got := []rune(clipLabel(string(long))); len(got) != 128 {
		t.Fatalf("len = %d, want 128", len(got))
	}
	if clipLabel("short") != "short" {
		t.Fatal("short labels must be unchanged")
	}
}

func TestDeepBaseReresolvesAfterSetDeepOptions(t *testing.T) {
	t.Cleanup(func() { SetDeepOptions(DeepOptions{}) })
	var b deepBase
	SetDeepOptions(DeepOptions{SysRoot: "/first", Inline: true})
	if o := b.opts(); o.SysRoot != "/first" || !o.Inline {
		t.Fatalf("opts = %+v", o)
	}
	SetDeepOptions(DeepOptions{SysRoot: "/second"})
	if o := b.opts(); o.SysRoot != "/second" || o.Inline {
		t.Fatalf("opts did not follow SetDeepOptions: %+v", o)
	}
	preset := &DeepOptions{SysRoot: "/preset"}
	p := deepBase{preset: preset}
	SetDeepOptions(DeepOptions{SysRoot: "/third"})
	if o := p.opts(); o.SysRoot != "/preset" {
		t.Fatalf("preset overridden: %+v", o)
	}
}

func TestRefresherRecoversFromPanic(t *testing.T) {
	clk := testClock()
	r := &refresher{}
	func() {
		defer func() { _ = recover() }()
		r.kick(clk, true, func(context.Context) { panic("boom") })
	}()
	ran := false
	r.kick(clk, true, func(context.Context) { ran = true })
	if !ran {
		t.Fatal("refresher stayed wedged after a panicking refresh")
	}
}
