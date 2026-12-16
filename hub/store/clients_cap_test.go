package store

import (
	"context"
	"fmt"
	"testing"
)

// Preflight C1: per-client series have their own per-device cap, so churning
// client MACs (randomised phone addresses, guest Wi-Fi) cannot use up
// maxSeriesPerDevice and silently drop new ordinary series.
func TestClientSeriesHaveTheirOwnCap(t *testing.T) {
	st, _ := openTest(t)
	ctx := context.Background()
	dev := mustDevice(t, st, "router")

	pts := make([]SamplePoint, 0, maxClientSeriesPerDevice+10)
	for i := 0; i < maxClientSeriesPerDevice+10; i++ {
		pts = append(pts, SamplePoint{dev, "client.rx_bps", fmt.Sprintf("02:00:00:00:%02x:%02x", i/256, i%256), t0, 1})
	}
	st.AppendSamples(pts)
	if err := st.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	clientSeries := `SELECT COUNT(*) FROM series WHERE substr(metric, 1, 7) = 'client.'`
	if n := queryInt(t, st, clientSeries); n != maxClientSeriesPerDevice {
		t.Fatalf("client series = %d, want the cap %d", n, maxClientSeriesPerDevice)
	}

	// Ordinary series still get the whole general cap.
	pts = pts[:0]
	for i := 0; i < maxSeriesPerDevice; i++ {
		pts = append(pts, SamplePoint{dev, "disk.usage", fmt.Sprintf("/mnt/%d", i), t0, 1})
	}
	st.AppendSamples(pts)
	if err := st.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	other := `SELECT COUNT(*) FROM series WHERE substr(metric, 1, 7) <> 'client.'`
	if n := queryInt(t, st, other); n != maxSeriesPerDevice {
		t.Fatalf("ordinary series = %d, want %d", n, maxSeriesPerDevice)
	}

	// Both caps hold on later batches, from the cache and after a reload.
	for round := 0; round < 2; round++ {
		st.AppendSamples([]SamplePoint{
			{dev, "cpu.usage", "", t0 + 1000, 1},
			{dev, "client.tx_bps", "02:ff:ff:ff:ff:ff", t0 + 1000, 1},
		})
		if err := st.Flush(ctx); err != nil {
			t.Fatal(err)
		}
		if n := queryInt(t, st, clientSeries); n != maxClientSeriesPerDevice {
			t.Fatalf("round %d: client series = %d, want %d", round, n, maxClientSeriesPerDevice)
		}
		if n := queryInt(t, st, other); n != maxSeriesPerDevice {
			t.Fatalf("round %d: ordinary series = %d, want %d", round, n, maxSeriesPerDevice)
		}
		st.ForgetDevice(dev) // the next round loads the device from the database
	}
}

// A device full of client series still accepts a new ordinary series.
func TestFullClientCapKeepsOrdinarySeries(t *testing.T) {
	st, _ := openTest(t)
	ctx := context.Background()
	dev := mustDevice(t, st, "router")
	pts := make([]SamplePoint, 0, maxClientSeriesPerDevice)
	for i := 0; i < maxClientSeriesPerDevice; i++ {
		pts = append(pts, SamplePoint{dev, "client.rx_total", fmt.Sprintf("02:00:00:00:%02x:%02x", i/256, i%256), t0, 1})
	}
	st.AppendSamples(pts)
	if err := st.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	st.AppendSamples([]SamplePoint{{dev, "cpu.usage", "", t0 + 1000, 42}})
	if err := st.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	if got, ok := st.LatestValue(dev, "cpu.usage", ""); !ok || got.Value != 42 {
		t.Fatalf("cpu.usage after the client cap was reached = %+v, %v", got, ok)
	}
}
