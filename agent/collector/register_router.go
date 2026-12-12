//go:build linux && !ovp_no_router

package collector

// The router collector is part of the full and the low-resource (ovp_lite)
// build: it is meant for OpenWrt routers. On other Linux systems it finds no
// /bin/ubus and reports its metrics as unsupported.
func init() { Register(newRouter()) }
