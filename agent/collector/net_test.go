//go:build !ovp_no_net

package collector

import (
	"context"
	"testing"
	"time"

	gnet "github.com/shirou/gopsutil/v4/net"
)

func testNet(cur *[]gnet.IOCountersStat) *netCollector {
	return &netCollector{
		counters: func(context.Context) ([]gnet.IOCountersStat, error) { return *cur, nil },
		prev:     map[string]*nicState{},
	}
}

func TestNetRatesTotalsAndExclusions(t *testing.T) {
	cur := []gnet.IOCountersStat{
		{Name: "eth0", BytesRecv: 1000, BytesSent: 2000},
		{Name: "wlan0", BytesRecv: 100, BytesSent: 0},
		{Name: "lo", BytesRecv: 9999, BytesSent: 9999},
		{Name: "docker0", BytesRecv: 9999, BytesSent: 9999},
		{Name: "veth12ab", BytesRecv: 9999, BytesSent: 9999},
		{Name: "br-0f0f", BytesRecv: 9999, BytesSent: 9999},
	}
	c := testNet(&cur)
	ctx := context.Background()

	first, err := c.Collect(ctx, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := find(first, nameNetRx, "eth0"); ok {
		t.Error("the first collection must not report rates")
	}
	if _, ok := find(first, nameNetRx, ""); ok {
		t.Error("the first collection must not report an aggregate rate")
	}
	if v := mustFind(t, first, nameNetRxTotal, "eth0"); v != 0 {
		t.Errorf("first rx_total = %v, want 0 (counted from agent start)", v)
	}
	for _, s := range first {
		if s.Label == "lo" || s.Label == "docker0" || s.Label == "veth12ab" || s.Label == "br-0f0f" {
			t.Fatalf("excluded interface reported: %v", s)
		}
	}

	cur = []gnet.IOCountersStat{
		{Name: "eth0", BytesRecv: 1500, BytesSent: 2100},
		{Name: "wlan0", BytesRecv: 300, BytesSent: 100},
		{Name: "lo", BytesRecv: 99999, BytesSent: 99999},
	}
	out, _ := c.Collect(ctx, 10*time.Second, nil)
	want := map[[2]string]float64{
		{nameNetRx, "eth0"}: 50, {nameNetTx, "eth0"}: 10,
		{nameNetRx, "wlan0"}: 20, {nameNetTx, "wlan0"}: 10,
		{nameNetRx, ""}: 70, {nameNetTx, ""}: 20,
		{nameNetRxTotal, "eth0"}: 500, {nameNetTxTotal, "eth0"}: 100,
		{nameNetRxTotal, ""}: 700, {nameNetTxTotal, ""}: 200,
	}
	for k, v := range want {
		if got := mustFind(t, out, k[0], k[1]); got != v {
			t.Errorf("%s{%s} = %v, want %v", k[0], k[1], got, v)
		}
	}
}

func TestNetCounterResetAndVanishedNIC(t *testing.T) {
	cur := []gnet.IOCountersStat{
		{Name: "eth0", BytesRecv: 1000, BytesSent: 1000},
		{Name: "wlan0", BytesRecv: 100, BytesSent: 100},
	}
	c := testNet(&cur)
	ctx := context.Background()
	c.Collect(ctx, 0, nil)
	cur = []gnet.IOCountersStat{
		{Name: "eth0", BytesRecv: 1400, BytesSent: 1400},
		{Name: "wlan0", BytesRecv: 300, BytesSent: 300},
	}
	c.Collect(ctx, 10*time.Second, nil)

	// eth0 counters reset; wlan0 disappears.
	cur = []gnet.IOCountersStat{{Name: "eth0", BytesRecv: 10, BytesSent: 10}}
	out, _ := c.Collect(ctx, 10*time.Second, nil)
	if _, ok := find(out, nameNetRx, "eth0"); ok {
		t.Error("a reset counter must not produce a rate")
	}
	if v := mustFind(t, out, nameNetRxTotal, "eth0"); v != 400 {
		t.Errorf("eth0 rx_total = %v, want it to stay at 400 across a reset", v)
	}
	if v := mustFind(t, out, nameNetRxTotal, ""); v != 600 {
		t.Errorf("aggregate rx_total = %v, want 600 (400 eth0 + 200 from the vanished wlan0)", v)
	}
	if _, ok := find(out, nameNetRxTotal, "wlan0"); ok {
		t.Error("a vanished interface must not be reported")
	}
}

func TestNetIsRegistered(t *testing.T) {
	if got := names(Enabled("net")); got != "net" {
		t.Errorf("Enabled(net) = %q", got)
	}
}
