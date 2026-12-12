//go:build linux

package upgrade

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/tsix2019/omniviewplus/agent/upgradehelper"
	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
)

// Helper mode (Options.Helper; plan p2-07, D34). Under systemd the binary
// and /opt/ovp-agent belong to root, and the agent runs as the service user.
// It stages the verified download, the signed SHA256SUMS and its signature
// in the spool and writes a request; ovp-agent-upgrade.path starts the root
// helper, which checks everything again itself (package upgradehelper) and
// answers in the spool. Confirmations and rollbacks after the restart go
// the same way.

const helperSupported = true

const (
	helperPoll    = 250 * time.Millisecond
	helperTimeout = 2 * time.Minute

	actionConfirm  = string(upgradehelper.ActionConfirm)
	actionRollback = string(upgradehelper.ActionRollback)
)

var errHelperNeedsKey = errors.New("development build: the upgrade helper needs a release key")

var errHelperTimeout = errors.New(`the upgrade helper did not answer within 2 minutes; check "systemctl status ovp-agent-upgrade.path"`)

// applyViaHelper stages the upgrade in the spool and waits for the helper.
// It reports true once the helper has replaced the binary. sum is the
// digest from the signed SHA256SUMS; nil (a development build) is refused
// before anything is downloaded, because root installs what the helper is
// given.
func applyViaHelper(ctx context.Context, g *Upgrader, src, version string, size int64, sum []byte, u *ovpv1.Upgrade) (bool, error) {
	if sum == nil {
		return false, errHelperNeedsKey
	}
	spool := g.o.Helper
	// install creates the spool; make it again if the state directory was
	// emptied. Mode 0700: the helper refuses anything else.
	if err := os.Mkdir(spool, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
		return false, fmt.Errorf("create the upgrade spool: %w", err)
	}
	staged := []string{upgradehelper.BinaryName, upgradehelper.SumsName, upgradehelper.SigName}
	removeAll(spool, staged...)
	// download names its file after the base name it is given:
	// .ovp-agent-upgrade-<random>.new here.
	tmp, err := g.download(ctx, src, filepath.Join(spool, upgradehelper.BinaryName), size, sum)
	if err != nil {
		return false, err
	}
	err = os.Rename(tmp, filepath.Join(spool, upgradehelper.BinaryName))
	if err == nil {
		err = writeSpoolFile(spool, upgradehelper.SumsName, u.GetSums())
	}
	if err == nil {
		err = writeSpoolFile(spool, upgradehelper.SigName, u.GetSumsSig())
	}
	if err != nil {
		os.Remove(tmp)
		removeAll(spool, staged...)
		return false, fmt.Errorf("stage the upgrade: %w", err)
	}
	res, err := g.askHelper(ctx, upgradehelper.ActionApply, version)
	removeAll(spool, staged...) // the helper removes them too
	if errors.Is(err, errHelperTimeout) && g.pending() {
		// The helper finished just as the wait ended: the backup it made
		// shows that the binary was replaced (review A6-1).
		g.o.Log.Warn("the upgrade helper answered late, but the binary was replaced", "version", version)
		return true, nil
	}
	if err != nil {
		return false, err
	}
	if !res.OK && res.Error == upgradehelper.ErrTextPending {
		return helperPending(g)
	}
	if !res.OK {
		return false, fmt.Errorf("the upgrade helper refused: %s", res.Error)
	}
	return true, nil
}

// helperPending handles an apply while an upgrade awaits confirmation. In
// helper mode that means the helper replaced the binary while this process
// still runs the old one (an answer that came after the agent gave up):
// reporting true restarts the agent, so that Guard confirms or rolls back
// the new binary, instead of every later push being refused.
func helperPending(g *Upgrader) (bool, error) {
	g.o.Log.Warn("an upgrade awaits confirmation; restarting so that it is confirmed or rolled back")
	return true, nil
}

// helperAction asks the helper to confirm or roll back.
func helperAction(ctx context.Context, g *Upgrader, action string) error {
	res, err := g.askHelper(ctx, upgradehelper.Action(action), "")
	if err != nil {
		return err
	}
	if !res.OK {
		return fmt.Errorf("the upgrade helper refused to %s: %s", action, res.Error)
	}
	return nil
}

// askHelper writes a request and polls for the result that carries its ID,
// action and version, for at most helperTimeout. A result from an earlier
// request is removed first and ignored if one turns up later. When it gives
// up, it removes the request, so that the helper does not act on it later.
func (g *Upgrader) askHelper(ctx context.Context, action upgradehelper.Action, version string) (upgradehelper.Result, error) {
	spool := g.o.Helper
	req := upgradehelper.Request{Action: action, Version: version, ID: upgradehelper.NewRequestID()}
	removeAll(spool, upgradehelper.ResultName)
	if err := upgradehelper.WriteRequest(spool, req); err != nil {
		return upgradehelper.Result{}, fmt.Errorf("write the upgrade request: %w", err)
	}
	deadline := g.o.Clock.Now().Add(helperTimeout)
	for {
		res, ok, err := upgradehelper.ReadResult(spool)
		if err == nil && ok && res.ID == req.ID && res.Action == req.Action && res.Version == req.Version {
			removeAll(spool, upgradehelper.ResultName)
			return res, nil
		}
		if !g.o.Clock.Now().Before(deadline) {
			removeAll(spool, upgradehelper.RequestName)
			return upgradehelper.Result{}, errHelperTimeout
		}
		select {
		case <-g.o.Clock.After(helperPoll):
		case <-ctx.Done():
			removeAll(spool, upgradehelper.RequestName)
			return upgradehelper.Result{}, ctx.Err()
		}
	}
}

// writeSpoolFile writes data under a temporary name and renames it.
func writeSpoolFile(spool, name string, data []byte) error {
	f, err := os.CreateTemp(spool, "."+name+"-*")
	if err != nil {
		return err
	}
	_, werr := f.Write(data)
	if err := errors.Join(werr, f.Close()); err != nil {
		os.Remove(f.Name())
		return err
	}
	if err := os.Rename(f.Name(), filepath.Join(spool, name)); err != nil {
		os.Remove(f.Name())
		return err
	}
	return nil
}

func removeAll(dir string, names ...string) {
	for _, n := range names {
		os.Remove(filepath.Join(dir, n))
	}
}
