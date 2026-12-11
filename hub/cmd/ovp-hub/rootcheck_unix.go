//go:build !windows

package main

import (
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"syscall"
)

func init() {
	hostRootCheck = func() *rootCheck {
		return &rootCheck{euid: os.Geteuid(), goos: runtime.GOOS, inspect: inspectPath, has: func(name string) bool {
			_, err := exec.LookPath(name)
			return err == nil
		}}
	}
}

func inspectPath(path string) (pathInfo, error) {
	fi, err := os.Stat(path)
	if err != nil {
		return pathInfo{}, err
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return pathInfo{}, fmt.Errorf("%s: no owner information", path)
	}
	return pathInfo{uid: st.Uid, gid: st.Gid, mode: uint32(fi.Mode().Perm())}, nil
}
