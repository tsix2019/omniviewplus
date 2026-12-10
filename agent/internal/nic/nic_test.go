package nic

import "testing"

func TestVirtual(t *testing.T) {
	virtual := []string{
		"lo", "lo0", "Loopback Pseudo-Interface 1", "docker0", "veth1a2b3c", "br-4f5e6d",
		"virbr0", "cni0", "flannel.1", "cali123", "kube-ipvs0", "dummy0", "ifb0",
		"gif0", "stf0", "awdl0", "llw0", "isatap.lan", "Teredo Tunneling Pseudo-Interface",
		"br-lan", // OpenWrt LAN bridge: excluded by the spec's br-* rule; its member ports are still counted
	}
	for _, n := range virtual {
		if !Virtual(n) {
			t.Errorf("%q should be virtual", n)
		}
	}
	physical := []string{"eth0", "eth0.100", "enp3s0", "wlan0", "en0", "br0", "bond0", "wg0", "tun0", "pppoe-wan", "Ethernet", "Wi-Fi", "lan1", "local0"}
	for _, n := range physical {
		if Virtual(n) {
			t.Errorf("%q should not be virtual", n)
		}
	}
}
