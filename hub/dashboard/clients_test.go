package dashboard

import (
	"strings"
	"testing"
)

// Per-client metrics (client.*) identify LAN devices of a router. Viewers
// can create dashboards and shared dashboards are shown to every user, so
// neither a chart nor a stat widget may name one (preflight A12).
func TestWidgetsCannotUseClientMetrics(t *testing.T) {
	label := "a4:83:e7:12:34:56"
	if err := checkSeries("client.rx_bps", &label); err == nil {
		t.Error("checkSeries accepted client.rx_bps; viewers can create dashboards")
	}
	empty := ""
	if err := checkSeries("cpu.usage", &empty); err != nil {
		t.Errorf("cpu.usage rejected: %v", err)
	}

	for name, layout := range map[string]string{
		"chart": widget(`{"id":"a","x":0,"y":0,"w":1,"h":1,"type":"chart","title":"","options":{"devices":[1],"metric":"client.rx_bps","label":"a4:83:e7:12:34:56","range":"24h","stat":"avg"}}`),
		"stat":  widget(`{"id":"a","x":0,"y":0,"w":1,"h":1,"type":"stat","title":"","options":{"device":1,"metric":"client.tx_total","label":""}}`),
	} {
		_, err := Normalize([]byte(layout))
		if err == nil {
			t.Errorf("%s widget on a client metric accepted", name)
			continue
		}
		if !strings.Contains(err.Error(), "client traffic") {
			t.Errorf("%s widget: err = %q, want it to mention client traffic", name, err)
		}
	}
	// Control: the same chart on an ordinary metric is accepted.
	if _, err := Normalize([]byte(widget(`{"id":"a","x":0,"y":0,"w":1,"h":1,"type":"chart","title":"","options":{"devices":[1],"metric":"net.rx_bps","label":"","range":"24h","stat":"avg"}}`))); err != nil {
		t.Errorf("control chart rejected: %v", err)
	}
}
