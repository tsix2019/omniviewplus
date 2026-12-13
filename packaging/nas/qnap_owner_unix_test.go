//go:build unix

package nas

import (
	"os"
	"syscall"
)

// qnapOwner returns the owner of path itself (a symbolic link is not
// followed).
func qnapOwner(path string) (uid, gid int, ok bool) {
	st, err := os.Lstat(path)
	if err != nil {
		return 0, 0, false
	}
	s, ok := st.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, 0, false
	}
	return int(s.Uid), int(s.Gid), true
}
