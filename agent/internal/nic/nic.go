// Package nic classifies network interface names.
package nic

import "strings"

// Prefixes of interface names that are virtual plumbing rather than links
// worth charting. docker*, veth* and br-* come from spec section 5; the rest
// are the same kind of interface on other stacks.
var virtualPrefixes = []string{
	"docker", "veth", "br-", "virbr", "cni", "flannel", "cali", "kube-ipvs",
	"dummy", "ifb", "gif", "stf", "awdl", "llw", "anpi",
	// FreeBSD: if_bridge, jail epair pairs, bhyve tap devices, vm-bhyve
	// switches, and the pf/ipfw logging and state-sync pseudo-interfaces.
	"bridge", "epair", "tap", "vm-", "pflog", "pfsync", "ipfw",
}

// virtualNames are virtual interfaces matched by their full name.
var virtualNames = map[string]bool{
	"enc0": true, // FreeBSD IPsec enc(4)
}

// Virtual reports whether name is a loopback or virtual interface.
func Virtual(name string) bool {
	n := strings.ToLower(name)
	if n == "lo" || isLoN(n) || virtualNames[n] || strings.Contains(n, "loopback") ||
		strings.Contains(n, "isatap") || strings.Contains(n, "teredo") {
		return true
	}
	for _, p := range virtualPrefixes {
		if strings.HasPrefix(n, p) {
			return true
		}
	}
	return false
}

// isLoN matches lo0, lo1, … (BSD and macOS loopbacks) but not names such as
// "local0" or "lon1".
func isLoN(n string) bool {
	if !strings.HasPrefix(n, "lo") || len(n) == 2 {
		return false
	}
	for _, r := range n[2:] {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}
