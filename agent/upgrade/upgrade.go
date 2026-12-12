// Package upgrade carries out hub-pushed upgrades of the agent binary and
// confirms or rolls them back after the restart (spec section 7.8).
package upgrade

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"time"

	"github.com/tsix2019/omniviewplus/internal/clock"
	"github.com/tsix2019/omniviewplus/internal/ghrelease"
	"github.com/tsix2019/omniviewplus/internal/selfupdate"
	"github.com/tsix2019/omniviewplus/internal/semver"
	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
	"github.com/tsix2019/omniviewplus/proto/validate"
)

// ConfirmWindow is how long a freshly upgraded agent may take to be welcomed
// by the hub before it rolls back.
const ConfirmWindow = 60 * time.Second

const (
	installBinary   = "binary"
	errManaged      = "managed install" // exact text required by the spec
	maxBinaryBytes  = 64 << 20
	downloadTimeout = 10 * time.Minute
	maxErrorLen     = 256
)

// Options configures an Upgrader.
type Options struct {
	HubURL         string
	HTTPClient     *http.Client
	InstallType    string
	UpdateCheck    bool
	CurrentVersion string
	Clock          clock.Clock
	Log            *slog.Logger
	Exit           func(code int)
	// Helper is the spool of the root upgrade helper (systemd installs with
	// a root-owned binary, plan p2-07 D34): upgrades, confirmations and
	// rollbacks are handed to it instead of done in place. Empty means
	// the phase 1 behaviour. Only Linux supports it.
	Helper string
}

// Upgrader handles Upgrade messages and the post-restart confirmation.
type Upgrader struct {
	o    Options
	hub  *url.URL
	busy atomic.Bool

	warnedNoKey atomic.Bool // the sha256-only warning of development builds was logged

	// Seams for tests; New points them at internal/selfupdate.
	executable func() (string, error)
	replace    func(newPath, wantVersion string) error
	pending    func() bool
	confirm    func() error
	rollback   func() error

	// The platform the file name must be for, in release file name terms
	// (arm is armv7); New sets the running one.
	goos, goarch string
}

// New returns an Upgrader for the given hub.
func New(o Options) (*Upgrader, error) {
	hub, err := url.Parse(o.HubURL)
	if err != nil || hub.Host == "" || (hub.Scheme != "http" && hub.Scheme != "https") {
		return nil, fmt.Errorf("upgrade: bad hub URL %q", o.HubURL)
	}
	client := http.DefaultClient
	if o.HTTPClient != nil {
		client = o.HTTPClient
	}
	// Copy the client so redirects can be pinned to the hub without mutating the caller's.
	pinned := *client
	pinned.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if req.URL.Scheme != hub.Scheme || !strings.EqualFold(req.URL.Host, hub.Host) {
			return errors.New("download redirected away from the hub")
		}
		if len(via) >= 5 {
			return errors.New("too many redirects")
		}
		return nil
	}
	o.HTTPClient = &pinned
	if o.Clock == nil {
		o.Clock = clock.Real()
	}
	if o.Log == nil {
		o.Log = slog.Default()
	}
	if o.Exit == nil {
		o.Exit = os.Exit
	}
	if o.Helper != "" && !helperSupported {
		return nil, errors.New("upgrade: the upgrade helper is only supported on Linux")
	}
	return &Upgrader{
		o:          o,
		hub:        hub,
		executable: selfupdate.Executable,
		replace:    selfupdate.Replace,
		pending:    selfupdate.Pending,
		confirm:    selfupdate.Confirm,
		rollback:   selfupdate.Rollback,
		goos:       runtime.GOOS,
		goarch:     ghrelease.ArchName(runtime.GOARCH),
	}, nil
}

// Handle carries out an Upgrade message. It returns the UpgradeResult to
// send back, or nil when the binary was replaced and Exit was called.
func (g *Upgrader) Handle(ctx context.Context, u *ovpv1.Upgrade) *ovpv1.UpgradeResult {
	res := &ovpv1.UpgradeResult{Version: u.GetVersion()}
	if !g.busy.CompareAndSwap(false, true) {
		res.Error = "another upgrade is in progress"
		return res
	}
	defer g.busy.Store(false)

	replaced, err := g.apply(ctx, u)
	if err != nil {
		g.o.Log.Warn("upgrade refused or failed", "version", u.GetVersion(), "err", err)
		res.Error = validate.CleanString(err.Error(), maxErrorLen)
		return res
	}
	if !replaced {
		res.Ok = true
		return res
	}
	g.o.Log.Info("upgraded; exiting so the service manager restarts the new binary", "version", u.GetVersion())
	g.o.Exit(selfupdate.ExitRestart)
	return nil
}

// apply reports whether the binary was replaced (false with a nil error
// means the agent already runs the requested version).
func (g *Upgrader) apply(ctx context.Context, u *ovpv1.Upgrade) (bool, error) {
	if g.o.InstallType != installBinary || !g.o.UpdateCheck {
		return false, errors.New(errManaged)
	}
	if g.pending() {
		if helperSupported && g.o.Helper != "" {
			return helperPending(g)
		}
		return false, errors.New("a previous upgrade is still awaiting confirmation")
	}
	want := u.GetVersion()
	if !semver.Valid(want) {
		return false, fmt.Errorf("invalid target version %q", want)
	}
	switch semver.Compare(want, g.o.CurrentVersion) {
	case 0:
		return false, nil
	case -1:
		return false, fmt.Errorf("refusing to downgrade from %s to %s", g.o.CurrentVersion, want)
	}
	sum, err := hex.DecodeString(u.GetSha256())
	if err != nil || len(sum) != sha256.Size {
		return false, errors.New("invalid sha256 in the upgrade request")
	}
	size := u.GetSize()
	if size == 0 || size > maxBinaryBytes {
		return false, fmt.Errorf("invalid size %d in the upgrade request", size)
	}
	src, name, err := g.resolve(u.GetUrl(), want)
	if err != nil {
		return false, err
	}
	// Before anything is downloaded: a release build accepts only the digest
	// of the signed SHA256SUMS (see signed.go).
	signed, err := signedDigest(u, name)
	if err != nil {
		return false, err
	}
	if helperSupported && g.o.Helper != "" {
		return applyViaHelper(ctx, g, src, want, int64(size), signed, u)
	}
	if signed != nil {
		sum = signed
	} else if !g.warnedNoKey.Swap(true) {
		g.o.Log.Warn("development build without a release key: pushed upgrades are checked against the hub's sha256 only")
	}
	exe, err := g.executable()
	if err != nil {
		return false, fmt.Errorf("locate executable: %w", err)
	}

	tmp, err := g.download(ctx, src, exe, int64(size), sum)
	if err != nil {
		return false, err
	}
	if err := g.replace(tmp, want); err != nil {
		os.Remove(tmp)
		return false, err
	}
	return true, nil
}

// resolve turns Upgrade.url into the address to download from. Only the
// file name is taken from the URL, which must be <anything>/dl/<name>: the
// hub announces its public_url, which the agent may not be configured with
// (a LAN address, docker-compose). The download always goes to <hub>/dl/<name>
// on the hub this agent is configured for, and name must be the agent file
// for the target version, which resolve also returns.
func (g *Upgrader) resolve(raw, version string) (src, name string, err error) {
	ref, err := url.Parse(raw)
	if err != nil || raw == "" {
		return "", "", errors.New("invalid download URL")
	}
	dir, name := path.Split(ref.Path)
	if name == "" || (dir != "/dl/" && !strings.HasSuffix(dir, "/dl/")) {
		return "", "", errors.New("download URL is not under /dl/")
	}
	// The version must match exactly: semver.Compare ignores build metadata, so
	// 0.2.0+a and 0.2.0+b would pass it. The file must also be for this platform.
	v, goos, arch, ok := ghrelease.ParseAgentFileName(name)
	if !ok || v != version || goos != g.goos || arch != g.goarch {
		return "", "", fmt.Errorf("download URL has no agent file name for %s on %s/%s", version, g.goos, g.goarch)
	}
	u := *g.hub
	u.Path = strings.TrimRight(u.Path, "/") + "/dl/" + name
	u.RawPath, u.RawQuery, u.Fragment, u.ForceQuery = "", "", "", false
	return u.String(), name, nil
}

// download fetches src into a temporary file next to exe (so the later
// rename stays on one filesystem) and verifies its size and SHA-256. In
// helper mode exe is a name in the spool instead.
func (g *Upgrader) download(ctx context.Context, src, exe string, size int64, sum []byte) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, downloadTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, src, nil)
	if err != nil {
		return "", err
	}
	resp, err := g.o.HTTPClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("download: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("download: the hub answered %d", resp.StatusCode)
	}

	// Keep the extension: Windows only runs files named *.exe.
	f, err := os.CreateTemp(filepath.Dir(exe), ".ovp-agent-upgrade-*"+filepath.Ext(exe))
	if err != nil {
		return "", fmt.Errorf("cannot write next to the binary: %w", err)
	}
	tmp := f.Name()
	ok := false
	defer func() {
		if !ok {
			os.Remove(tmp)
		}
	}()

	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, h), io.LimitReader(resp.Body, size+1))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return "", fmt.Errorf("download: %w", err)
	}
	if n != size {
		return "", fmt.Errorf("size mismatch: expected %d bytes, got %d", size, n)
	}
	if subtle.ConstantTimeCompare(h.Sum(nil), sum) != 1 {
		return "", errors.New("sha256 mismatch")
	}
	ok = true
	return tmp, nil
}

// Guard completes a pending upgrade; see the package documentation of
// ConfirmWindow. It blocks for at most ConfirmWindow.
func (g *Upgrader) Guard(ctx context.Context, welcomed <-chan struct{}) bool {
	if !g.pending() {
		return false
	}
	g.o.Log.Info("running a freshly upgraded binary; waiting for the hub to accept it", "window", ConfirmWindow)
	select {
	case <-welcomed:
		confirm := g.confirm
		if helperSupported && g.o.Helper != "" {
			confirm = func() error { return helperAction(ctx, g, actionConfirm) }
		}
		if err := confirm(); err != nil {
			g.o.Log.Warn("could not remove the backup of the previous binary", "err", err)
		}
		return true
	case <-g.o.Clock.After(ConfirmWindow):
		g.o.Log.Error("the hub did not accept the new binary in time; rolling back")
		if err := g.rollBack(ctx); err != nil {
			g.o.Log.Error("rollback failed", "err", err)
		}
		g.o.Exit(selfupdate.ExitRolledBack)
		return false
	case <-ctx.Done():
		return false // keep the backup; the next start waits again
	}
}

// rollBack puts the previous binary back, through the helper in helper mode.
func (g *Upgrader) rollBack(ctx context.Context) error {
	if helperSupported && g.o.Helper != "" {
		return helperAction(ctx, g, actionRollback)
	}
	return g.rollback()
}

// RollBackFailedStart is for "ovp-agent run" when it cannot start with its
// configuration. Right after an upgrade (the previous binary is kept as a
// backup until Guard confirms the new one), that means the new version
// refuses a setting that the previous one ran with. The new binary exits
// before Guard runs, so without this the service manager would restart it
// again and again and the backup would never be used. It restores the
// previous binary and reports true; the caller then exits with
// selfupdate.ExitRolledBack so that the service manager starts it. It reports
// false, and changes nothing, when no upgrade is pending. helper is
// Options.Helper.
func RollBackFailedStart(ctx context.Context, helper string, log *slog.Logger) bool {
	g := &Upgrader{
		o:        Options{Helper: helper, Clock: clock.Real(), Log: log},
		pending:  selfupdate.Pending,
		rollback: selfupdate.Rollback,
	}
	return g.rollBackFailedStart(ctx)
}

func (g *Upgrader) rollBackFailedStart(ctx context.Context) bool {
	if !g.pending() {
		return false
	}
	g.o.Log.Error("this freshly upgraded binary cannot start with the current configuration; restoring the previous binary")
	if err := g.rollBack(ctx); err != nil {
		g.o.Log.Error("rollback failed", "err", err)
		return false
	}
	return true
}
