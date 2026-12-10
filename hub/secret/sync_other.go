//go:build !windows

package secret

import "os"

// syncDir fsyncs dir so the new key file is durable. Errors are ignored: some
// filesystems do not support syncing a directory.
func syncDir(dir string) {
	d, err := os.Open(dir)
	if err != nil {
		return
	}
	_ = d.Sync()
	_ = d.Close()
}
