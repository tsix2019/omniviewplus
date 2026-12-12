// Package capability lists the capability strings an agent may declare in
// Hello.capabilities. The hub only sends a probe kind or a log request to
// agents that declared the matching capability.
package capability

const (
	ProbeICMP      = "probe.icmp"
	ProbeDNS       = "probe.dns"
	ProbeTLS       = "probe.tls"
	ProbeContainer = "probe.container"
	ProbeMultistep = "probe.multistep"
	ProbeHTTPJSON  = "probe.http_json"

	SnapshotContainers = "snapshot.containers"
	SnapshotSmart      = "snapshot.smart"
	SnapshotPools      = "snapshot.pools"
	SnapshotServices   = "snapshot.services"

	LogsContainer = "logs.container"

	// UpgradeSigned: the agent has a real release key and accepts a pushed
	// Upgrade only with a valid signed SHA256SUMS (Upgrade.sums, sums_sig).
	UpgradeSigned = "upgrade.signed"
)

// Snapshot kinds carried by ovpv1.Snapshot.kind.
const (
	KindContainers = "containers"
	KindSmart      = "smart"
	KindPools      = "pools"
	KindServices   = "services"
)

// Kinds lists every snapshot kind.
var Kinds = []string{KindContainers, KindSmart, KindPools, KindServices}

// ForSnapshot returns the capability string for a snapshot kind.
func ForSnapshot(kind string) string { return "snapshot." + kind }

// Has reports whether list contains c.
func Has(list []string, c string) bool {
	for _, v := range list {
		if v == c {
			return true
		}
	}
	return false
}
