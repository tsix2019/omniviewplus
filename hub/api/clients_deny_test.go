package api_test

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/tsix2019/omniviewplus/hub/auth"
	"github.com/tsix2019/omniviewplus/hub/hubtest"
	"github.com/tsix2019/omniviewplus/hub/store"
)

// Per-client router traffic is denied by default: none of the generic
// device and metric endpoints shows it, to any role (phase 5 spec, section
// 6; preflight A1/C2 for the paged GET /api/v1/metrics). Only the
// operator-only clients endpoints serve it.
func TestGenericEndpointsDenyClientData(t *testing.T) {
	e := hubtest.New(t)
	ctx := context.Background()
	const mac = "a4:83:e7:12:34:56"
	id, err := e.Store.CreateDevice(ctx, "router", "", "hash-router", "")
	if err != nil {
		t.Fatal(err)
	}
	now := e.Clock.Now().UnixMilli()
	e.Store.AppendSamples([]store.SamplePoint{
		{DeviceID: id, Metric: "cpu.usage", TS: now, Value: 7},
		{DeviceID: id, Metric: "client.rx_bps", Label: mac, TS: now, Value: 1e6},
		{DeviceID: id, Metric: "client.tx_bps", Label: mac, TS: now, Value: 2e5},
		{DeviceID: id, Metric: "client.rx_total", Label: mac, TS: now, Value: 7e8},
	})
	if err := e.Store.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	if err := e.Store.SaveInventory(ctx, id, "clients", []byte(`{"clients":[{"mac":"`+mac+`","hostname":"alice-iphone"}],"total":1}`)); err != nil {
		t.Fatal(err)
	}

	clientQ := "metric=client.rx_bps&metric=client.tx_bps&metric=client.rx_total"
	// A cursor that points into the client series cannot widen the query.
	cursor := base64.RawURLEncoding.EncodeToString([]byte(fmt.Sprintf(`[%d,"client.",""]`, id)))
	paths := []string{
		"/api/v1/overview",
		fmt.Sprintf("/api/v1/devices/%d", id),
		fmt.Sprintf("/api/v1/devices/%d/series", id),
		fmt.Sprintf("/api/v1/devices/%d/inventory", id),
		fmt.Sprintf("/api/v1/devices/%d/metrics?%s&metric=cpu.usage", id, clientQ),
		fmt.Sprintf("/api/v1/devices/%d/metrics?metric=client.rx_bps&label=%s", id, url.QueryEscape(mac)),
		"/api/v1/metrics?metric=client.rx_bps",
		fmt.Sprintf("/api/v1/metrics?device=%d&metric=client.rx_total", id),
		fmt.Sprintf("/api/v1/metrics?device=%d&metric=client.tx_bps&label=%s", id, url.QueryEscape(mac)),
		fmt.Sprintf("/api/v1/metrics?device=%d&metric=client.rx_bps&cursor=%s", id, cursor),
	}
	for _, role := range []auth.Role{auth.RoleViewer, auth.RoleOperator, auth.RoleAdmin, hubtest.ReadOnly} {
		for _, p := range paths {
			resp := e.Do(role, http.MethodGet, p, nil) // also checked against openapi.yaml
			if resp.Status != http.StatusOK {
				t.Errorf("%s GET %s = %d %s", role, p, resp.Status, resp.Body)
				continue
			}
			body := string(resp.Body)
			for _, leak := range []string{"client.", mac, "alice-iphone"} {
				if strings.Contains(body, leak) {
					t.Errorf("%s GET %s contains %q: %s", role, p, leak, body)
				}
			}
		}
	}
	// The ordinary series are still there.
	for _, p := range []string{
		fmt.Sprintf("/api/v1/devices/%d", id),
		fmt.Sprintf("/api/v1/devices/%d/series", id),
		"/api/v1/metrics?metric=cpu.usage",
		fmt.Sprintf("/api/v1/devices/%d/metrics?%s&metric=cpu.usage", id, clientQ),
	} {
		if resp := e.Do(auth.RoleViewer, http.MethodGet, p, nil); !strings.Contains(string(resp.Body), "cpu.usage") {
			t.Errorf("GET %s lost cpu.usage: %s", p, resp.Body)
		}
	}
}
