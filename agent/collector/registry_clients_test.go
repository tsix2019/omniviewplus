//go:build !ovp_no_router

package collector

import (
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/tsix2019/omniviewplus/proto/metrics"
)

// Like the router collector (decision P3-a), the clients collector is
// registered in the full and the lite build on every platform: outside
// Linux as a stub.
func TestClientsIsRegistered(t *testing.T) {
	c := registered("all")["clients"]
	if c == nil {
		t.Fatal("the clients collector is not registered")
	}
	if _, real := c.(*clientsCollector); real != (runtime.GOOS == "linux") {
		t.Fatalf("clients is %T on %s", c, runtime.GOOS)
	}
	if runtime.GOOS != "linux" {
		if !reflect.DeepEqual(c.Unsupported(), metrics.ClientNames()) {
			t.Fatalf("Unsupported = %v, want every client metric", c.Unsupported())
		}
		if r := c.(Explainer).UnsupportedReason(); !strings.Contains(r, "Linux") {
			t.Fatalf("UnsupportedReason = %q", r)
		}
		if _, ok := c.(Snapshotter); ok {
			t.Fatal("the stub must not produce snapshots")
		}
	}
}
