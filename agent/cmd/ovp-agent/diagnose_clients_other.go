//go:build !linux || ovp_no_router

package main

// Without the clients collector (Linux only, and left out with -tags
// ovp_no_router) no client.* sample and no clients snapshot exists, so
// these binaries carry no code to hide them (windows/amd64 size limit).
func hiddenSample(string) bool { return false }

func clientsSummary([]byte) string { return "not shown" }
