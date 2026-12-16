package mcpserver_test

import (
	"context"
	"strings"
	"testing"

	"github.com/tsix2019/omniviewplus/hub/hubtest"
	"github.com/tsix2019/omniviewplus/hub/store"
)

// Per-client router traffic never reaches an AI client: every MCP tool that
// reads metrics goes through the store's generic readers, which deny it.
func TestToolsNeverShowClientData(t *testing.T) {
	r := newRig(t, true)
	ctx := context.Background()
	const mac = "a4:83:e7:12:34:56"
	now := hubtest.StartMS
	r.Store.AppendSamples([]store.SamplePoint{
		{DeviceID: r.nas, Metric: "client.rx_bps", Label: mac, TS: now - 1000, Value: 1e6},
		{DeviceID: r.nas, Metric: "client.tx_total", Label: mac, TS: now - 1000, Value: 7e8},
	})
	if err := r.Store.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	if err := r.Store.SaveInventory(ctx, r.nas, "clients", []byte(`{"clients":[{"mac":"`+mac+`","hostname":"alice-iphone"}],"total":1}`)); err != nil {
		t.Fatal(err)
	}
	cs := r.connect(t, r.Token(hubtest.ReadOnly))
	noLeak := func(what, text string) {
		t.Helper()
		if strings.Contains(text, "client.") || strings.Contains(text, mac) || strings.Contains(text, "alice-iphone") {
			t.Errorf("%s leaked client data: %s", what, text)
		}
	}
	for _, c := range []struct {
		tool string
		args map[string]any
	}{
		{"list_devices", nil},
		{"get_device", map[string]any{"device": "nas"}},
		{"list_metrics", map[string]any{"device": "nas"}},
	} {
		isErr, text := call(t, cs, c.tool, c.args, nil)
		if isErr {
			t.Fatalf("%s: %s", c.tool, text)
		}
		noLeak(c.tool, text)
	}
	if _, text := call(t, cs, "list_metrics", map[string]any{"device": "nas"}, nil); !strings.Contains(text, "cpu.usage") {
		t.Fatalf("list_metrics lost the ordinary metrics: %s", text)
	}
	for _, args := range []map[string]any{
		{"device": "nas", "metric": "client.rx_bps", "range": "1h"},
		{"device": "nas", "metric": "client.rx_bps", "label": mac, "range": "1h"},
	} {
		isErr, text := call(t, cs, "query_metric", args, nil)
		if !isErr {
			t.Errorf("query_metric %v answered: %s", args, text)
		}
		if strings.Contains(text, "1000000") || strings.Contains(text, "1e+06") {
			t.Errorf("query_metric %v leaked a value: %s", args, text)
		}
	}
}
