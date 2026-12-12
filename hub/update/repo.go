package update

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/tsix2019/omniviewplus/internal/ghrelease"
	"github.com/tsix2019/omniviewplus/internal/semver"
)

// AgentFile is one uncompressed agent executable held by the repository.
type AgentFile struct {
	Name    string // ovp-agent_<version>_<os>_<arch>[.exe]
	Version string
	OS      string
	Arch    string // release arch name: amd64, arm64, armv7, 386, riscv64, mipsle, mips
	SHA256  string // lowercase hex
	Size    int64
}

// Temporary names inside the repository. Both start with "." so they can never
// pass ParseAgentFileName and are never indexed.
const (
	fetchDirPrefix = ".fetch-" // per-Fetch download directories in the root
	tmpFilePrefix  = ".tmp-"   // files being written inside a version directory
)

// AgentFileName returns the /dl/ file name of an agent binary.
func AgentFileName(version, goos, arch string) string {
	return ghrelease.AgentFileName(version, goos, arch)
}

// ParseAgentFileName is the whitelist for agent file names: anything it
// rejects is never stored or served. The version must be a semantic version
// without a "v" prefix and the os/arch pair must be a released agent target.
// The rule lives in ghrelease so that the update command applies the same one
// to the agents/ directory of a hub release.
func ParseAgentFileName(name string) (version, goos, arch string, ok bool) {
	return ghrelease.ParseAgentFileName(name)
}

// Repo stores agent binaries under <root>/<version>/<name>, and the signed
// SHA256SUMS of a version, when known, next to them (see SaveSignature). Its
// methods are safe for concurrent use.
type Repo struct {
	root string
	log  *slog.Logger

	place sync.Mutex // serializes the check-and-rename that adds a file

	mu        sync.RWMutex
	files     map[string]AgentFile
	sigWarned map[string]bool // versions whose unusable signature was logged
}

// OpenRepo opens (creating if needed) the repository at root and indexes it.
// It runs at startup, so it also removes temporary files and download
// directories that an interrupted Fetch or Import left behind. A stored file
// that cannot be read is logged and left out of the index rather than failing
// startup.
func OpenRepo(root string) (*Repo, error) {
	if err := os.MkdirAll(root, 0o755); err != nil {
		return nil, err
	}
	r := &Repo{root: root, log: slog.Default(), files: map[string]AgentFile{}, sigWarned: map[string]bool{}}
	versions, err := os.ReadDir(root)
	if err != nil {
		return nil, err
	}
	for _, v := range versions {
		if strings.HasPrefix(v.Name(), fetchDirPrefix) && v.IsDir() {
			os.RemoveAll(filepath.Join(root, v.Name())) // best effort
			continue
		}
		if !v.IsDir() || strings.HasPrefix(v.Name(), ".") {
			continue
		}
		entries, err := os.ReadDir(filepath.Join(root, v.Name()))
		if err != nil {
			return nil, err
		}
		for _, e := range entries {
			if strings.HasPrefix(e.Name(), tmpFilePrefix) && e.Type().IsRegular() {
				os.Remove(filepath.Join(root, v.Name(), e.Name())) // best effort
				continue
			}
			version, goos, arch, ok := ParseAgentFileName(e.Name())
			if !ok || version != v.Name() || !e.Type().IsRegular() {
				continue
			}
			sum, size, err := hashFile(filepath.Join(root, v.Name(), e.Name()))
			if err != nil {
				slog.Warn("update: skipping unreadable agent file", "file", e.Name(), "err", err)
				continue
			}
			r.files[e.Name()] = AgentFile{Name: e.Name(), Version: version, OS: goos, Arch: arch, SHA256: sum, Size: size}
		}
	}
	return r, nil
}

func hashFile(path string) (string, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}

// syncDir flushes directory entries; errors are ignored because not every
// platform or filesystem supports it (Windows does not).
func syncDir(dir string) {
	if runtime.GOOS == "windows" {
		return
	}
	if d, err := os.Open(dir); err == nil {
		d.Sync()
		d.Close()
	}
}

// add copies the regular file srcPath into the repository under the given
// (whitelisted) name and reports whether it was added.
//
// The copy is written to a temporary file in the version directory, made
// executable (0755), synced, renamed into place and the directory synced
// before the index learns about it, so a crash never leaves a partial file
// under a name the index accepts. SHA256 and size are those of the bytes
// written to that file. If the repository already has name (a concurrent
// Fetch or Import won the race), the copy is discarded and the existing entry
// is returned with added == false.
func (r *Repo) add(srcPath, name string) (f AgentFile, added bool, err error) {
	defer func() {
		if err != nil {
			err = fmt.Errorf("update: store %s: %w", name, err)
		}
	}()
	version, goos, arch, ok := ParseAgentFileName(name)
	if !ok {
		return AgentFile{}, false, errors.New("not an agent file name")
	}
	src, err := os.Open(srcPath)
	if err != nil {
		return AgentFile{}, false, err
	}
	defer src.Close()
	if fi, err := src.Stat(); err != nil {
		return AgentFile{}, false, err
	} else if !fi.Mode().IsRegular() {
		return AgentFile{}, false, fmt.Errorf("%s is not a regular file", srcPath)
	}

	dir := filepath.Join(r.root, version)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return AgentFile{}, false, err
	}
	syncDir(r.root) // make a newly created version directory durable
	tmp, err := os.CreateTemp(dir, tmpFilePrefix+"*")
	if err != nil {
		return AgentFile{}, false, err
	}
	h := sha256.New()
	size, err := io.Copy(io.MultiWriter(tmp, h), src)
	if err == nil {
		err = tmp.Chmod(0o755)
	}
	if err == nil {
		err = tmp.Sync()
	}
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		os.Remove(tmp.Name())
		return AgentFile{}, false, err
	}
	f = AgentFile{Name: name, Version: version, OS: goos, Arch: arch, SHA256: hex.EncodeToString(h.Sum(nil)), Size: size}

	r.place.Lock()
	defer r.place.Unlock()
	if have, ok := r.Get(name); ok {
		os.Remove(tmp.Name())
		return have, false, nil
	}
	if err := os.Rename(tmp.Name(), filepath.Join(dir, name)); err != nil {
		os.Remove(tmp.Name())
		return AgentFile{}, false, err
	}
	syncDir(dir)
	r.mu.Lock()
	r.files[name] = f
	r.mu.Unlock()
	return f, true, nil
}

// Import copies every agent binary found directly in srcDir (the agents/
// directory shipped next to ovp-hub) that the repository does not have yet.
// Only regular files with whitelisted names are considered; symbolic links
// and everything else are skipped. It returns how many files were copied.
func (r *Repo) Import(srcDir string) (int, error) {
	return r.ImportUpTo(context.Background(), srcDir, "")
}

// ImportUpTo is Import restricted to agent versions no newer than
// maxVersion. When srcDir also holds the release's SHA256SUMS and
// SHA256SUMS.sig, they are stored (see SaveSignature) for every version of
// srcDir that has no usable stored signature yet, also for agents imported
// earlier; failures there are only logged. The hub passes its own version: when an updated hub fails to
// start and is rolled back, the newer release's agents stay in agents/, and
// the restored hub must not serve them. A maxVersion that is not a semantic
// version ("", "dev") imports everything, like Import. ctx is checked before
// each file is copied; when it is done, ImportUpTo returns what it copied so
// far and ctx.Err().
func (r *Repo) ImportUpTo(ctx context.Context, srcDir, maxVersion string) (int, error) {
	limited := semver.Valid(maxVersion)
	entries, err := os.ReadDir(srcDir)
	if errors.Is(err, os.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	n := 0
	versions := map[string]bool{}
	for _, e := range entries {
		version, _, _, ok := ParseAgentFileName(e.Name())
		if !ok || !e.Type().IsRegular() {
			continue
		}
		if limited && semver.Compare(version, maxVersion) > 0 {
			continue
		}
		if err := ctx.Err(); err != nil {
			return n, err
		}
		versions[version] = true
		if _, have := r.Get(e.Name()); have {
			continue
		}
		_, added, err := r.add(filepath.Join(srcDir, e.Name()), e.Name())
		if err != nil {
			return n, err
		}
		if added {
			n++
		}
	}
	r.importSignature(srcDir, versions)
	return n, nil
}

func (r *Repo) Get(name string) (AgentFile, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	f, ok := r.files[name]
	return f, ok
}

func (r *Repo) Lookup(version, goos, arch string) (AgentFile, bool) {
	return r.Get(AgentFileName(version, goos, arch))
}

// Path returns where f is stored. f must come from this repository.
func (r *Repo) Path(f AgentFile) string {
	return filepath.Join(r.root, f.Version, f.Name)
}

// List returns the files whose version is at least minVersion, ordered by
// ascending semantic version and then name. An empty minVersion means no
// minimum. Versions compare as in semver.Compare, so a pre-release such as
// 1.0.0-rc.1 sorts below 1.0.0 and is excluded by a minimum of 1.0.0.
func (r *Repo) List(minVersion string) []AgentFile {
	r.mu.RLock()
	out := make([]AgentFile, 0, len(r.files))
	for _, f := range r.files {
		if semver.Compare(f.Version, minVersion) >= 0 {
			out = append(out, f)
		}
	}
	r.mu.RUnlock()
	sort.Slice(out, func(i, j int) bool {
		if c := semver.Compare(out[i].Version, out[j].Version); c != 0 {
			return c < 0
		}
		return out[i].Name < out[j].Name
	})
	return out
}

// Newest returns the highest-version file for goos/arch that is at least
// minVersion ("" means no minimum). A release outranks its own pre-releases.
func (r *Repo) Newest(goos, arch, minVersion string) (AgentFile, bool) {
	var best AgentFile
	found := false
	for _, f := range r.List(minVersion) {
		if f.OS == goos && f.Arch == arch {
			best, found = f, true // List is ascending, so the last match wins
		}
	}
	return best, found
}

// Sums renders a sha256sum-compatible listing of List(minVersion).
func (r *Repo) Sums(minVersion string) []byte {
	var buf bytes.Buffer
	for _, f := range r.List(minVersion) {
		fmt.Fprintf(&buf, "%s  %s\n", f.SHA256, f.Name)
	}
	return buf.Bytes()
}

// Fetch downloads the agent archive for goos/arch from rel, verifies it, and
// stores the extracted executable. It is a no-op when the file is present.
//
// The release's signed SHA256SUMS is stored as well (SaveSignature); a failure
// there, for example a release whose list names no uncompressed agent, is
// only logged.
//
// rel must come from the GitHub API (ghrelease.Client.Latest): only the
// versioned asset name built from rel.Version is looked up, which is what
// stops a mirror from replaying an older signed release. Each call downloads
// into its own temporary directory, so concurrent calls are safe; when two
// fetch the same file, one stores it and the other returns that entry.
func (r *Repo) Fetch(ctx context.Context, gh *ghrelease.Client, rel *ghrelease.Release, goos, arch string) (AgentFile, error) {
	if !semver.Valid(rel.Version) || strings.HasPrefix(rel.Version, "v") {
		return AgentFile{}, fmt.Errorf("update: release has an invalid version %q", rel.Version)
	}
	name := AgentFileName(rel.Version, goos, arch)
	if v, o, a, ok := ParseAgentFileName(name); !ok || v != rel.Version || o != goos || a != arch {
		return AgentFile{}, fmt.Errorf("update: no agent build for %s/%s", goos, arch)
	}
	if f, ok := r.Get(name); ok {
		return f, nil
	}
	tmp, err := os.MkdirTemp(r.root, fetchDirPrefix+"*")
	if err != nil {
		return AgentFile{}, fmt.Errorf("update: fetch %s: %w", name, err)
	}
	defer os.RemoveAll(tmp)
	asset := ghrelease.ArchiveName("ovp-agent", rel.Version, goos, arch)
	archive := filepath.Join(tmp, asset)
	if err := gh.Download(ctx, rel, asset, archive); err != nil {
		return AgentFile{}, fmt.Errorf("update: fetch %s: %w", name, err)
	}
	if sums, sig, err := gh.Sums(ctx, rel); err != nil {
		r.log.Warn("update: could not get the signed SHA256SUMS", "version", rel.Version, "error", err)
	} else if err := r.SaveSignature(rel.Version, sums, sig); err != nil {
		r.log.Warn("update: the signed SHA256SUMS was not stored", "version", rel.Version, "error", err)
	}
	xdir := filepath.Join(tmp, "x")
	names, err := ghrelease.Extract(archive, xdir)
	if err != nil {
		return AgentFile{}, fmt.Errorf("update: fetch %s: %w", name, err)
	}
	bin := ghrelease.BinaryName("ovp-agent", goos)
	if !slices.Contains(names, bin) { // other entries (LICENSE, ...) are ignored
		return AgentFile{}, fmt.Errorf("update: fetch %s: %s has no top-level %s", name, asset, bin)
	}
	f, _, err := r.add(filepath.Join(xdir, bin), name) // errors carry "update: store <name>"
	return f, err
}
