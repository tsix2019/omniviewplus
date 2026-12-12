//go:build linux

package upgradehelper

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
)

// The spool is <state_dir>/upgrade, owned by the service user. The agent
// writes the first four names; the helper, running as root, writes only
// Result, and only by creating a fresh file and renaming it.
const (
	RequestName = "request"        // JSON Request, at most MaxRequestBytes; written last, by rename
	BinaryName  = "ovp-agent.new"  // the new binary (apply only)
	SumsName    = "SHA256SUMS"     // apply only
	SigName     = "SHA256SUMS.sig" // apply only
	ResultName  = "result"         // JSON Result, written by the helper
)

// ErrTextPending is the helper's error for an apply while an earlier
// upgrade awaits confirmation. The agent then restarts, so that its Guard
// confirms or rolls back that upgrade.
const ErrTextPending = "a previous upgrade is still awaiting confirmation"

// MaxRequestBytes bounds the request file.
const MaxRequestBytes = 4 << 10

// maxResultBytes bounds the result file the agent reads.
const maxResultBytes = 4 << 10

type Action string

const (
	ActionApply    Action = "apply"
	ActionConfirm  Action = "confirm"
	ActionRollback Action = "rollback"
)

// Request asks the helper for one action. ID is a fresh random value (see
// NewRequestID) that the result echoes, so that the agent never mistakes an
// older result for the answer to this request.
type Request struct {
	Action  Action `json:"action"`
	Version string `json:"version,omitempty"` // apply only
	ID      string `json:"id"`
}

// Result is the helper's answer to the request with the same ID.
type Result struct {
	Action  Action `json:"action"`
	Version string `json:"version,omitempty"`
	ID      string `json:"id,omitempty"`
	OK      bool   `json:"ok"`
	Error   string `json:"error,omitempty"`
}

// NewRequestID returns 16 random hex digits.
func NewRequestID() string { return randomHex(8) }

func randomHex(n int) string {
	b := make([]byte, n)
	rand.Read(b) // never fails on Linux (crypto/rand panics instead)
	return hex.EncodeToString(b)
}

// WriteRequest is the agent's side: it writes req to a temporary name in the
// spool and renames it to RequestName, so the path unit only ever sees a
// complete request.
func WriteRequest(spool string, req Request) error {
	b, err := json.Marshal(req)
	if err != nil {
		return err
	}
	if len(b) > MaxRequestBytes {
		return errors.New("upgrade request too large")
	}
	f, err := os.CreateTemp(spool, ".request-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	if _, err := f.Write(b); err != nil {
		f.Close()
		os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, filepath.Join(spool, RequestName)); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

// ReadResult is the agent's side: it reports false (and no error) while there
// is no result. A result that is not a small regular file of JSON is an error.
func ReadResult(spool string) (Result, bool, error) {
	f, err := os.OpenFile(filepath.Join(spool, ResultName), os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if errors.Is(err, fs.ErrNotExist) {
		return Result{}, false, nil
	}
	if err != nil {
		return Result{}, false, fmt.Errorf("read the upgrade helper's result: %w", err)
	}
	defer f.Close()
	if fi, err := f.Stat(); err != nil || !fi.Mode().IsRegular() {
		return Result{}, false, errors.New("the upgrade helper's result is not a regular file")
	}
	b, err := io.ReadAll(io.LimitReader(f, maxResultBytes+1))
	if err != nil {
		return Result{}, false, err
	}
	if len(b) > maxResultBytes {
		return Result{}, false, errors.New("the upgrade helper's result is too large")
	}
	var r Result
	if err := json.Unmarshal(b, &r); err != nil {
		return Result{}, false, fmt.Errorf("the upgrade helper's result is not valid: %w", err)
	}
	return r, true, nil
}

// writeResult creates a fresh file under a random name (O_EXCL never follows
// a symlink) and renames it over ResultName, which replaces a symlink planted
// there instead of writing through it.
func writeResult(spool *os.Root, res Result) error {
	b, err := json.Marshal(res)
	if err != nil {
		return err
	}
	tmp := "result.tmp-" + randomHex(8)
	f, err := spool.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY|syscall.O_NOFOLLOW, 0o644)
	if err != nil {
		return err
	}
	_, werr := f.Write(b)
	if err := errors.Join(werr, f.Chmod(0o644), f.Close()); err != nil {
		spool.Remove(tmp)
		return err
	}
	if err := spool.Rename(tmp, ResultName); err != nil {
		spool.Remove(tmp)
		return err
	}
	return nil
}

// openChecked opens name in the spool for reading only if it is a regular
// file owned by uid owner (the service user), with a single link and at
// most max bytes. The owner is checked on the opened file (fstat): a hard
// link to a root-owned or other foreign file is refused even if the link
// count changes between open and fstat. os.Root follows a symlink
// whose target stays inside the root even with O_NOFOLLOW, so the entry is
// checked with Lstat first and the opened file must be that same file.
// O_NONBLOCK keeps a FIFO swapped in between from blocking the open.
func openChecked(spool *os.Root, name string, max int64, owner int) (*os.File, error) {
	lfi, err := spool.Lstat(name)
	if err != nil {
		return nil, pathErr(name, err)
	}
	if !lfi.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not a regular file", name)
	}
	f, err := spool.OpenFile(name, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, pathErr(name, err)
	}
	fi, err := f.Stat()
	switch {
	case err != nil:
	case !os.SameFile(lfi, fi) || !fi.Mode().IsRegular():
		err = fmt.Errorf("%s is not a regular file (it changed while it was opened)", name)
	case links(fi) != 1:
		err = fmt.Errorf("%s has more than one link", name)
	case !ownedBy(fi, owner):
		uid, _ := ownerOf(fi)
		err = fmt.Errorf("%s is owned by uid %d, not by the service user (uid %d)", name, uid, owner)
	case fi.Size() > max:
		err = fmt.Errorf("%s is too large (%d bytes, at most %d)", name, fi.Size(), max)
	}
	if err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}

// readChecked reads a file opened by openChecked, within the same limit (the
// service user can still append to it).
func readChecked(spool *os.Root, name string, max int64, owner int) ([]byte, error) {
	f, err := openChecked(spool, name, max, owner)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var buf bytes.Buffer
	if _, err := io.Copy(&buf, io.LimitReader(f, max+1)); err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	if int64(buf.Len()) > max {
		return nil, fmt.Errorf("%s is too large (more than %d bytes)", name, max)
	}
	return buf.Bytes(), nil
}

func links(fi fs.FileInfo) uint64 {
	if st, ok := fi.Sys().(*syscall.Stat_t); ok {
		return uint64(st.Nlink)
	}
	return 0
}

// ownedBy reports whether fi belongs to uid owner.
func ownedBy(fi fs.FileInfo, owner int) bool {
	uid, ok := ownerOf(fi)
	return ok && owner >= 0 && uint64(uid) == uint64(owner)
}

func ownerOf(fi fs.FileInfo) (uint32, bool) {
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, false
	}
	return st.Uid, true
}

// pathErr names the spool entry without the path the os.Root error carries.
func pathErr(name string, err error) error {
	var pe *fs.PathError
	if errors.As(err, &pe) {
		err = pe.Err
	}
	return fmt.Errorf("%s: %w", name, err)
}
