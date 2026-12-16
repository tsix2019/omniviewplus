//go:build freebsd

package main

import "github.com/tsix2019/omniviewplus/agent/internal/rcd"

// Only FreeBSD builds link the rc.d service in (see rcdService), together
// with FreeBSD's shared directories, which checkPaths refuses as the state
// directory.
func init() {
	rcdService = rcd.Service{}
	for _, d := range rcd.SharedDirs {
		sharedDirs[d] = true
	}
}
