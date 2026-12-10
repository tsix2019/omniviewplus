package collector

import (
	"context"
	"sort"
	"strings"
	"time"
)

// Sample is one metric value. Label is empty when the metric has no label.
type Sample struct {
	Metric string
	Label  string
	Value  float64
}

// Collector gathers one family of metrics.
type Collector interface {
	// Name is host, disk, diskio or net.
	Name() string
	// Unsupported lists the metric names this collector cannot provide on
	// the current platform.
	Unsupported() []string
	// Collect appends samples to out. elapsed is the time since the previous
	// call and is 0 on the first call.
	Collect(ctx context.Context, elapsed time.Duration, out []Sample) ([]Sample, error)
}

var registry []Collector

// Register adds a collector. Collectors call it from init().
func Register(c Collector) {
	for _, r := range registry {
		if r.Name() == c.Name() {
			panic("collector: duplicate registration of " + c.Name())
		}
	}
	registry = append(registry, c)
	sort.Slice(registry, func(i, j int) bool { return registry[i].Name() < registry[j].Name() })
}

func tokens(spec string) []string {
	spec = strings.TrimSpace(spec)
	if spec == "" {
		spec = "all"
	}
	var out []string
	for _, t := range strings.Split(spec, ",") {
		if t = strings.TrimSpace(t); t != "" {
			out = append(out, t)
		}
	}
	return out
}

// Enabled filters the registry by an OVP_COLLECTORS value such as "all",
// "all,-diskio" or "host,net". Tokens apply left to right.
func Enabled(spec string) []Collector {
	on := map[string]bool{}
	for _, t := range tokens(spec) {
		switch {
		case t == "all":
			for _, c := range registry {
				on[c.Name()] = true
			}
		case strings.HasPrefix(t, "-"):
			delete(on, t[1:])
		default:
			on[t] = true
		}
	}
	var out []Collector
	for _, c := range registry {
		if on[c.Name()] {
			out = append(out, c)
		}
	}
	return out
}

// Unknown returns the names in spec that match no registered collector.
func Unknown(spec string) []string {
	known := map[string]bool{"all": true}
	for _, c := range registry {
		known[c.Name()] = true
	}
	var out []string
	for _, t := range tokens(spec) {
		if n := strings.TrimPrefix(t, "-"); !known[n] {
			out = append(out, n)
		}
	}
	return out
}
