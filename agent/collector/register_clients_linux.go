//go:build linux && !ovp_no_router

package collector

// Like the router collector, the clients collector is part of the full and
// the low-resource (ovp_lite) build: OpenWrt's MIPS and ARMv7 packages use
// the lite agent. On Linux hosts without nlbw it reports its metrics as
// unsupported; with nlbw it collects only once OVP_CLIENTS is on.
func init() { Register(newClients()) }
