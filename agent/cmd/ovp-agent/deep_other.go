//go:build !linux || ovp_lite

package main

import "github.com/tsix2019/omniviewplus/agent/deep"

// Container logs are only available in the full Linux build.
func logBackend(string) deep.LogBackend { return nil }
