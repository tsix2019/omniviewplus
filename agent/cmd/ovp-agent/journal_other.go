//go:build !linux || ovp_lite

package main

import "github.com/tsix2019/omniviewplus/agent/deep"

// System logs are only available in the full Linux build.
func journalBackend() deep.JournalBackend { return nil }
