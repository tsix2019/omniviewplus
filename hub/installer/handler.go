package installer

import (
	"bytes"
	"mime"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/tsix2019/omniviewplus/hub/api"
	"github.com/tsix2019/omniviewplus/hub/update"
	"github.com/tsix2019/omniviewplus/internal/semver"
)

type Options struct {
	Repo      *update.Repo
	PublicURL string // config key public_url; may be empty
	Version   string // meta.Version; agents older than this are not served
}

// Handler serves the public installer routes. They need no credentials (an
// agent being installed has none yet), so nothing user-controlled other than
// a whitelisted address is ever written into a script, and /dl/ only serves
// files the repository indexed.
type Handler struct {
	repo      *update.Repo
	publicURL string
	min       string
}

func New(o Options) *Handler {
	min := o.Version
	if !semver.Valid(min) {
		min = "0.0.0" // development builds serve every bundled agent
	}
	return &Handler{repo: o.Repo, publicURL: strings.TrimRight(o.PublicURL, "/"), min: min}
}

// Register adds "GET /install.sh", "GET /install.ps1" and "GET /dl/{file}" to
// mux. They are public and must be mounted on the hub's root mux, not through
// api.Server.Handle. GET patterns also match HEAD; on a mux without a
// catch-all, other methods get 405.
func (h *Handler) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /install.sh", h.script(installSh))
	mux.HandleFunc("GET /install.ps1", h.script(installPs1))
	mux.HandleFunc("GET /dl/{file}", h.download)
}

// hubURL is the address written into the scripts, computed exactly as for
// the panel's install commands: public_url, else the scheme (TLS, or https
// noted by the root middleware for a trusted proxy) and r.Host. An address
// outside the safe character set becomes "", and the script then requires
// --hub (-Hub).
func (h *Handler) hubURL(r *http.Request) string {
	return api.BaseURL(r, h.publicURL)
}

func (h *Handler) script(tmpl string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Write([]byte(render(tmpl, h.hubURL(r))))
	}
}

// download serves SHA256SUMS or one agent binary. Every failure is a plain
// 404 with no detail.
func (h *Handler) download(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("file")
	if name == "SHA256SUMS" {
		// Hub-generated and unsigned: it only guards against transfer
		// corruption. Installers trust the hub itself (use an https public_url).
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(h.repo.Sums(h.min)))
		return
	}
	version, _, _, ok := update.ParseAgentFileName(name)
	if !ok || semver.Compare(version, h.min) < 0 {
		http.NotFound(w, r)
		return
	}
	file, ok := h.repo.Get(name)
	if !ok {
		http.NotFound(w, r)
		return
	}
	// The path comes from the repository's own index entry, never from the
	// request.
	path := h.repo.Path(file)
	fi, err := os.Lstat(path)
	if err != nil || !fi.Mode().IsRegular() {
		http.NotFound(w, r)
		return
	}
	f, err := os.Open(path)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	// What was opened must still be the file checked above.
	if ofi, err := f.Stat(); err != nil || !ofi.Mode().IsRegular() || !os.SameFile(fi, ofi) {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": file.Name}))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeContent(w, r, "", time.Time{}, f)
}
