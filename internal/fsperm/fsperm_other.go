//go:build !windows

// Package fsperm restricts directory access on Windows, where POSIX modes
// have no effect.
package fsperm

// RestrictDir is a no-op: POSIX modes (0700 dir, 0600 file) already apply.
func RestrictDir(path, sddl string) error { return nil }
