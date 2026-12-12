package update

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/tsix2019/omniviewplus/internal/ghrelease"
	"github.com/tsix2019/omniviewplus/internal/semver"
	"github.com/tsix2019/omniviewplus/proto/validate"
)

// File names of a release's signed checksum list inside a version directory
// (<root>/<version>/) and in the bundled agents/ directory. Neither passes
// ParseAgentFileName, so they are never indexed or served under /dl/.
const (
	sumsName = "SHA256SUMS"
	sigName  = "SHA256SUMS.sig"
)

// signatureRetryAfter is how long Upgrade waits before it asks GitHub again
// for the signed list of a version after a failed attempt. The releases API
// allows 60 unauthenticated requests per hour.
const signatureRetryAfter = 10 * time.Minute

// SaveSignature stores the signed SHA256SUMS of release version, and its
// SHA256SUMS.sig, as <root>/<version>/SHA256SUMS and SHA256SUMS.sig (mode
// 0644).
//
// It refuses lists an Upgrade could not carry (validate.MaxUpgradeSums and
// MaxUpgradeSig), lists whose signature does not verify with the embedded
// release key (always, while the key is the placeholder), and lists that name
// no uncompressed agent of version: an agent looks up exactly that name, and
// lists of releases before p2-07 only name archives. Each file is written to
// a temporary name, synced and renamed while r.place is held, which readers
// take as well, so they see either the old or the new pair; Signature
// verifies the pair again on every read.
func (r *Repo) SaveSignature(version string, sums, sig []byte) error {
	if !semver.Valid(version) || strings.HasPrefix(version, "v") || strings.HasPrefix(version, "V") {
		return fmt.Errorf("update: invalid version %q", version)
	}
	if len(sums) > validate.MaxUpgradeSums || len(sig) > validate.MaxUpgradeSig {
		return fmt.Errorf("update: SHA256SUMS of %s is larger than an upgrade can carry", version)
	}
	if err := ghrelease.VerifySums(sums, sig); err != nil {
		return fmt.Errorf("update: SHA256SUMS of %s: %w", version, err)
	}
	if !listsAgentOf(sums, version) {
		return fmt.Errorf("update: SHA256SUMS of %s lists no uncompressed agent of that version", version)
	}

	dir := filepath.Join(r.root, version)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("update: store SHA256SUMS of %s: %w", version, err)
	}
	syncDir(r.root)
	r.place.Lock()
	defer r.place.Unlock()
	for _, f := range []struct {
		name string
		data []byte
	}{{sumsName, sums}, {sigName, sig}} {
		if err := writeFileAtomic(dir, f.name, f.data); err != nil {
			return fmt.Errorf("update: store %s of %s: %w", f.name, version, err)
		}
	}
	syncDir(dir)
	r.mu.Lock()
	delete(r.sigWarned, version)
	r.mu.Unlock()
	return nil
}

// listsAgentOf reports whether sums names an uncompressed agent of version.
func listsAgentOf(sums []byte, version string) bool {
	for name := range ghrelease.ParseSums(sums) {
		if v, _, _, ok := ParseAgentFileName(name); ok && v == version {
			return true
		}
	}
	return false
}

// writeFileAtomic writes data to dir/name through a synced temporary file
// that is renamed into place.
func writeFileAtomic(dir, name string, data []byte) error {
	tmp, err := os.CreateTemp(dir, tmpFilePrefix+"*")
	if err != nil {
		return err
	}
	_, err = tmp.Write(data)
	if err == nil {
		err = tmp.Chmod(0o644)
	}
	if err == nil {
		err = tmp.Sync()
	}
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		err = os.Rename(tmp.Name(), filepath.Join(dir, name))
	}
	if err != nil {
		os.Remove(tmp.Name())
	}
	return err
}

// Signature returns the stored SHA256SUMS and SHA256SUMS.sig of version after
// verifying them again. ok is false when either file is missing or unreadable,
// too large, or fails verification; the first such failure per version is
// logged as a warning. A build without a release key never has a usable
// signature and logs nothing.
func (r *Repo) Signature(version string) (sums, sig []byte, ok bool) {
	if !ghrelease.HasKey() {
		return nil, nil, false
	}
	sums, sig, err := r.signature(version)
	if err == nil {
		return sums, sig, true
	}
	r.mu.Lock()
	warned := r.sigWarned[version]
	r.sigWarned[version] = true
	r.mu.Unlock()
	if !warned {
		attrs := []any{"version", version, "error", err}
		if errors.Is(err, fs.ErrPermission) {
			attrs = append(attrs, "hint", "the files must be readable by the hub's user (owner ovp-hub, mode 0644)")
		}
		r.log.Warn("update: no usable signed SHA256SUMS for agent version", attrs...)
	}
	return nil, nil, false
}

// signature reads and verifies the stored pair of version. It holds r.place,
// like SaveSignature while it writes, so a read never pairs the SHA256SUMS of
// one save with the .sig of another, and on Windows a save never finds a file
// held open by a reader (rename would fail).
func (r *Repo) signature(version string) (sums, sig []byte, err error) {
	if !semver.Valid(version) || strings.HasPrefix(version, "v") || strings.HasPrefix(version, "V") {
		return nil, nil, fmt.Errorf("invalid version %q", version)
	}
	dir := filepath.Join(r.root, version)
	r.place.Lock()
	defer r.place.Unlock()
	if sums, err = readSmall(filepath.Join(dir, sumsName), validate.MaxUpgradeSums); err != nil {
		return nil, nil, err
	}
	if sig, err = readSmall(filepath.Join(dir, sigName), validate.MaxUpgradeSig); err != nil {
		return nil, nil, err
	}
	if err := ghrelease.VerifySums(sums, sig); err != nil {
		return nil, nil, err
	}
	return sums, sig, nil
}

// readSmall reads the regular file path, which must be at most limit bytes.
func readSmall(path string, limit int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if fi, err := f.Stat(); err != nil {
		return nil, err
	} else if !fi.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not a regular file", filepath.Base(path))
	}
	b, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > limit {
		return nil, fmt.Errorf("%s exceeds %d bytes", filepath.Base(path), limit)
	}
	return b, nil
}

// importSignature stores the SHA256SUMS and SHA256SUMS.sig found in srcDir
// (the bundled agents/ directory, where an offline admin may also drop them)
// for each version in versions that has no usable stored signature yet.
// Failures are only logged.
func (r *Repo) importSignature(srcDir string, versions map[string]bool) {
	if len(versions) == 0 || !ghrelease.HasKey() {
		return
	}
	sums, err := readSmall(filepath.Join(srcDir, sumsName), validate.MaxUpgradeSums)
	if errors.Is(err, fs.ErrNotExist) {
		return
	}
	var sig []byte
	if err == nil {
		sig, err = readSmall(filepath.Join(srcDir, sigName), validate.MaxUpgradeSig)
	}
	if err != nil {
		r.log.Warn("update: cannot read the signed SHA256SUMS next to the bundled agents", "dir", srcDir, "error", err)
		return
	}
	for v := range versions {
		if _, _, err := r.signature(v); err == nil || !listsAgentOf(sums, v) {
			continue
		}
		if err := r.SaveSignature(v, sums, sig); err != nil {
			r.log.Warn("update: the signed SHA256SUMS next to the bundled agents was not stored", "version", v, "error", err)
		}
	}
}

// fetchSignature gets the signed SHA256SUMS of version from GitHub (release
// v<version>, looked up on the API, downloaded through the mirror if one is
// set) and stores it. Concurrent calls for one version share one attempt, and
// after a failure the version is not asked for again for signatureRetryAfter.
// Failures are only logged.
func (s *Service) fetchSignature(ctx context.Context, version string) {
	s.flightMu.Lock()
	failedAt, failed := s.sigFailed[version]
	s.flightMu.Unlock()
	if failed && s.clk.Now().Sub(failedAt) < signatureRetryAfter {
		return
	}
	_, err := s.fetchOnce(ctx, "sums:"+version, func(ctx context.Context) (AgentFile, error) {
		rel, err := s.gh.ReleaseByVersion(ctx, version)
		if err != nil {
			return AgentFile{}, err
		}
		sums, sig, err := s.gh.Sums(ctx, rel)
		if err != nil {
			return AgentFile{}, err
		}
		return AgentFile{}, s.repo.SaveSignature(version, sums, sig)
	})
	if err == nil || ctx.Err() != nil {
		return
	}
	s.flightMu.Lock()
	s.sigFailed[version] = s.clk.Now()
	s.flightMu.Unlock()
	s.log.Warn("could not get the signed SHA256SUMS of an agent release from GitHub", "version", version, "error", err)
}
