// Package collector gathers numeric host metrics.
//
// Build-tag convention: every collector lives in its own file guarded by
// "//go:build !ovp_no_<name>" and registers itself in init(). A low-resource
// build drops collectors with, for example, -tags "ovp_no_diskio". Heavy
// collectors added in later phases (GPU, containers, SMART) follow the same
// pattern and are additionally excluded by the ovp_lowres tag.
package collector
