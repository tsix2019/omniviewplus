//go:build ovp_lite

package collector

import (
	"reflect"
	"testing"
)

func TestLiteBuildRegistersStubs(t *testing.T) {
	all := registered("all")
	want := map[string][]string{
		"gpu": gpuMetrics, "smart": smartMetrics, "pools": poolsMetrics,
		"containers": containersMetrics, "services": servicesMetrics,
	}
	for name, metrics := range want {
		c := all[name]
		if c == nil {
			t.Errorf("%s missing", name)
			continue
		}
		if _, ok := c.(unsupportedOnly); !ok {
			t.Errorf("%s is %T, want the unsupportedOnly stub", name, c)
		}
		if !reflect.DeepEqual(c.Unsupported(), metrics) {
			t.Errorf("%s Unsupported = %v", name, c.Unsupported())
		}
		if _, ok := c.(Snapshotter); ok {
			t.Errorf("%s stub must not produce snapshots", name)
		}
	}
}
