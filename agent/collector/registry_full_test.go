//go:build !ovp_lite

package collector

import "testing"

func TestFullBuildRegistersRealCollectors(t *testing.T) {
	all := registered("all")
	if _, ok := all["gpu"].(*gpuCollector); !ok {
		t.Errorf("gpu is %T, want *gpuCollector", all["gpu"])
	}
	if _, ok := all["smart"].(*smartCollector); !ok {
		t.Errorf("smart is %T, want *smartCollector", all["smart"])
	}
	if _, ok := all["smart"].(Snapshotter); !ok {
		t.Error("smart must implement Snapshotter")
	}
}
