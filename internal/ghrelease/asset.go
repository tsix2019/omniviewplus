package ghrelease

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/tsix2019/omniviewplus/internal/semver"
)

// ArchName maps a GOARCH value to the <arch> used in release file names.
// Only ARMv7 builds exist, so "arm" always means "armv7".
func ArchName(goarch string) string {
	if goarch == "arm" {
		return "armv7"
	}
	return goarch
}

// BinaryName returns the executable name for goos.
func BinaryName(binary, goos string) string {
	if goos == "windows" {
		return binary + ".exe"
	}
	return binary
}

// ArchiveName returns the release archive name, e.g.
// ovp-agent_0.2.0_linux_armv7.tar.gz or ovp-hub_0.2.0_windows_amd64.zip.
func ArchiveName(binary, version, goos, arch string) string {
	ext := ".tar.gz"
	if goos == "windows" {
		ext = ".zip"
	}
	return binary + "_" + version + "_" + goos + "_" + arch + ext
}

// AgentFileName returns the uncompressed agent file name for a version
// (without a "v" prefix), OS and release arch name (see ArchName), e.g.
// ovp-agent_0.2.0_linux_armv7 or ovp-agent_0.2.0_windows_amd64.exe. It is
// the inverse of ParseAgentFileName for released targets.
func AgentFileName(version, goos, arch string) string {
	return BinaryName("ovp-agent_"+version+"_"+goos+"_"+arch, goos)
}

var agentFileRe = regexp.MustCompile(`^ovp-agent_([0-9A-Za-z.+-]+)_(linux|windows|darwin|freebsd)_(amd64|arm64|armv7|386|riscv64|mipsle|mips)(\.exe)?$`)

// agentTargets are the os/arch pairs the release builds the agent for.
var agentTargets = map[string]bool{
	"linux/amd64": true, "linux/arm64": true, "linux/armv7": true, "linux/386": true,
	"linux/riscv64": true, "linux/mipsle": true, "linux/mips": true,
	"windows/amd64": true, "windows/arm64": true,
	"darwin/amd64": true, "darwin/arm64": true,
	"freebsd/amd64": true, // its own build id, agent-freebsd (.goreleaser.yaml)
}

// IsAgentTarget reports whether the release builds the agent for goos and
// the release arch name arch (see ArchName).
func IsAgentTarget(goos, arch string) bool {
	return agentTargets[goos+"/"+arch] // keys hold exactly one "/", so no other split can match
}

// ParseAgentFileName is the whitelist for uncompressed agent file names,
// ovp-agent_<version>_<os>_<arch>[.exe], as stored by the hub and bundled in
// the agents/ directory of a hub release. The version must be a semantic
// version without a "v" prefix, the os/arch pair a released agent target, and
// the ".exe" suffix present exactly for Windows. Accepted names also pass the
// SHA256SUMS name rule.
func ParseAgentFileName(name string) (version, goos, arch string, ok bool) {
	m := agentFileRe.FindStringSubmatch(name)
	if m == nil || !validName(name) || !semver.Valid(m[1]) || strings.HasPrefix(m[1], "v") ||
		!IsAgentTarget(m[2], m[3]) || (m[2] == "windows") != (m[4] == ".exe") {
		return "", "", "", false
	}
	return m[1], m[2], m[3], true
}

// Bounds for Extract, counted while streaming rather than taken from entry
// headers. Variables only so tests can lower them.
var (
	maxExtractTotal   int64 = 1 << 30   // uncompressed bytes in all files
	maxExtractFile    int64 = 512 << 20 // uncompressed bytes in one file
	maxExtractEntries       = 1000      // entries of any type
)

// Extract unpacks the regular files of a .tar.gz or .zip archive into dstDir
// and returns their slash-separated relative paths.
//
// Archives are treated as untrusted even though downloads are verified:
//   - Only regular files and directories are extracted. Any other entry
//     (symbolic or hard link, device, FIFO, ...) fails the whole call; links
//     are never created. tar PAX global headers carry no file and are skipped.
//   - Entry names must be relative, slash-separated paths without "..",
//     backslashes, NUL or colons (drive letters, volumes, NTFS streams).
//   - Files are created exclusively, so duplicate entries and files that
//     already exist in dstDir are errors. Parent directories must be real
//     directories; existing symlinks are not followed.
//   - Files get mode 0755 if the entry has any execute bit and 0644
//     otherwise, directories 0755; setuid, setgid and sticky bits are never
//     applied.
//   - At most 1000 entries, 512 MiB per file and 1 GiB in total.
//
// On error, everything this call created is removed again, including dstDir
// if the call created it. Callers should still extract into a private
// temporary directory.
//
// Extract links both formats into the binary. A program that only ever
// unpacks its own OS's release (ArchiveName: .zip on Windows, .tar.gz
// elsewhere) should call ExtractZip or ExtractTarGz instead, so that the
// other format's code is left out; the hub, which fetches agents for every
// OS, needs Extract.
func Extract(archive, dstDir string) ([]string, error) {
	switch {
	case strings.HasSuffix(archive, ".tar.gz"):
		return extract(archive, dstDir, (*extractor).tarGz)
	case strings.HasSuffix(archive, ".zip"):
		return extract(archive, dstDir, (*extractor).zip)
	}
	return nil, unsupportedFormat(archive)
}

// ExtractTarGz is Extract for .tar.gz archives only; other names are refused.
func ExtractTarGz(archive, dstDir string) ([]string, error) {
	if !strings.HasSuffix(archive, ".tar.gz") {
		return nil, unsupportedFormat(archive)
	}
	return extract(archive, dstDir, (*extractor).tarGz)
}

// ExtractZip is Extract for .zip archives only; other names are refused.
func ExtractZip(archive, dstDir string) ([]string, error) {
	if !strings.HasSuffix(archive, ".zip") {
		return nil, unsupportedFormat(archive)
	}
	return extract(archive, dstDir, (*extractor).zip)
}

func unsupportedFormat(archive string) error {
	return fmt.Errorf("ghrelease: unsupported archive format: %s", filepath.Base(archive))
}

// extract runs one format's reader with the rules documented on Extract.
func extract(archive, dstDir string, read func(*extractor, string) error) ([]string, error) {

	_, statErr := os.Lstat(dstDir)
	createdDst := errors.Is(statErr, fs.ErrNotExist)
	if err := os.MkdirAll(dstDir, 0o755); err != nil {
		return nil, fmt.Errorf("ghrelease: create %s: %w", dstDir, err)
	}
	root, err := os.OpenRoot(dstDir)
	if err != nil {
		if createdDst {
			os.Remove(dstDir)
		}
		return nil, fmt.Errorf("ghrelease: open %s: %w", dstDir, err)
	}
	x := &extractor{dst: dstDir, root: root, seen: make(map[string]bool)}
	err = read(x, archive)
	if err != nil {
		x.cleanup()
	}
	root.Close()
	if err != nil {
		if createdDst {
			os.Remove(dstDir) // only succeeds if empty, i.e. nothing else wrote there
		}
		return nil, err
	}
	return x.names, nil
}

type extractor struct {
	dst     string
	root    *os.Root
	names   []string        // extracted files, slash-separated
	seen    map[string]bool // cleaned names of all entries so far
	created []string        // files and directories this call created, in order
	entries int
	total   int64
}

// cleanup removes what this call created, deepest first.
func (x *extractor) cleanup() {
	for i := len(x.created) - 1; i >= 0; i-- {
		x.root.Remove(filepath.FromSlash(x.created[i]))
	}
}

func (x *extractor) tarGz(archive string) error {
	f, err := os.Open(archive)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return fmt.Errorf("ghrelease: %s: %w", filepath.Base(archive), err)
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return fmt.Errorf("ghrelease: %s: %w", filepath.Base(archive), err)
		}
		if err := x.count(); err != nil {
			return err
		}
		switch hdr.Typeflag {
		case tar.TypeReg:
			err = x.file(hdr.Name, hdr.Mode&0o111 != 0, tr)
		case tar.TypeDir:
			err = x.dir(hdr.Name)
		case tar.TypeXGlobalHeader:
			// PAX metadata for the whole archive; not a file.
		default:
			err = fmt.Errorf("ghrelease: archive entry %q has unsupported type %q", hdr.Name, hdr.Typeflag)
		}
		if err != nil {
			return err
		}
	}
}

func (x *extractor) zip(archive string) error {
	zr, err := zip.OpenReader(archive)
	if err != nil {
		if zr != nil {
			zr.Close()
		}
		return fmt.Errorf("ghrelease: %s: %w", filepath.Base(archive), err)
	}
	defer zr.Close()
	for _, zf := range zr.File {
		if err := x.count(); err != nil {
			return err
		}
		mode := zf.Mode()
		switch {
		case mode.IsDir():
			err = x.dir(zf.Name)
		case mode.IsRegular():
			var rc io.ReadCloser
			if rc, err = zf.Open(); err == nil {
				err = x.file(zf.Name, mode&0o111 != 0, rc)
				rc.Close()
			}
		default:
			err = fmt.Errorf("ghrelease: archive entry %q has unsupported mode %v", zf.Name, mode)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func (x *extractor) count() error {
	x.entries++
	if x.entries > maxExtractEntries {
		return fmt.Errorf("ghrelease: archive has more than %d entries", maxExtractEntries)
	}
	return nil
}

// entryPath validates an entry name and returns it cleaned. It returns "."
// for the destination directory itself.
func (x *extractor) entryPath(name string) (string, error) {
	bad := func() (string, error) {
		return "", fmt.Errorf("ghrelease: archive entry %q has an unsafe path", name)
	}
	if name == "" || strings.HasPrefix(name, "/") || strings.ContainsAny(name, "\\\x00:") {
		return bad()
	}
	for _, seg := range strings.Split(name, "/") {
		if seg == ".." {
			return bad()
		}
	}
	clean := path.Clean(name)
	if clean == "." {
		return clean, nil
	}
	local := filepath.FromSlash(clean)
	if !filepath.IsLocal(local) {
		return bad()
	}
	rel, err := filepath.Rel(x.dst, filepath.Join(x.dst, local))
	if err != nil || filepath.IsAbs(rel) || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return bad()
	}
	return clean, nil
}

// claim validates name and records it, rejecting duplicates.
func (x *extractor) claim(name string) (string, error) {
	clean, err := x.entryPath(name)
	if err != nil || clean == "." {
		return clean, err
	}
	if x.seen[clean] {
		return "", fmt.Errorf("ghrelease: duplicate archive entry %q", name)
	}
	x.seen[clean] = true
	return clean, nil
}

func (x *extractor) dir(name string) error {
	clean, err := x.claim(name)
	if err != nil || clean == "." {
		return err
	}
	return x.mkdirs(clean)
}

// mkdirs creates clean and its parents below the root. Existing components
// must be directories, not symlinks or files.
func (x *extractor) mkdirs(clean string) error {
	var p string
	for _, seg := range strings.Split(clean, "/") {
		p = path.Join(p, seg)
		local := filepath.FromSlash(p)
		err := x.root.Mkdir(local, 0o755)
		if err == nil {
			x.created = append(x.created, p)
			continue
		}
		if !errors.Is(err, fs.ErrExist) {
			return fmt.Errorf("ghrelease: create directory %q: %w", p, err)
		}
		fi, err := x.root.Lstat(local)
		if err != nil {
			return fmt.Errorf("ghrelease: create directory %q: %w", p, err)
		}
		if !fi.IsDir() {
			return fmt.Errorf("ghrelease: %q exists and is not a directory", p)
		}
	}
	return nil
}

func (x *extractor) file(name string, exec bool, r io.Reader) error {
	clean, err := x.claim(name)
	if err != nil {
		return err
	}
	if clean == "." {
		return fmt.Errorf("ghrelease: archive entry %q has an unsafe path", name)
	}
	if dir := path.Dir(clean); dir != "." {
		if err := x.mkdirs(dir); err != nil {
			return err
		}
	}
	perm := fs.FileMode(0o644)
	if exec {
		perm = 0o755
	}
	f, err := x.root.OpenFile(filepath.FromSlash(clean), os.O_CREATE|os.O_EXCL|os.O_WRONLY, perm)
	if err != nil {
		return fmt.Errorf("ghrelease: create %q: %w", clean, err)
	}
	x.created = append(x.created, clean)

	limit := min(maxExtractFile, maxExtractTotal-x.total)
	n, copyErr := io.Copy(f, io.LimitReader(r, limit+1))
	x.total += n
	if err := errors.Join(copyErr, f.Close()); err != nil {
		return fmt.Errorf("ghrelease: extract %q: %w", clean, err)
	}
	if n > limit {
		if n > maxExtractFile {
			return fmt.Errorf("ghrelease: archive entry %q is larger than %d bytes", name, maxExtractFile)
		}
		return fmt.Errorf("ghrelease: archive is larger than %d bytes uncompressed", maxExtractTotal)
	}
	x.names = append(x.names, clean)
	return nil
}
