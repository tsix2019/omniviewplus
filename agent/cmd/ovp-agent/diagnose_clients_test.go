//go:build linux && !ovp_no_router

package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/tsix2019/omniviewplus/agent/collector"
	"github.com/tsix2019/omniviewplus/proto/metrics"
)

// The sample list and the snapshot summary of diagnose hide client identifiers.
func TestDiagnoseHidesClientSamples(t *testing.T) {
	var out bytes.Buffer
	printSamples(&out, []collector.Sample{
		{Metric: "cpu.usage", Value: 1},
		{Metric: metrics.ClientRxTotal, Label: "a4:83:e7:12:34:56", Value: 2},
		{Metric: metrics.ClientRxBPS, Label: "a4:83:e7:12:34:56", Value: 3},
	})
	if s := out.String(); !strings.Contains(s, "samples (3):") || !strings.Contains(s, "cpu.usage") ||
		!strings.Contains(s, "client.*") || !strings.Contains(s, " 2 samples") || strings.Contains(s, "a4:83:e7") {
		t.Errorf("samples:\n%s", s)
	}
	snap := `{"clients":[{"mac":"a4:83:e7:12:34:56","ip":"198.51.100.23","hostname":"Alice-iPhone"}],"total":5}`
	if got := clientsSummary([]byte(snap)); !strings.HasPrefix(got, "1 clients reported (total 5)") {
		t.Errorf("clientsSummary = %q", got)
	}
	if got := clientsSummary([]byte(`{"clients":["a4:83:e7:12:34:56"`)); strings.Contains(got, "a4:83") {
		t.Errorf("clientsSummary of a broken snapshot = %q", got)
	}
}
