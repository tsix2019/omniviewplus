package attention_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/tsix2019/omniviewplus/hub/attention"
	"github.com/tsix2019/omniviewplus/hub/hubtest"
	"github.com/tsix2019/omniviewplus/hub/store"
)

// The attention list reads the store's generic readers, which deny
// per-client data: a router full of client series (values that would
// trigger items if they were disk or pool series) adds nothing.
func TestAttentionIgnoresClientData(t *testing.T) {
	e := hubtest.New(t)
	ctx := context.Background()
	const mac = "a4:83:e7:12:34:56"
	id, err := e.Store.CreateDevice(ctx, "router", "", "hash-router", "")
	if err != nil {
		t.Fatal(err)
	}
	now := e.Clock.Now().UnixMilli()
	var pts []store.SamplePoint
	for i := int64(0); i < 10; i++ {
		ts := now - (10-i)*3_600_000
		pts = append(pts,
			store.SamplePoint{DeviceID: id, Metric: "client.rx_bps", Label: mac, TS: ts, Value: float64(90 + i)},
			store.SamplePoint{DeviceID: id, Metric: "client.rx_total", Label: mac, TS: ts, Value: 99},
		)
	}
	e.Store.AppendSamples(pts)
	if err := e.Store.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	svc := attention.New(e.Store, e.Clock, "0.7.0", func(int64) bool { return true })
	items, _, err := svc.Items(ctx)
	if err != nil {
		t.Fatal(err)
	}
	js, _ := json.Marshal(items)
	if len(items) != 0 || strings.Contains(string(js), mac) || strings.Contains(string(js), "client.") {
		t.Errorf("attention items = %s; want none", js)
	}
}
