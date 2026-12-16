package nic

import "testing"

func TestVirtualFreeBSD(t *testing.T) {
	for _, n := range []string{"lo0", "bridge0", "epair0a", "epair3b", "tap0", "vm-public", "pflog0", "pfsync0", "ipfw0", "enc0"} {
		if !Virtual(n) {
			t.Errorf("Virtual(%q) = false", n)
		}
	}
	for _, n := range []string{"em0", "igb1", "ix0", "vtnet0", "re0", "ixl2", "lagg0", "vlan10", "wg0", "ovpns1", "encx0"} {
		if Virtual(n) {
			t.Errorf("Virtual(%q) = true", n)
		}
	}
}
