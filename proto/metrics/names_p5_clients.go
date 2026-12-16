package metrics

import "strings"

// Per-client traffic of OpenWrt routers (phase 5, item E). The label is the
// client's MAC address in lower case. These are the only metrics in the
// project that identify devices on the user's LAN: the hub never returns
// them through its generic endpoints, only through hub/clients to operators
// and above. They are deliberately not part of All() or Router().
const (
	ClientRxBPS   = "client.rx_bps"   // bytes/second received by the client (download)
	ClientTxBPS   = "client.tx_bps"   // bytes/second sent by the client (upload)
	ClientRxTotal = "client.rx_total" // bytes received in the current nlbwmon accounting period
	ClientTxTotal = "client.tx_total" // bytes sent in the current nlbwmon accounting period

	ClientPrefix        = "client."
	MaxClientsPerDevice = 64 // clients reported per router, by traffic
)

// ClientNames returns the four per-client metric names.
func ClientNames() []string {
	return []string{ClientRxBPS, ClientTxBPS, ClientRxTotal, ClientTxTotal}
}

// IsClient reports whether name is a per-client metric.
func IsClient(name string) bool { return strings.HasPrefix(name, ClientPrefix) }
