//go:build windows

package secret

// syncDir is a no-op: directories cannot be fsynced on Windows.
func syncDir(string) {}
