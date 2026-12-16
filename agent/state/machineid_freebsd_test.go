//go:build freebsd

package state

import "testing"

func TestMachineIDFreeBSD(t *testing.T) {
	id := machineID()
	if len(id) < 32 {
		t.Fatalf("machineID() = %q; want kern.hostuuid or /etc/hostid", id)
	}
	if !usableID(id) {
		t.Fatalf("machineID() = %q is not usable", id)
	}
	if id != machineID() {
		t.Error("machineID() is not stable")
	}
}
