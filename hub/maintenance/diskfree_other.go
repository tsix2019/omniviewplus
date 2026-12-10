//go:build !linux && !darwin && !freebsd && !windows

package maintenance

import "math"

// DiskFree is not implemented on this platform; reporting unlimited space
// leaves the disk guard inactive.
func DiskFree(dir string) (uint64, error) { return math.MaxUint64, nil }
