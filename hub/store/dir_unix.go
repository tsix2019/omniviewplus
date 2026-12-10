//go:build unix

package store

import (
	"os"
	"syscall"
)

// tightenDir sets dir to 0700, including a directory that already existed
// with a looser mode. A directory owned by another user is left alone: we
// could not chmod it anyway, and its owner chose its mode.
func tightenDir(dir string) error {
	fi, err := os.Stat(dir)
	if err != nil {
		return err
	}
	if st, ok := fi.Sys().(*syscall.Stat_t); ok && int(st.Uid) != os.Getuid() {
		return nil
	}
	if fi.Mode().Perm() == 0o700 {
		return nil
	}
	return os.Chmod(dir, 0o700)
}
