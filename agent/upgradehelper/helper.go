//go:build linux

package upgradehelper

import (
	"bytes"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"github.com/tsix2019/omniviewplus/internal/ghrelease"
	"github.com/tsix2019/omniviewplus/internal/semver"
	"github.com/tsix2019/omniviewplus/proto/validate"
)

const (
	maxSumsBytes   = validate.MaxUpgradeSums
	maxSigBytes    = validate.MaxUpgradeSig
	maxBinaryBytes = 64 << 20 // as agent/upgrade
	maxErrorLen    = 256

	// tempPrefix names the helper's own temporary files in the install
	// directory; bakSuffix is selfupdate's backup of the previous binary.
	tempPrefix = ".ovp-agent-upgrade-"
	bakSuffix  = ".bak"
)

var errNoKey = errors.New("development build: the upgrade helper needs a release key")

// Helper carries out one request from the spool; see the package
// documentation. The function fields are internal/selfupdate's in production.
type Helper struct {
	Spool      string                              // <state_dir>/upgrade
	Owner      int                                 // uid of the service user, who must own the spool
	Current    string                              // meta.Version of the running (installed, root-owned) binary
	GOOS, Arch string                              // runtime.GOOS, ghrelease.ArchName(runtime.GOARCH)
	Executable func() (string, error)              // selfupdate.Executable
	Replace    func(newPath, version string) error // selfupdate.Replace
	Pending    func() bool                         // selfupdate.Pending
	Confirm    func() error                        // selfupdate.Confirm
	Rollback   func() error                        // selfupdate.Rollback
	Log        *slog.Logger
}

// Run handles at most one request. It removes the request file first, so the
// path unit does not trigger again, and always leaves a Result for a request
// it could read. An error means the spool itself is unusable; a bad request
// is not an error.
func (h *Helper) Run() error {
	log := h.Log
	if log == nil {
		log = slog.Default()
	}
	spool, err := h.openSpool()
	if err != nil {
		return err
	}
	defer spool.Close()
	h.removeStale(log)

	if _, err := spool.Lstat(RequestName); errors.Is(err, fs.ErrNotExist) {
		return nil // the path unit may trigger more than once
	} else if err != nil {
		return fmt.Errorf("upgrade spool %s: %w", h.Spool, err)
	}
	data, readErr := readChecked(spool, RequestName, MaxRequestBytes, h.Owner)
	// Whatever the request turned out to be, it goes first: the path unit
	// starts the helper again for as long as it exists. RemoveAll inside the
	// root never follows a symlink.
	if err := spool.RemoveAll(RequestName); err != nil {
		log.Warn("could not remove the upgrade request", "err", err)
	}
	if err := spool.RemoveAll(ResultName); err != nil {
		log.Warn("could not remove the previous upgrade result", "err", err)
	}

	var res Result
	if readErr != nil {
		res.Error = readErr.Error()
	} else {
		res = h.handle(spool, data)
	}
	res.Error = validate.CleanString(res.Error, maxErrorLen)
	if res.OK {
		log.Info("upgrade request done", "action", res.Action, "version", res.Version)
	} else {
		log.Warn("upgrade request refused or failed", "action", res.Action, "version", res.Version, "err", res.Error)
	}
	if err := writeResult(spool, res); err != nil {
		return fmt.Errorf("write the upgrade result in %s: %w", h.Spool, err)
	}
	for _, name := range []string{BinaryName, SumsName, SigName} {
		spool.RemoveAll(name)
	}
	return nil
}

// openSpool opens the spool without following a symlink at any point the
// service user controls. The state directory is opened by path: its own
// entry lives in a root-owned parent. The spool entry inside it belongs to
// the service user, so it must be a directory by Lstat, and the directory
// then opened inside the root must be that same directory. os.OpenRoot alone
// would follow a symlink, and os.Root follows one whose target stays inside
// the root. The opened directory must belong to the service user and be
// private to it: confirm and rollback are not signed, so only the service
// user may ask for them.
func (h *Helper) openSpool() (*os.Root, error) {
	if !filepath.IsAbs(h.Spool) || filepath.Clean(h.Spool) != h.Spool {
		return nil, fmt.Errorf("the upgrade spool %q must be an absolute, clean path", h.Spool)
	}
	state, err := os.OpenRoot(filepath.Dir(h.Spool))
	if err != nil {
		return nil, fmt.Errorf("open the state directory: %w", err)
	}
	defer state.Close()
	base := filepath.Base(h.Spool)
	lfi, err := state.Lstat(base)
	if err != nil {
		return nil, fmt.Errorf("upgrade spool %s: %w", h.Spool, err)
	}
	if !lfi.IsDir() {
		return nil, fmt.Errorf("the upgrade spool %s is not a directory (%v)", h.Spool, lfi.Mode().Type())
	}
	spool, err := state.OpenRoot(base)
	if err != nil {
		return nil, fmt.Errorf("open the upgrade spool: %w", err)
	}
	fi, err := spool.Stat(".")
	switch {
	case err != nil:
	case !os.SameFile(lfi, fi):
		err = fmt.Errorf("the upgrade spool %s changed while it was opened", h.Spool)
	default:
		if uid, ok := ownerOf(fi); !ok || int(uid) != h.Owner {
			err = fmt.Errorf("the upgrade spool %s is owned by uid %d, not by the service user (uid %d)", h.Spool, uid, h.Owner)
		} else if fi.Mode().Perm()&0o077 != 0 {
			err = fmt.Errorf("the upgrade spool %s has mode %04o; it must be private to the service user (0700)", h.Spool, fi.Mode().Perm())
		}
	}
	if err != nil {
		spool.Close()
		return nil, err
	}
	return spool, nil
}

// removeStale deletes temporary files that a helper killed by its start
// timeout left in the install directory. The directory is root's, and the
// prefix is the helper's own; nothing is followed or recursed into.
func (h *Helper) removeStale(log *slog.Logger) {
	exe, err := h.Executable()
	if err != nil {
		return
	}
	dir := filepath.Dir(exe)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if !strings.HasPrefix(e.Name(), tempPrefix) || e.IsDir() {
			continue
		}
		if err := os.Remove(filepath.Join(dir, e.Name())); err == nil {
			log.Info("removed a leftover of an interrupted upgrade", "file", e.Name())
		}
	}
}

// handle decodes and carries out one request.
func (h *Helper) handle(spool *os.Root, data []byte) Result {
	var req Request
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		return Result{Error: "invalid request: " + err.Error()}
	}
	if _, err := dec.Token(); err != io.EOF {
		return Result{Error: "invalid request: data after the JSON object"}
	}
	res := Result{
		Action:  Action(validate.CleanString(string(req.Action), 16)),
		Version: validate.CleanString(req.Version, 64),
	}
	if !validID(req.ID) {
		res.Error = "invalid request id"
		return res
	}
	res.ID = req.ID
	var err error
	switch req.Action {
	case ActionApply:
		err = h.apply(spool, req.Version)
	case ActionConfirm, ActionRollback:
		switch {
		case req.Version != "":
			err = errors.New("confirm and rollback take no version")
		case req.Action == ActionConfirm:
			err = h.Confirm()
		default:
			err = h.rollback()
		}
	default:
		err = fmt.Errorf("unknown action %q", req.Action)
	}
	if err != nil {
		res.Error = err.Error()
		return res
	}
	res.OK = true
	return res
}

// validID accepts what NewRequestID makes.
func validID(id string) bool {
	if len(id) != 16 {
		return false
	}
	for i := 0; i < len(id); i++ {
		if c := id[i]; !('0' <= c && c <= '9' || 'a' <= c && c <= 'f') {
			return false
		}
	}
	return true
}

// apply installs version from the spool; see the package documentation.
func (h *Helper) apply(spool *os.Root, version string) error {
	if version == "" || version[0] < '0' || version[0] > '9' || !semver.Valid(version) {
		return fmt.Errorf("invalid version %q", version)
	}
	// Equal versions with other build metadata compare equal: refused too.
	if semver.Compare(version, h.Current) <= 0 {
		return fmt.Errorf("version %s is not newer than the installed %s", version, h.Current)
	}
	if !ghrelease.HasKey() {
		return errNoKey
	}
	if h.Pending() {
		return errors.New(ErrTextPending)
	}
	sums, err := readChecked(spool, SumsName, maxSumsBytes, h.Owner)
	if err != nil {
		return err
	}
	sig, err := readChecked(spool, SigName, maxSigBytes, h.Owner)
	if err != nil {
		return err
	}
	if err := ghrelease.VerifySums(sums, sig); errors.Is(err, ghrelease.ErrNoKey) {
		return errNoKey
	} else if err != nil {
		return fmt.Errorf("signature check failed: %w", err)
	}
	// The name carries the version and this platform, so an older signed
	// list replayed by the service user cannot name the requested file.
	name := ghrelease.AgentFileName(version, h.GOOS, h.Arch)
	wantHex, ok := ghrelease.ParseSums(sums)[name]
	if !ok {
		return fmt.Errorf("the signed checksum list does not list %s", name)
	}
	want, err := hex.DecodeString(wantHex)
	if err != nil {
		return fmt.Errorf("the signed checksum list has a bad hash for %s", name)
	}
	exe, err := h.Executable()
	if err != nil {
		return fmt.Errorf("locate the installed binary: %w", err)
	}
	tmp, err := copyVerified(spool, filepath.Dir(exe), want, h.Owner)
	if err != nil {
		return err
	}
	// Replace test-runs the file as root: it is now a verified release.
	if err := h.Replace(tmp, version); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

// Seams for tests.
var (
	chmodTemp = (*os.File).Chmod
	afterOpen = func(temp string) {} // called once the staged binary and the copy are open
)

// handleLinks is the link count of an open file (fstat); 0 if unknown.
func handleLinks(f *os.File) uint64 {
	fi, err := f.Stat()
	if err != nil {
		return 0
	}
	return links(fi)
}

// copyVerified copies the staged binary into a new file in dir, the
// root-owned install directory, hashing it while it is copied, and returns
// the copy only if the hash is want. What was checked is what gets installed,
// whatever the service user does to the staged file meanwhile.
func copyVerified(spool *os.Root, dir string, want []byte, owner int) (string, error) {
	src, err := openChecked(spool, BinaryName, maxBinaryBytes, owner)
	if err != nil {
		return "", err
	}
	defer src.Close()
	f, err := os.CreateTemp(dir, tempPrefix+"*")
	if err != nil {
		return "", fmt.Errorf("cannot write to %s: %w", dir, err)
	}
	tmp := f.Name()
	afterOpen(tmp)
	sum := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, sum), io.LimitReader(src, maxBinaryBytes+1))
	switch {
	case err != nil:
		err = fmt.Errorf("copy %s: %w", BinaryName, err)
	case n > maxBinaryBytes:
		err = fmt.Errorf("%s is too large (more than %d bytes)", BinaryName, maxBinaryBytes)
	case subtle.ConstantTimeCompare(sum.Sum(nil), want) != 1:
		err = fmt.Errorf("the sha256 of %s differs from the signed checksum list", BinaryName)
	case handleLinks(src) != 1:
		err = fmt.Errorf("%s has more than one link", BinaryName)
	case handleLinks(f) != 1:
		err = fmt.Errorf("the copy of %s has more than one link", BinaryName)
	}
	// Executable only once the bytes are known to be the release's.
	if err == nil {
		err = chmodTemp(f, 0o755)
	}
	if err = errors.Join(err, f.Sync(), f.Close()); err != nil {
		os.Remove(tmp)
		return "", err
	}
	return tmp, nil
}

// rollback restores the backup that Replace made, and only that: a regular
// file next to the installed binary, owned like it and writable by no one
// else. The install directory is root's, so nothing but root can have put
// it there; the check guards against a half-converted old layout.
func (h *Helper) rollback() error {
	exe, err := h.Executable()
	if err != nil {
		return fmt.Errorf("locate the installed binary: %w", err)
	}
	efi, err := os.Lstat(exe)
	if err != nil {
		return err
	}
	bak := exe + bakSuffix
	fi, err := os.Lstat(bak)
	if err != nil {
		return fmt.Errorf("nothing to roll back: no backup %s", bak)
	}
	bakUID, _ := ownerOf(fi)
	exeUID, _ := ownerOf(efi)
	switch {
	case !fi.Mode().IsRegular():
		return fmt.Errorf("the backup %s is not a regular file", bak)
	case bakUID != exeUID:
		return fmt.Errorf("the backup %s is owned by uid %d, not by the owner of %s", bak, bakUID, exe)
	case fi.Mode().Perm()&0o022 != 0:
		return fmt.Errorf("the backup %s is writable by its group or others", bak)
	}
	return h.Rollback()
}
