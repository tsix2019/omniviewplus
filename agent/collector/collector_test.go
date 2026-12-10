package collector

import (
	"context"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"log/slog"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/internal/clock"
)

type fakeCollector struct {
	name        string
	unsupported []string
	elapsed     []time.Duration
	err         error
	panics      bool
}

func (f *fakeCollector) Name() string          { return f.name }
func (f *fakeCollector) Unsupported() []string { return f.unsupported }
func (f *fakeCollector) Collect(_ context.Context, elapsed time.Duration, out []Sample) ([]Sample, error) {
	f.elapsed = append(f.elapsed, elapsed)
	if f.panics {
		panic("boom")
	}
	return append(out, Sample{Metric: f.name + ".x", Value: 1}), f.err
}

// withRegistry replaces the global registry for the duration of a test.
func withRegistry(t *testing.T, cols ...Collector) {
	t.Helper()
	saved := registry
	registry = nil
	for _, c := range cols {
		Register(c)
	}
	t.Cleanup(func() { registry = saved })
}

func names(cols []Collector) string {
	var out []string
	for _, c := range cols {
		out = append(out, c.Name())
	}
	return strings.Join(out, ",")
}

// find returns the value of the sample with the given metric and label.
func find(samples []Sample, metric, label string) (float64, bool) {
	for _, s := range samples {
		if s.Metric == metric && s.Label == label {
			return s.Value, true
		}
	}
	return 0, false
}

// mustFind fails the test when the sample is missing.
func mustFind(t *testing.T, samples []Sample, metric, label string) float64 {
	t.Helper()
	v, ok := find(samples, metric, label)
	if !ok {
		t.Fatalf("no sample %s{%s} in %v", metric, label, samples)
	}
	return v
}

func TestEnabled(t *testing.T) {
	withRegistry(t, &fakeCollector{name: "net"}, &fakeCollector{name: "host"}, &fakeCollector{name: "disk"})
	cases := map[string]string{
		"":              "disk,host,net",
		"all":           "disk,host,net",
		"all,-disk":     "host,net",
		" all , -net ":  "disk,host",
		"host":          "host",
		"host,net,-net": "host",
		"-host,all":     "disk,host,net",
		"bogus":         "",
	}
	for spec, want := range cases {
		if got := names(Enabled(spec)); got != want {
			t.Errorf("Enabled(%q) = %q, want %q", spec, got, want)
		}
	}
	if got := Unknown("all,-bogus,host,nope"); !reflect.DeepEqual(got, []string{"bogus", "nope"}) {
		t.Errorf("Unknown = %v", got)
	}
}

func TestRegisterDuplicatePanics(t *testing.T) {
	withRegistry(t, &fakeCollector{name: "host"})
	defer func() {
		if recover() == nil {
			t.Error("duplicate Register should panic")
		}
	}()
	Register(&fakeCollector{name: "host"})
}

func TestRunnerElapsedAndIsolation(t *testing.T) {
	clk := clock.NewFake(time.Unix(1_800_000_000, 0))
	good := &fakeCollector{name: "good"}
	bad := &fakeCollector{name: "bad", err: errors.New("nope")}
	wild := &fakeCollector{name: "wild", panics: true}
	r := NewRunner([]Collector{bad, wild, good}, clk, slog.New(slog.DiscardHandler))

	first := r.Collect(context.Background())
	if len(first) != 2 { // bad still returned its sample, wild panicked, good worked
		t.Fatalf("first collect returned %d samples, want 2: %v", len(first), first)
	}
	clk.Advance(30 * time.Second)
	r.Collect(context.Background())
	if !reflect.DeepEqual(good.elapsed, []time.Duration{0, 30 * time.Second}) {
		t.Errorf("elapsed = %v, want [0 30s]", good.elapsed)
	}
}

func TestRunnerLogsEachCollectorOncePerMinute(t *testing.T) {
	clk := clock.NewFake(time.Unix(1_800_000_000, 0))
	var buf strings.Builder
	bad := &fakeCollector{name: "bad", err: errors.New("nope")}
	r := NewRunner([]Collector{bad}, clk, slog.New(slog.NewTextHandler(&buf, nil)))
	for i := 0; i < 5; i++ {
		r.Collect(context.Background())
		clk.Advance(10 * time.Second)
	}
	if n := strings.Count(buf.String(), "collector failed"); n != 1 {
		t.Errorf("logged %d times within a minute, want 1", n)
	}
	clk.Advance(time.Minute)
	r.Collect(context.Background())
	if n := strings.Count(buf.String(), "collector failed"); n != 2 {
		t.Errorf("logged %d times after a minute, want 2", n)
	}
}

func TestRunnerUnsupported(t *testing.T) {
	r := NewRunner([]Collector{
		&fakeCollector{name: "a", unsupported: []string{"load.5", "load.1"}},
		&fakeCollector{name: "b", unsupported: []string{"diskio.busy", "load.1"}},
	}, clock.NewFake(time.Unix(0, 0)), slog.New(slog.DiscardHandler))
	want := []string{"diskio.busy", "load.1", "load.5"}
	if got := r.Unsupported(); !reflect.DeepEqual(got, want) {
		t.Errorf("Unsupported = %v, want %v", got, want)
	}
}

func TestCounterAndRates(t *testing.T) {
	var c counter
	if _, ok := c.delta(100); ok {
		t.Error("first observation must not produce a delta")
	}
	if d, ok := c.delta(160); !ok || d != 60 {
		t.Errorf("delta = %d %v, want 60 true", d, ok)
	}
	if _, ok := c.delta(10); ok {
		t.Error("a counter reset must not produce a delta")
	}
	if d, ok := c.delta(25); !ok || d != 15 {
		t.Errorf("delta after reset = %d %v, want 15 true", d, ok)
	}
	if v, ok := perSecond(300, 30*time.Second); !ok || v != 10 {
		t.Errorf("perSecond = %v %v, want 10 true", v, ok)
	}
	if _, ok := perSecond(300, 0); ok {
		t.Error("perSecond with zero elapsed must report false")
	}
	if clampPct(-3) != 0 || clampPct(140) != 100 || clampPct(42.5) != 42.5 {
		t.Error("clampPct is wrong")
	}
}

// Every metric name this package emits must exist in proto/metrics/names.go.
func TestNamesExistInProtoMetrics(t *testing.T) {
	path := filepath.Join("..", "..", "proto", "metrics", "names.go")
	f, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
	if err != nil {
		t.Fatalf("parse %s: %v", path, err)
	}
	known := map[string]bool{}
	ast.Inspect(f, func(n ast.Node) bool {
		if lit, ok := n.(*ast.BasicLit); ok && lit.Kind == token.STRING {
			if s, err := strconv.Unquote(lit.Value); err == nil {
				known[s] = true
			}
		}
		return true
	})
	for _, n := range allNames {
		if !known[n] {
			t.Errorf("metric %q is not declared in proto/metrics/names.go", n)
		}
	}
	if len(allNames) != 21 {
		t.Errorf("allNames has %d entries, want the 21 metrics of spec section 5", len(allNames))
	}
}
