package metricsexport

import (
	"bytes"
	"net/http"
	"strings"
	"testing"

	"github.com/tsix2019/omniviewplus/agent/collector"
	"github.com/tsix2019/omniviewplus/proto/metrics"
)

func TestWriteOmitsClientMetrics(t *testing.T) {
	var buf bytes.Buffer
	err := Write(&buf, []collector.Sample{
		{Metric: "cpu.usage", Value: 12.5},
		{Metric: "client.rx_bps", Label: "a4:83:e7:12:34:56", Value: 1e6},
		{Metric: "client.rx_total", Label: "a4:83:e7:12:34:56", Value: 7e8},
	}, 1_790_000_000_000)
	if err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	if !strings.Contains(out, "ovp_cpu_usage") {
		t.Fatalf("cpu.usage is missing:\n%s", out)
	}
	if strings.Contains(out, "client") || strings.Contains(out, "a4:83:e7") {
		t.Errorf("per-client data reached /metrics:\n%s", out)
	}
}

// Every client.* metric stays out of the served endpoint, whatever order the
// collection has (Task 3 review, gate b).
func TestExporterServesNoClientMetrics(t *testing.T) {
	var in []collector.Sample
	for _, name := range metrics.ClientNames() {
		in = append(in, collector.Sample{Metric: name, Label: "3c:22:fb:aa:bb:01", Value: 1})
	}
	in = append(in, collector.Sample{Metric: "mem.used", Value: 2})
	for _, name := range metrics.ClientNames() {
		in = append(in, collector.Sample{Metric: name, Label: "b8:27:eb:01:02:03", Value: 3})
	}
	e := New()
	addr := start(t, e)
	e.Update(in, at)
	rec := do(t, addr, http.MethodGet, "/metrics", addr)
	if rec.status != http.StatusOK || !strings.Contains(rec.body, "ovp_mem_used") {
		t.Fatalf("GET /metrics = %d:\n%s", rec.status, rec.body)
	}
	for _, bad := range []string{"client", "3c:22:fb", "b8:27:eb"} {
		if strings.Contains(rec.body, bad) {
			t.Errorf("/metrics contains %q:\n%s", bad, rec.body)
		}
	}
}
