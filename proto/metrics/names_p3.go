package metrics

// Router metrics (phase 3 spec 2.3), reported by the agent's router collector
// on OpenWrt. The label of each metric is noted on the right.
const (
	WANUp          = "wan.up"           // logical interface, e.g. "wan"; 1 up, 0 down
	WANLatencyMS   = "wan.latency_ms"   // "<interface>:<target>"; average round trip in ms
	WANLossPct     = "wan.loss_pct"     // "<interface>:<target>"; percent of echo requests lost
	WANMwan3Online = "wan.mwan3_online" // logical interface; 1 when mwan3 reports it online
	ConntrackCount = "conntrack.count"  // no label
	ConntrackMax   = "conntrack.max"    // no label
	WiFiClients    = "wifi.clients"     // "<radio>:<ssid>"; associated stations
	DHCPLeases     = "dhcp.leases"      // no label; lines in /tmp/dhcp.leases
)

// Router returns the router metric names in a fixed order.
func Router() []string {
	return []string{
		WANUp, WANLatencyMS, WANLossPct, WANMwan3Online,
		ConntrackCount, ConntrackMax, WiFiClients, DHCPLeases,
	}
}
