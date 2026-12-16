package capability

import "testing"

func TestClientsKind(t *testing.T) {
	if KindClients != "clients" || SnapshotClients != "snapshot.clients" {
		t.Fatalf("constants = %q, %q", KindClients, SnapshotClients)
	}
	if ForSnapshot(KindClients) != SnapshotClients {
		t.Errorf("ForSnapshot(%q) = %q", KindClients, ForSnapshot(KindClients))
	}
	n := 0
	for _, k := range Kinds {
		if k == KindClients {
			n++
		}
	}
	if n != 1 {
		t.Errorf("Kinds = %v; want exactly one %q", Kinds, KindClients)
	}
}
