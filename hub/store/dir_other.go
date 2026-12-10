//go:build !unix

package store

// tightenDir is a no-op: on Windows the directory is protected by the DACL
// that protect applies.
func tightenDir(string) error { return nil }
