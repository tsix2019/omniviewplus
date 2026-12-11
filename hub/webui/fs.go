package webui

import "io/fs"

// FS returns the embedded web build (the placeholder page with the nowebui
// tag), rooted at the directory that holds index.html. The status-page shell
// reads index.html from it.
func FS() fs.FS { return assets() }
