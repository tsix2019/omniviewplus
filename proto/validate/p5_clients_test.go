package validate

import (
	"testing"

	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
)

func TestClientsSnapshotIsAccepted(t *testing.T) {
	if !SnapshotKind("clients") {
		t.Fatal(`SnapshotKind("clients") = false`)
	}
	s := &ovpv1.Snapshot{Kind: "clients", Json: []byte(`{"clients":[{"mac":"a4:83:e7:12:34:56","ip":"192.168.1.23","hostname":"alice-iphone"}],"total":1}`)}
	if err := Snapshot(s); err != nil {
		t.Fatalf("Snapshot(clients) = %v", err)
	}
	if err := Snapshot(&ovpv1.Snapshot{Kind: "clients", Json: []byte(`[]`)}); err == nil {
		t.Error("a clients snapshot that is not a JSON object was accepted")
	}
}
