//go:build !nowebui

package webui

import (
	"embed"
	"io/fs"
)

// dist holds the web build, copied here by the build script before the hub
// is compiled. "all:" is needed because Vite emits files whose names start
// with "_" or ".".
//
//go:embed all:dist
var dist embed.FS

func assets() fs.FS {
	sub, err := fs.Sub(dist, "dist")
	if err != nil {
		panic(err) // cannot happen: "dist" is a valid path
	}
	return sub
}
