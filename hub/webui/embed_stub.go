//go:build nowebui

package webui

import (
	"embed"
	"io/fs"
)

// With the nowebui tag the panel is replaced by a single static page, which
// every panel route then answers with.
//
//go:embed placeholder
var placeholder embed.FS

func assets() fs.FS {
	sub, err := fs.Sub(placeholder, "placeholder")
	if err != nil {
		panic(err) // cannot happen: "placeholder" is a valid path
	}
	return sub
}
