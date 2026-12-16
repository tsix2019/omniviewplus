package metrics

import "testing"

func TestClientNames(t *testing.T) {
	want := []string{"client.rx_bps", "client.tx_bps", "client.rx_total", "client.tx_total"}
	got := ClientNames()
	if len(got) != len(want) {
		t.Fatalf("ClientNames() = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("ClientNames()[%d] = %q, want %q", i, got[i], want[i])
		}
		if !IsClient(got[i]) {
			t.Errorf("IsClient(%q) = false", got[i])
		}
	}
	for _, n := range []string{"cpu.usage", "net.rx_bps", "container.rx_bps", "clients", "client", ""} {
		if IsClient(n) {
			t.Errorf("IsClient(%q) = true", n)
		}
	}
	if MaxClientsPerDevice != 64 {
		t.Errorf("MaxClientsPerDevice = %d, want 64 (phase 5 spec, section 6)", MaxClientsPerDevice)
	}
}
