//go:build unix

package installtype

import (
	"os"
	"syscall"
)

// trustedMarker reports whether a marker in dir may be believed: no other
// account can have put it there. The directory belongs to root or to the
// owner of the executable, and others may not write to it; the marker
// belongs to root or to the directory's owner.
//
// Decision P3-ac asks for a root-owned directory. DSM installs a package's
// files as the package user, so the spk's directory belongs to that user;
// whoever owns the executable can replace it anyway, so a marker from that
// account grants it nothing. The QPKG and the Proxmox container keep
// everything root's.
func trustedMarker(dir, exe, marker os.FileInfo) bool {
	d, ok1 := dir.Sys().(*syscall.Stat_t)
	e, ok2 := exe.Sys().(*syscall.Stat_t)
	m, ok3 := marker.Sys().(*syscall.Stat_t)
	if !ok1 || !ok2 || !ok3 || dir.Mode().Perm()&0o002 != 0 {
		return false
	}
	return (d.Uid == 0 || d.Uid == e.Uid) && (m.Uid == 0 || m.Uid == d.Uid)
}
