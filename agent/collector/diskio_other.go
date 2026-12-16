//go:build !freebsd && !ovp_no_diskio

package collector

// platformWholeDisk returns nil: only FreeBSD needs a driver-name filter.
func platformWholeDisk() func(string) bool { return nil }
