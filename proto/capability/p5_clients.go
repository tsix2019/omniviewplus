package capability

// Per-client traffic snapshot of OpenWrt routers (phase 5, item E).
const (
	KindClients     = "clients"
	SnapshotClients = "snapshot.clients"
)

func init() { Kinds = append(Kinds, KindClients) }
