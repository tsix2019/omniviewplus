// Package webui serves the embedded web panel.
//
// A normal build embeds hub/webui/dist, which the build script fills with the
// output of the web project (web/dist); the directory is not in the
// repository. A build with the "nowebui" tag embeds hub/webui/placeholder
// instead, so backend development and tests need no Node toolchain.
package webui

import (
	"io/fs"
	"mime"
	"net/http"
	"path"
	"strings"
)

// reserved are path prefixes that belong to other handlers. If one of them
// is not mounted, the answer must be a 404, never the panel's HTML.
var reserved = []string{"api/", "ws/", "dl/"}

func init() {
	// Pin the types: Go has no entry for .webmanifest, and on Windows the
	// registry can override .js and .css.
	for ext, typ := range map[string]string{
		".webmanifest": "application/manifest+json",
		".js":          "text/javascript; charset=utf-8",
		".mjs":         "text/javascript; charset=utf-8",
		".css":         "text/css; charset=utf-8",
		".svg":         "image/svg+xml",
		".json":        "application/json",
	} {
		_ = mime.AddExtensionType(ext, typ)
	}
}

// Handler serves the panel: real files as they are, any other path as
// index.html so that client-side routes such as /devices/12 survive a reload.
func Handler() http.Handler { return newHandler(assets()) }

func newHandler(fsys fs.FS) http.Handler {
	// A missing index.html is handled below (index == nil), so the error is ignored.
	index, _ := fs.ReadFile(fsys, "index.html")
	files := http.FileServerFS(fsys)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		p := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
		for _, prefix := range reserved {
			if strings.HasPrefix(strings.ToLower(p)+"/", prefix) {
				http.NotFound(w, r)
				return
			}
		}
		if p != "" && p != "index.html" {
			if fi, err := fs.Stat(fsys, p); err == nil && !fi.IsDir() {
				if strings.HasPrefix(p, "assets/") {
					// Vite puts a content hash in these names.
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
				} else {
					w.Header().Set("Cache-Control", "no-cache")
				}
				files.ServeHTTP(w, r)
				return
			}
		}
		// A missing file with an extension is a real 404 (a script must never
		// receive HTML); anything else is a route of the single-page app.
		if ext := path.Ext(p); ext != "" && ext != ".html" {
			http.NotFound(w, r)
			return
		}
		if index == nil {
			http.Error(w, "the web panel is missing from this build", http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		w.WriteHeader(http.StatusOK)
		if r.Method == http.MethodGet {
			w.Write(index)
		}
	})
}
