package nic

import "testing"

func TestVirtualFreeBSD(t *testing.T) {
	for _, n := range []string{"lo0", "bridge0", "epair0a", "epair3b", "tap0", "vm-public", "pflog0", "pfsync0", "ipfw0", "enc0"} {
		if !virtual("freebsd", n) {
			t.Errorf("virtual(\"freebsd\", %q) = false", n)
		}
	}
	for _, n := range []string{"em0", "igb1", "ix0", "vtnet0", "re0", "ixl2", "lagg0", "vlan10", "wg0", "ovpns1", "encx0"} {
		if virtual("freebsd", n) {
			t.Errorf("virtual(\"freebsd\", %q) = true", n)
		}
	}
}

func TestFreeBSDNamesOnlyOnFreeBSD(t *testing.T) {
	for _, c := range [][2]string{{"linux", "bridge0"}, {"linux", "tap0"}, {"linux", "enc0"}, {"darwin", "bridge100"}, {"windows", "vm-public"}} {
		if virtual(c[0], c[1]) {
			t.Errorf("virtual(%q, %q) = true", c[0], c[1])
		}
	}
}
