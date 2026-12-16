//go:build freebsd

package main

import "github.com/tsix2019/omniviewplus/agent/internal/rcd"

// Only FreeBSD builds link the rc.d service in (see rcdService).
func init() { rcdService = rcd.Service{} }
