//go:build !unix

package installtype

import "os"

// trustedMarker: no platform package installs the marker outside Unix.
func trustedMarker(dir, exe, marker os.FileInfo) bool { return false }
