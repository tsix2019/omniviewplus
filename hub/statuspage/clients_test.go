package statuspage

import (
	"context"
	"testing"

	"github.com/tsix2019/omniviewplus/hub/store"
)

// A device on a public status page that reports per-client traffic shows
// none of it: status pages read no metrics at all, and the store's generic
// readers deny client.* anyway.
func TestPublicResponsesDoNotLeakClientData(t *testing.T) {
	env, pub := publicEnv(t, true, testDomain)
	ctx := context.Background()
	const mac = "a4:83:e7:12:34:56"
	now := nowMS(env)
	env.Store.AppendSamples([]store.SamplePoint{
		{DeviceID: fxDeviceID, Metric: "client.rx_bps", Label: mac, TS: now, Value: 1e6},
		{DeviceID: fxDeviceID, Metric: "client.tx_total", Label: mac, TS: now, Value: 7e8},
	})
	if err := env.Store.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	if err := env.Store.SaveInventory(ctx, fxDeviceID, "clients", []byte(`{"clients":[{"mac":"`+mac+`","hostname":"alice-iphone"}],"total":1}`)); err != nil {
		t.Fatal(err)
	}
	pub.Invalidate()
	for what, rec := range publicResponses(t, env) {
		assertNoneOf(t, what, rec, []string{mac, "alice-iphone", "client.", "1e+06", "1000000"})
	}
}
