//go:build !windows

package state

import "os"

// restrictDir is a no-op: POSIX modes (0700 dir, 0600 file) already apply.
func restrictDir(string) error { return nil }

// syncDir fsyncs the directory so the rename is durable. Errors are ignored:
// some platforms and filesystems do not support syncing a directory.
func syncDir(dir string) {
	d, err := os.Open(dir)
	if err != nil {
		return
	}
	_ = d.Sync()
	_ = d.Close()
}
