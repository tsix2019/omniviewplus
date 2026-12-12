//go:build linux

package upgradehelper

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/internal/ghrelease"
	"github.com/tsix2019/omniviewplus/internal/ghrelease/ghreleasetest"
)

const testID = "0123456789abcdef"

type replaceCall struct {
	path, version, data string
	mode                os.FileMode
}

// env is one helper run: a state directory with the spool in it, and an
// install directory with the "installed" binary. Replace, Confirm and
// Rollback are fakes that record their calls.
type env struct {
	t                  *testing.T
	state, spool       string
	binDir, exe        string
	seed               string
	h                  *Helper
	replaced           []replaceCall
	replaceErr         error
	onReplace          func()
	pending            bool
	confirmed, rolledB int
}

func newEnv(t *testing.T) *env {
	t.Helper()
	e := &env{t: t}
	e.state = t.TempDir()
	e.spool = filepath.Join(e.state, "upgrade")
	if err := os.Mkdir(e.spool, 0o700); err != nil {
		t.Fatal(err)
	}
	e.binDir = t.TempDir()
	e.exe = filepath.Join(e.binDir, "ovp-agent")
	if err := os.WriteFile(e.exe, []byte("installed binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	e.useKey()
	e.h = &Helper{
		Spool:      e.spool,
		Owner:      os.Getuid(),
		Current:    "0.1.0",
		GOOS:       "linux",
		Arch:       "amd64",
		Executable: func() (string, error) { return e.exe, nil },
		Replace: func(newPath, version string) error {
			fi, err := os.Stat(newPath)
			if err != nil {
				t.Errorf("Replace got a missing file: %v", err)
				return err
			}
			b, _ := os.ReadFile(newPath)
			e.replaced = append(e.replaced, replaceCall{newPath, version, string(b), fi.Mode().Perm()})
			if e.onReplace != nil {
				e.onReplace()
			}
			if e.replaceErr != nil {
				return e.replaceErr
			}
			return os.Rename(newPath, e.exe) // as the real Replace does
		},
		Pending:  func() bool { return e.pending },
		Confirm:  func() error { e.confirmed++; return nil },
		Rollback: func() error { e.rolledB++; return nil },
		Log:      slog.New(slog.DiscardHandler),
	}
	return e
}

// useKey gives the build a real release key, as a release build has.
func (e *env) useKey() {
	pubB64, seed, err := ghrelease.GenerateKey()
	if err != nil {
		e.t.Fatal(err)
	}
	pub, _ := base64.StdEncoding.DecodeString(pubB64)
	ghreleasetest.SetPublicKey(e.t, ed25519.PublicKey(pub))
	e.seed = seed
}

func (e *env) put(name string, data []byte) {
	e.t.Helper()
	p := filepath.Join(e.spool, name)
	os.RemoveAll(p)
	if err := os.WriteFile(p, data, 0o600); err != nil {
		e.t.Fatal(err)
	}
}

func hexSum(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

// sumsFor is a SHA256SUMS that lists payload as the linux/amd64 agent of
// version, after the archive line a real release has.
func sumsFor(version string, payload []byte) []byte {
	return []byte(hexSum([]byte("archive")) + "  ovp-agent_" + version + "_linux_amd64.tar.gz\n" +
		hexSum(payload) + "  ovp-agent_" + version + "_linux_amd64\n")
}

func (e *env) sign(sums []byte) []byte {
	sig, err := ghrelease.Sign(e.seed, sums)
	if err != nil {
		e.t.Fatal(err)
	}
	return sig
}

func (e *env) request(req any) {
	e.t.Helper()
	b, err := json.Marshal(req)
	if err != nil {
		e.t.Fatal(err)
	}
	e.put(RequestName, b)
}

// stageApply does what the agent does for an upgrade to version.
func (e *env) stageApply(version string, payload []byte) {
	e.t.Helper()
	sums := sumsFor(version, payload)
	e.put(BinaryName, payload)
	e.put(SumsName, sums)
	e.put(SigName, e.sign(sums))
	e.request(Request{Action: ActionApply, Version: version, ID: testID})
}

func (e *env) result() Result {
	e.t.Helper()
	b, err := os.ReadFile(filepath.Join(e.spool, ResultName))
	if err != nil {
		e.t.Fatalf("no result: %v", err)
	}
	var r Result
	if err := json.Unmarshal(b, &r); err != nil {
		e.t.Fatalf("result %q: %v", b, err)
	}
	return r
}

func names(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, en := range entries {
		out = append(out, en.Name())
	}
	return out
}

func TestApplyReplacesWithVerifiedCopy(t *testing.T) {
	e := newEnv(t)
	payload := []byte("the released 0.2.0 agent")
	e.stageApply("0.2.0", payload)
	if err := e.h.Run(); err != nil {
		t.Fatal(err)
	}
	if len(e.replaced) != 1 {
		t.Fatalf("Replace calls: %+v", e.replaced)
	}
	c := e.replaced[0]
	if filepath.Dir(c.path) != e.binDir || !strings.HasPrefix(filepath.Base(c.path), ".ovp-agent-upgrade-") {
		t.Errorf("Replace got %s, want a fresh file in %s", c.path, e.binDir)
	}
	if c.data != string(payload) || c.version != "0.2.0" || c.mode != 0o755 {
		t.Errorf("Replace got %q, version %q, mode %v", c.data, c.version, c.mode)
	}
	if r := e.result(); !r.OK || r.Action != ActionApply || r.Version != "0.2.0" || r.ID != testID || r.Error != "" {
		t.Errorf("result = %+v", r)
	}
	if got := names(t, e.spool); !slices.Equal(got, []string{ResultName}) {
		t.Errorf("spool holds %v, want only the result", got)
	}
	if fi, err := os.Stat(filepath.Join(e.spool, ResultName)); err != nil || fi.Mode().Perm() != 0o644 {
		t.Errorf("result mode = %v, %v; want 0644", fi.Mode().Perm(), err)
	}
}

// The path unit must not fire again while the helper works.
func TestRequestRemovedBeforeWork(t *testing.T) {
	e := newEnv(t)
	e.stageApply("0.2.0", []byte("new"))
	e.onReplace = func() {
		if _, err := os.Lstat(filepath.Join(e.spool, RequestName)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("the request still exists while Replace runs: %v", err)
		}
	}
	if err := e.h.Run(); err != nil {
		t.Fatal(err)
	}
	if len(e.replaced) != 1 {
		t.Fatal("Replace was not called")
	}
}

// The path unit can trigger more than once.
func TestNoRequestIsANoOp(t *testing.T) {
	e := newEnv(t)
	e.put(BinaryName, []byte("staged"))
	if err := e.h.Run(); err != nil {
		t.Fatal(err)
	}
	if got := names(t, e.spool); !slices.Equal(got, []string{BinaryName}) {
		t.Errorf("spool holds %v, want it untouched", got)
	}
	if len(e.replaced) != 0 || e.confirmed != 0 || e.rolledB != 0 {
		t.Error("something ran without a request")
	}
}

// Every refusal leaves a failed result, calls nothing and leaves no
// temporary file in the install directory.
func TestRejects(t *testing.T) {
	payload := []byte("the released 0.2.0 agent")
	outside := filepath.Join(t.TempDir(), "outside")
	if err := os.WriteFile(outside, payload, 0o644); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name  string
		setup func(e *env)
		want  string
	}{
		{"downgrade", func(e *env) { e.stageApply("0.0.9", payload) }, "not newer"},
		{"same version", func(e *env) { e.stageApply("0.1.0", payload) }, "not newer"},
		{"same version, other build", func(e *env) { e.stageApply("0.1.0+other", payload) }, "not newer"},
		{"v prefix", func(e *env) { e.stageApply("v0.2.0", payload) }, "invalid version"},
		{"invalid version", func(e *env) { e.stageApply("latest", payload) }, "invalid version"},
		{"bad signature", func(e *env) {
			e.stageApply("0.2.0", payload)
			e.put(SigName, e.sign([]byte("some other list")))
		}, "signature"},
		{"no signature", func(e *env) {
			e.stageApply("0.2.0", payload)
			os.Remove(filepath.Join(e.spool, SigName))
		}, SigName},
		{"placeholder key", func(e *env) {
			e.stageApply("0.2.0", payload)
			ghreleasetest.SetPublicKey(e.t, make(ed25519.PublicKey, ed25519.PublicKeySize))
		}, "development build: the upgrade helper needs a release key"},
		{"not listed", func(e *env) {
			e.stageApply("0.2.0", payload)
			sums := sumsFor("0.3.0", payload)
			e.put(SumsName, sums)
			e.put(SigName, e.sign(sums))
		}, "does not list"},
		{"replayed older list", func(e *env) {
			e.stageApply("0.2.0", payload)
			sums := sumsFor("0.1.5", payload) // a genuine, older release
			e.put(SumsName, sums)
			e.put(SigName, e.sign(sums))
		}, "does not list"},
		{"other platform", func(e *env) {
			e.stageApply("0.2.0", payload)
			sums := []byte(hexSum(payload) + "  ovp-agent_0.2.0_linux_arm64\n")
			e.put(SumsName, sums)
			e.put(SigName, e.sign(sums))
		}, "does not list"},
		{"hash mismatch", func(e *env) {
			e.stageApply("0.2.0", payload)
			e.put(BinaryName, []byte("something the service user made"))
		}, "sha256"},
		{"binary missing", func(e *env) {
			e.stageApply("0.2.0", payload)
			os.Remove(filepath.Join(e.spool, BinaryName))
		}, BinaryName},
		{"binary symlink out of the spool", func(e *env) {
			e.stageApply("0.2.0", payload)
			os.Remove(filepath.Join(e.spool, BinaryName))
			os.Symlink(outside, filepath.Join(e.spool, BinaryName))
		}, "not a regular file"},
		{"binary symlink inside the spool", func(e *env) {
			e.stageApply("0.2.0", payload)
			e.put("copy", payload)
			os.Remove(filepath.Join(e.spool, BinaryName))
			os.Symlink("copy", filepath.Join(e.spool, BinaryName))
		}, "not a regular file"},
		{"binary hard link", func(e *env) {
			e.stageApply("0.2.0", payload)
			os.Link(filepath.Join(e.spool, BinaryName), filepath.Join(e.spool, "second-name"))
		}, "link"},
		{"binary is a directory", func(e *env) {
			e.stageApply("0.2.0", payload)
			os.Remove(filepath.Join(e.spool, BinaryName))
			os.Mkdir(filepath.Join(e.spool, BinaryName), 0o700)
		}, "not a regular file"},
		{"binary is a FIFO", func(e *env) {
			e.stageApply("0.2.0", payload)
			os.Remove(filepath.Join(e.spool, BinaryName))
			if err := syscall.Mkfifo(filepath.Join(e.spool, BinaryName), 0o600); err != nil {
				e.t.Skip(err)
			}
		}, "not a regular file"},
		{"binary too large", func(e *env) {
			e.stageApply("0.2.0", payload)
			if err := os.Truncate(filepath.Join(e.spool, BinaryName), maxBinaryBytes+1); err != nil {
				e.t.Fatal(err)
			}
		}, "too large"},
		{"sums too large", func(e *env) {
			e.stageApply("0.2.0", payload)
			e.put(SumsName, bytes.Repeat([]byte("x"), maxSumsBytes+1))
		}, "too large"},
		{"pending upgrade", func(e *env) {
			e.stageApply("0.2.0", payload)
			e.pending = true
		}, "awaiting confirmation"},
		{"request symlink out of the spool", func(e *env) {
			e.stageApply("0.2.0", payload)
			req := filepath.Join(t.TempDir(), "req")
			b, _ := os.ReadFile(filepath.Join(e.spool, RequestName))
			os.WriteFile(req, b, 0o644)
			os.Remove(filepath.Join(e.spool, RequestName))
			os.Symlink(req, filepath.Join(e.spool, RequestName))
		}, "not a regular file"},
		{"request symlink inside the spool", func(e *env) {
			e.stageApply("0.2.0", payload)
			os.Rename(filepath.Join(e.spool, RequestName), filepath.Join(e.spool, "req"))
			os.Symlink("req", filepath.Join(e.spool, RequestName))
		}, "not a regular file"},
		{"request hard link", func(e *env) {
			e.stageApply("0.2.0", payload)
			os.Link(filepath.Join(e.spool, RequestName), filepath.Join(e.spool, "req"))
		}, "link"},
		{"request FIFO", func(e *env) {
			e.stageApply("0.2.0", payload)
			os.Remove(filepath.Join(e.spool, RequestName))
			if err := syscall.Mkfifo(filepath.Join(e.spool, RequestName), 0o600); err != nil {
				e.t.Skip(err)
			}
		}, "not a regular file"},
		{"request directory", func(e *env) {
			e.stageApply("0.2.0", payload)
			os.Remove(filepath.Join(e.spool, RequestName))
			os.MkdirAll(filepath.Join(e.spool, RequestName, "deep"), 0o700)
		}, "not a regular file"},
		{"request unknown field", func(e *env) {
			e.stageApply("0.2.0", payload)
			e.request(map[string]string{"action": "apply", "version": "0.2.0", "id": testID, "path": "/etc/shadow"})
		}, "invalid request"},
		{"request trailing data", func(e *env) {
			e.stageApply("0.2.0", payload)
			e.put(RequestName, []byte(`{"action":"apply","version":"0.2.0","id":"`+testID+`"} {}`))
		}, "invalid request"},
		{"request too large", func(e *env) {
			e.stageApply("0.2.0", payload)
			e.put(RequestName, append([]byte(`{"action":"apply","version":"0.2.0","id":"`+testID+`"}`), bytes.Repeat([]byte(" "), MaxRequestBytes)...))
		}, "too large"},
		{"unknown action", func(e *env) {
			e.stageApply("0.2.0", payload)
			e.request(Request{Action: "install", Version: "0.2.0", ID: testID})
		}, "unknown action"},
		{"bad id", func(e *env) {
			e.stageApply("0.2.0", payload)
			e.request(Request{Action: ActionApply, Version: "0.2.0", ID: "../../x"})
		}, "invalid request id"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t)
			c.setup(e)
			done := make(chan error, 1)
			go func() { done <- e.h.Run() }()
			select {
			case err := <-done:
				if err != nil {
					t.Fatalf("Run = %v; a bad request must not be a helper error", err)
				}
			case <-time.After(10 * time.Second):
				t.Fatal("Run hung")
			}
			if len(e.replaced) != 0 {
				t.Errorf("Replace was called: %+v", e.replaced)
			}
			r := e.result()
			if r.OK || !strings.Contains(r.Error, c.want) {
				t.Errorf("result = %+v, want a failure mentioning %q", r, c.want)
			}
			if got := names(t, e.binDir); !slices.Equal(got, []string{"ovp-agent"}) {
				t.Errorf("install directory holds %v", got)
			}
			if b, _ := os.ReadFile(e.exe); string(b) != "installed binary" {
				t.Errorf("the installed binary changed: %q", b)
			}
			if _, err := os.Lstat(filepath.Join(e.spool, RequestName)); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("the request is still there: %v", err)
			}
			if b, _ := os.ReadFile(outside); !bytes.Equal(b, payload) {
				t.Errorf("a file outside the spool changed")
			}
		})
	}
}

// The helper works only in the spool below the state directory, opened
// without following a symlink at any point the service user controls, and
// only when the spool is private to the service user.
func TestSpoolIsSymlink(t *testing.T) {
	for _, c := range []struct {
		name  string
		setup func(e *env) (target string)
	}{
		{"out of the state directory", func(e *env) string {
			target := t.TempDir()
			os.Chmod(target, 0o700)
			os.RemoveAll(e.spool)
			os.Symlink(target, e.spool)
			return target
		}},
		{"inside the state directory", func(e *env) string {
			target := filepath.Join(e.state, "elsewhere")
			os.Mkdir(target, 0o700)
			os.RemoveAll(e.spool)
			os.Symlink("elsewhere", e.spool)
			return target
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t)
			target := c.setup(e)
			for _, n := range []string{RequestName, BinaryName, ResultName} {
				os.WriteFile(filepath.Join(target, n), []byte("keep"), 0o600)
			}
			if err := e.h.Run(); err == nil {
				t.Fatal("Run accepted a symlinked spool")
			}
			for _, n := range []string{RequestName, BinaryName, ResultName} {
				if b, err := os.ReadFile(filepath.Join(target, n)); err != nil || string(b) != "keep" {
					t.Errorf("%s in the link target: %q, %v", n, b, err)
				}
			}
		})
	}
}

// Every spool file the helper reads must belong to the service user. A hard
// link to a root-owned or other foreign file is then refused, whatever the
// race between open and fstat does (the link count alone could change in
// between).
func TestRefusesSpoolFilesOfAnotherOwner(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("needs root to give a file another owner")
	}
	payload := []byte("the released 0.2.0 agent")
	for _, name := range []string{RequestName, BinaryName, SumsName, SigName} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			e.stageApply("0.2.0", payload)
			if err := os.Lchown(filepath.Join(e.spool, name), e.h.Owner+1, e.h.Owner+1); err != nil {
				t.Fatal(err)
			}
			if err := e.h.Run(); err != nil {
				t.Fatal(err)
			}
			if r := e.result(); r.OK || !strings.Contains(r.Error, "owned by uid") || !strings.Contains(r.Error, name) {
				t.Errorf("result = %+v, want a refusal naming %s and its owner", r, name)
			}
			if len(e.replaced) != 0 {
				t.Errorf("Replace was called: %+v", e.replaced)
			}
		})
	}
}

func TestSpoolMustBePrivateToTheServiceUser(t *testing.T) {
	e := newEnv(t)
	e.stageApply("0.2.0", []byte("new"))
	if err := os.Chmod(e.spool, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := e.h.Run(); err == nil || !strings.Contains(err.Error(), "mode") {
		t.Errorf("group-readable spool: err = %v", err)
	}
	os.Chmod(e.spool, 0o700)
	e.h.Owner = os.Getuid() + 1
	if err := e.h.Run(); err == nil || !strings.Contains(err.Error(), "owned by uid") {
		t.Errorf("foreign spool: err = %v", err)
	}
	if _, err := os.Lstat(filepath.Join(e.spool, RequestName)); err != nil {
		t.Errorf("the request of a refused spool was touched: %v", err)
	}
	if len(e.replaced) != 0 {
		t.Error("Replace was called")
	}
}

// A symlink planted as the result is replaced, never written through.
func TestResultIsReplacedNotWrittenThrough(t *testing.T) {
	e := newEnv(t)
	victim := filepath.Join(t.TempDir(), "victim")
	if err := os.WriteFile(victim, []byte("untouched"), 0o644); err != nil {
		t.Fatal(err)
	}
	e.request(Request{Action: ActionConfirm, ID: testID})
	if err := os.Symlink(victim, filepath.Join(e.spool, ResultName)); err != nil {
		t.Fatal(err)
	}
	if err := e.h.Run(); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(victim); string(b) != "untouched" {
		t.Errorf("the symlink target was written: %q", b)
	}
	fi, err := os.Lstat(filepath.Join(e.spool, ResultName))
	if err != nil || !fi.Mode().IsRegular() {
		t.Fatalf("result is %v, %v; want a regular file", fi, err)
	}
	if r := e.result(); !r.OK || r.Action != ActionConfirm {
		t.Errorf("result = %+v", r)
	}
}

func TestConfirmAndRollback(t *testing.T) {
	e := newEnv(t)
	e.request(Request{Action: ActionConfirm, ID: testID})
	if err := e.h.Run(); err != nil {
		t.Fatal(err)
	}
	if r := e.result(); !r.OK || r.Action != ActionConfirm || r.ID != testID || e.confirmed != 1 {
		t.Errorf("confirm: result %+v, confirmed %d", r, e.confirmed)
	}

	if err := os.WriteFile(e.exe+".bak", []byte("previous"), 0o755); err != nil {
		t.Fatal(err)
	}
	e.request(Request{Action: ActionRollback, ID: testID})
	if err := e.h.Run(); err != nil {
		t.Fatal(err)
	}
	if r := e.result(); !r.OK || r.Action != ActionRollback || e.rolledB != 1 {
		t.Errorf("rollback: result %+v, rolled back %d", r, e.rolledB)
	}

	e.h.Confirm = func() error { return errors.New("disk on fire") }
	e.request(Request{Action: ActionConfirm, ID: testID})
	if err := e.h.Run(); err != nil {
		t.Fatal(err)
	}
	if r := e.result(); r.OK || !strings.Contains(r.Error, "disk on fire") {
		t.Errorf("failed confirm: result %+v", r)
	}
}

// Rollback only ever restores the backup the helper itself made: a regular
// file in the install directory. A version or path in the request is
// refused, and so is a backup that is not such a file.
func TestRollbackRestoresOnlyTheHelpersBackup(t *testing.T) {
	victim := filepath.Join(t.TempDir(), "arbitrary")
	if err := os.WriteFile(victim, []byte("#!/bin/sh\nid\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Run("version in the request", func(t *testing.T) {
		e := newEnv(t)
		os.WriteFile(e.exe+".bak", []byte("previous"), 0o755)
		e.request(Request{Action: ActionRollback, Version: "0.0.1", ID: testID})
		if err := e.h.Run(); err != nil {
			t.Fatal(err)
		}
		if r := e.result(); r.OK || e.rolledB != 0 {
			t.Errorf("result %+v, rolled back %d", r, e.rolledB)
		}
	})
	t.Run("path in the request", func(t *testing.T) {
		e := newEnv(t)
		os.WriteFile(e.exe+".bak", []byte("previous"), 0o755)
		e.request(map[string]string{"action": "rollback", "id": testID, "path": victim})
		if err := e.h.Run(); err != nil {
			t.Fatal(err)
		}
		if r := e.result(); r.OK || e.rolledB != 0 {
			t.Errorf("result %+v, rolled back %d", r, e.rolledB)
		}
	})
	t.Run("backup is a symlink", func(t *testing.T) {
		e := newEnv(t)
		os.Symlink(victim, e.exe+".bak")
		e.request(Request{Action: ActionRollback, ID: testID})
		if err := e.h.Run(); err != nil {
			t.Fatal(err)
		}
		if r := e.result(); r.OK || !strings.Contains(r.Error, "backup") || e.rolledB != 0 {
			t.Errorf("result %+v, rolled back %d", r, e.rolledB)
		}
	})
	t.Run("backup writable by others", func(t *testing.T) {
		e := newEnv(t)
		os.WriteFile(e.exe+".bak", []byte("previous"), 0o755)
		os.Chmod(e.exe+".bak", 0o777)
		e.request(Request{Action: ActionRollback, ID: testID})
		if err := e.h.Run(); err != nil {
			t.Fatal(err)
		}
		if r := e.result(); r.OK || e.rolledB != 0 {
			t.Errorf("result %+v, rolled back %d", r, e.rolledB)
		}
	})
	t.Run("no backup", func(t *testing.T) {
		e := newEnv(t)
		e.request(Request{Action: ActionRollback, ID: testID})
		if err := e.h.Run(); err != nil {
			t.Fatal(err)
		}
		if r := e.result(); r.OK || e.rolledB != 0 {
			t.Errorf("result %+v, rolled back %d", r, e.rolledB)
		}
	})
}

// The copy in the install directory becomes executable only once its hash
// matched (fix round 1, Minor 1).
func TestCopyIsExecutableOnlyAfterTheHashMatched(t *testing.T) {
	var chmods []os.FileMode
	orig := chmodTemp
	chmodTemp = func(f *os.File, mode os.FileMode) error {
		chmods = append(chmods, mode)
		return orig(f, mode)
	}
	t.Cleanup(func() { chmodTemp = orig })

	e := newEnv(t)
	e.stageApply("0.2.0", []byte("new"))
	e.put(BinaryName, []byte("something else"))
	if err := e.h.Run(); err != nil {
		t.Fatal(err)
	}
	if r := e.result(); r.OK || !strings.Contains(r.Error, "sha256") {
		t.Errorf("result = %+v", r)
	}
	if len(chmods) != 0 {
		t.Errorf("a copy that failed the hash check was made executable: %v", chmods)
	}

	e = newEnv(t)
	e.stageApply("0.2.0", []byte("new"))
	if err := e.h.Run(); err != nil {
		t.Fatal(err)
	}
	if r := e.result(); !r.OK || len(chmods) != 1 || chmods[0] != 0o755 {
		t.Errorf("result %+v, chmods %v", r, chmods)
	}
}

// A hard link made to the staged binary or to the copy after they were
// opened is refused: the open handles are checked again (fstat).
func TestCopyRefusesLinksAddedAfterOpening(t *testing.T) {
	for _, which := range []string{"staged binary", "copy"} {
		t.Run(which, func(t *testing.T) {
			e := newEnv(t)
			e.stageApply("0.2.0", []byte("new"))
			orig := afterOpen
			afterOpen = func(temp string) {
				src := filepath.Join(e.spool, BinaryName)
				if which == "copy" {
					src = temp
				}
				if err := os.Link(src, filepath.Join(e.state, "second-name")); err != nil {
					t.Fatal(err)
				}
			}
			t.Cleanup(func() { afterOpen = orig })
			if err := e.h.Run(); err != nil {
				t.Fatal(err)
			}
			if r := e.result(); r.OK || !strings.Contains(r.Error, "more than one link") || len(e.replaced) != 0 {
				t.Errorf("result %+v, replaced %v", r, e.replaced)
			}
			if got := names(t, e.binDir); !slices.Equal(got, []string{"ovp-agent"}) {
				t.Errorf("install directory holds %v", got)
			}
		})
	}
}

// A failing Replace leaves no temporary file behind.
func TestApplyReplaceFailureCleansUp(t *testing.T) {
	e := newEnv(t)
	e.replaceErr = errors.New("the new binary does not run")
	e.stageApply("0.2.0", []byte("new"))
	if err := e.h.Run(); err != nil {
		t.Fatal(err)
	}
	if r := e.result(); r.OK || !strings.Contains(r.Error, "does not run") {
		t.Errorf("result = %+v", r)
	}
	if got := names(t, e.binDir); !slices.Equal(got, []string{"ovp-agent"}) {
		t.Errorf("install directory holds %v", got)
	}
}

// A helper killed by its start timeout leaves its temporary file; the next
// run removes it, and nothing else.
func TestRemovesStaleTemporaryFiles(t *testing.T) {
	e := newEnv(t)
	for _, n := range []string{".ovp-agent-upgrade-123", ".ovp-agent-upgrade-456", "ovp-agent.bak", "unrelated"} {
		os.WriteFile(filepath.Join(e.binDir, n), []byte("x"), 0o755)
	}
	if err := e.h.Run(); err != nil {
		t.Fatal(err)
	}
	if got := names(t, e.binDir); !slices.Equal(got, []string{"ovp-agent", "ovp-agent.bak", "unrelated"}) {
		t.Errorf("install directory holds %v", got)
	}
}

// Error texts end up in the agent's log and on the hub: they are cleaned
// and bounded.
func TestResultErrorIsCleaned(t *testing.T) {
	e := newEnv(t)
	e.h.Confirm = func() error { return errors.New("bad\x1b[31m " + strings.Repeat("y", 1000)) }
	e.request(Request{Action: ActionConfirm, ID: testID})
	if err := e.h.Run(); err != nil {
		t.Fatal(err)
	}
	r := e.result()
	if strings.ContainsRune(r.Error, 0x1b) || len(r.Error) > 256 {
		t.Errorf("error = %q", r.Error)
	}
}
