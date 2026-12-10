package main

import (
	"fmt"

	"github.com/tsix2019/omniviewplus/proto/meta"
)

func runVersion([]string) int {
	fmt.Fprint(stdout, meta.VersionText("ovp-agent"))
	return 0
}
