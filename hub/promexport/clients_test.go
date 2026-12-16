package promexport

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/tsix2019/omniviewplus/hub/hubtest"
	"github.com/tsix2019/omniviewplus/hub/store"
)

// The hub's Prometheus export never carries per-client router traffic: its
// series come from store.PromSnapshot, which denies client.* metrics.
func TestExport_NoClientData(t *testing.T) {
	s := seed(t)
	const mac = "a4:83:e7:12:34:56"
	s.e.Store.AppendSamples([]store.SamplePoint{
		{DeviceID: s.d2, Metric: "client.rx_bps", Label: mac, TS: s.now, Value: 1e6},
		{DeviceID: s.d2, Metric: "client.tx_total", Label: mac, TS: s.now, Value: 7e8},
	})
	if err := s.e.Store.Flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	resp := s.e.Do(hubtest.ReadOnly, http.MethodGet, "/metrics", nil)
	if resp.Status != http.StatusOK {
		t.Fatalf("/metrics = %d", resp.Status)
	}
	body := string(resp.Body)
	for _, leak := range []string{"client_", "client.", mac} {
		if strings.Contains(body, leak) {
			t.Errorf("/metrics output contains %q", leak)
		}
	}
	if !strings.Contains(body, "cpu_usage") {
		t.Errorf("/metrics lost the ordinary series:\n%s", body)
	}
}
