//go:build !ovp_no_router

package collector

import (
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/tsix2019/omniviewplus/proto/metrics"
)

// The router collector is registered in the full and the lite build, on
// every platform: outside Linux as a stub (decision P3-a).
func TestRouterIsRegistered(t *testing.T) {
	c := registered("all")["router"]
	if c == nil {
		t.Fatal("the router collector is not registered")
	}
	if _, stub := c.(unsupportedOnly); stub != (runtime.GOOS != "linux") {
		t.Fatalf("router is %T on %s", c, runtime.GOOS)
	}
	if runtime.GOOS != "linux" {
		if !reflect.DeepEqual(c.Unsupported(), metrics.Router()) {
			t.Fatalf("Unsupported = %v, want every router metric", c.Unsupported())
		}
		// Also in the lite build: the reason is the platform, not the build.
		if r := c.(Explainer).UnsupportedReason(); !strings.Contains(r, "Linux") {
			t.Fatalf("UnsupportedReason = %q", r)
		}
	}
}
