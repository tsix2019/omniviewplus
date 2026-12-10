//go:build !windows

package main

import "context"

// runAsService is only meaningful on Windows.
func runAsService(func(ctx context.Context) int) (handled bool, code int) { return false, 0 }
