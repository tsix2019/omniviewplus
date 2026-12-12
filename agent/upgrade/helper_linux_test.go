//go:build linux

package upgrade

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/agent/upgradehelper"
	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
)

// newHelperFixture is newFixture in helper mode, with a spool as install
// creates it.
func newHelperFixture(t *testing.T) (*fixture, string) {
	t.Helper()
	spool := filepath.Join(t.TempDir(), "upgrade")
	if err := os.Mkdir(spool, 0o700); err != nil {
		t.Fatal(err)
	}
	f := newFixture(t, func(o *Options) { o.Helper = spool })
	f.g.replace = func(string, string) error {
		t.Error("helper mode replaced the binary itself")
		return nil
	}
	return f, spool
}

func spoolNames(t *testing.T, spool string) []string {
	t.Helper()
	entries, err := os.ReadDir(spool)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		out = append(out, e.Name())
	}
	return out
}

func readRequest(t *testing.T, spool string) upgradehelper.Request {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(spool, upgradehelper.RequestName))
	if err != nil {
		t.Fatalf("no request: %v", err)
	}
	var r upgradehelper.Request
	if err := json.Unmarshal(b, &r); err != nil {
		t.Fatal(err)
	}
	return r
}

// answer plays the helper: once the agent waits (waiters pending fake
// timers), it reads the request, writes res for it (with the request's ID
// unless res has one) and lets the agent poll again. The real helper removes
// the request and the staged files.
func answer(t *testing.T, f *fixture, spool string, waiters int, res upgradehelper.Result) upgradehelper.Request {
	t.Helper()
	f.clk.BlockUntil(waiters)
	req := readRequest(t, spool)
	if res.ID == "" {
		res.ID = req.ID
	}
	for _, n := range []string{upgradehelper.RequestName, upgradehelper.BinaryName, upgradehelper.SumsName, upgradehelper.SigName} {
		os.Remove(filepath.Join(spool, n))
	}
	b, _ := json.Marshal(res)
	if err := os.WriteFile(filepath.Join(spool, upgradehelper.ResultName), b, 0o644); err != nil {
		t.Fatal(err)
	}
	f.clk.Advance(helperPoll)
	return req
}

func handleAsync(f *fixture, u *ovpv1.Upgrade) <-chan *ovpv1.UpgradeResult {
	done := make(chan *ovpv1.UpgradeResult, 1)
	go func() { done <- f.g.Handle(context.Background(), u) }()
	return done
}

func waitHandled(t *testing.T, done <-chan *ovpv1.UpgradeResult) *ovpv1.UpgradeResult {
	t.Helper()
	select {
	case res := <-done:
		return res
	case <-time.After(10 * time.Second):
		t.Fatal("Handle did not return")
		return nil
	}
}

func TestHelperModeStagesAndWaits(t *testing.T) {
	f, spool := newHelperFixture(t)
	f.useReleaseKey()
	u := f.msg("0.2.0")
	done := handleAsync(f, u)

	f.clk.BlockUntil(1)
	if got := spoolNames(t, spool); !slices.Equal(got, []string{upgradehelper.SumsName, upgradehelper.SigName, upgradehelper.BinaryName, upgradehelper.RequestName}) {
		t.Errorf("spool holds %v", got)
	}
	for name, want := range map[string][]byte{upgradehelper.BinaryName: f.payload, upgradehelper.SumsName: u.Sums, upgradehelper.SigName: u.SumsSig} {
		if b, err := os.ReadFile(filepath.Join(spool, name)); err != nil || !bytes.Equal(b, want) {
			t.Errorf("%s = %q, %v", name, b, err)
		}
	}
	req := answer(t, f, spool, 1, upgradehelper.Result{Action: upgradehelper.ActionApply, Version: "0.2.0", OK: true})
	if req.Action != upgradehelper.ActionApply || req.Version != "0.2.0" || !regexp.MustCompile(`^[0-9a-f]{16}$`).MatchString(req.ID) {
		t.Errorf("request = %+v", req)
	}
	if res := waitHandled(t, done); res != nil {
		t.Fatalf("Handle = %v, want nil after a replacement", res)
	}
	if code := <-f.exits; code != 10 {
		t.Errorf("Exit(%d), want 10", code)
	}
	if left := f.leftovers(); len(left) != 0 {
		t.Errorf("helper mode wrote next to the binary: %v", left)
	}
}

func TestHelperModeReportsHelperError(t *testing.T) {
	f, spool := newHelperFixture(t)
	f.useReleaseKey()
	done := handleAsync(f, f.msg("0.2.0"))
	answer(t, f, spool, 1, upgradehelper.Result{Action: upgradehelper.ActionApply, Version: "0.2.0", Error: "signature check failed: forged"})
	res := waitHandled(t, done)
	if res == nil || res.Ok || !strings.Contains(res.Error, "signature check failed: forged") {
		t.Errorf("Handle = %v", res)
	}
	f.wantNoExit()
}

func TestHelperModeTimeout(t *testing.T) {
	f, spool := newHelperFixture(t)
	f.useReleaseKey()
	done := handleAsync(f, f.msg("0.2.0"))
	f.clk.BlockUntil(1)
	f.clk.Advance(helperTimeout)
	res := waitHandled(t, done)
	if res == nil || res.Ok || !strings.Contains(res.Error, `systemctl status ovp-agent-upgrade.path`) {
		t.Errorf("Handle = %v", res)
	}
	if got := spoolNames(t, spool); len(got) != 0 {
		t.Errorf("the agent left %v in the spool", got)
	}
	f.wantNoExit()
}

// When the helper finished just as the agent gave up, the binary was
// replaced: the agent must restart rather than report a failure (A6-1).
func TestHelperModeTimeoutAfterReplacement(t *testing.T) {
	f, _ := newHelperFixture(t)
	f.useReleaseKey()
	done := handleAsync(f, f.msg("0.2.0"))
	f.clk.BlockUntil(1)
	f.pending = true // the helper's Replace made the backup
	f.clk.Advance(helperTimeout)
	if res := waitHandled(t, done); res != nil {
		t.Fatalf("Handle = %v, want nil", res)
	}
	if code := <-f.exits; code != 10 {
		t.Errorf("Exit(%d), want 10", code)
	}
}

// Only the answer to this request counts: an older result is removed before
// the request is written, and one that appears later with another ID is
// ignored.
func TestHelperModeIgnoresStaleResult(t *testing.T) {
	f, spool := newHelperFixture(t)
	f.useReleaseKey()
	stale, _ := json.Marshal(upgradehelper.Result{Action: upgradehelper.ActionApply, Version: "0.2.0", ID: "ffffffffffffffff", OK: true})
	if err := os.WriteFile(filepath.Join(spool, upgradehelper.ResultName), stale, 0o644); err != nil {
		t.Fatal(err)
	}
	done := handleAsync(f, f.msg("0.2.0"))
	f.clk.BlockUntil(1)
	if _, err := os.Stat(filepath.Join(spool, upgradehelper.ResultName)); !os.IsNotExist(err) {
		t.Errorf("the old result was not removed before the request: %v", err)
	}
	// A late answer to another request, then one for another version.
	os.WriteFile(filepath.Join(spool, upgradehelper.ResultName), stale, 0o644)
	f.clk.Advance(helperPoll)
	req := readRequest(t, spool)
	f.clk.BlockUntil(1)
	wrong, _ := json.Marshal(upgradehelper.Result{Action: upgradehelper.ActionApply, Version: "0.3.0", ID: req.ID, OK: true})
	os.WriteFile(filepath.Join(spool, upgradehelper.ResultName), wrong, 0o644)
	f.clk.Advance(helperPoll)
	select {
	case res := <-done:
		t.Fatalf("Handle took a stale result: %v", res)
	default:
	}
	f.wantNoExit()
	answer(t, f, spool, 1, upgradehelper.Result{Action: upgradehelper.ActionApply, Version: "0.2.0", Error: "refused"})
	if res := waitHandled(t, done); res == nil || res.Ok || !strings.Contains(res.Error, "refused") {
		t.Errorf("Handle = %v", res)
	}
}

// In helper mode a pending upgrade means the helper replaced the binary
// while this process still runs the old one (a late answer): the agent
// restarts so that Guard confirms or rolls back, instead of refusing every
// push (fix round 1, Minor 3).
func TestHelperModePendingRestarts(t *testing.T) {
	f, spool := newHelperFixture(t)
	f.useReleaseKey()
	f.pending = true
	if res := f.g.Handle(context.Background(), f.msg("0.2.0")); res != nil {
		t.Fatalf("Handle = %v, want nil and a restart", res)
	}
	if code := <-f.exits; code != 10 {
		t.Errorf("Exit(%d), want 10", code)
	}
	if f.hits.Load() != 0 {
		t.Error("the binary was downloaded")
	}
	if got := spoolNames(t, spool); len(got) != 0 {
		t.Errorf("spool holds %v", got)
	}
}

// The same when it is the helper that finds the pending upgrade.
func TestHelperModeHelperSaysPendingRestarts(t *testing.T) {
	f, spool := newHelperFixture(t)
	f.useReleaseKey()
	done := handleAsync(f, f.msg("0.2.0"))
	answer(t, f, spool, 1, upgradehelper.Result{Action: upgradehelper.ActionApply, Version: "0.2.0", Error: upgradehelper.ErrTextPending})
	if res := waitHandled(t, done); res != nil {
		t.Fatalf("Handle = %v, want nil and a restart", res)
	}
	if code := <-f.exits; code != 10 {
		t.Errorf("Exit(%d), want 10", code)
	}
}

// Helper mode has no development fallback: without the release key nothing
// is downloaded or staged.
func TestHelperModeNeedsReleaseKey(t *testing.T) {
	f, spool := newHelperFixture(t)
	res := f.g.Handle(context.Background(), f.msg("0.2.0"))
	if res == nil || res.Ok || !strings.Contains(res.Error, "development build: the upgrade helper needs a release key") {
		t.Errorf("Handle = %v", res)
	}
	if f.hits.Load() != 0 {
		t.Error("the binary was downloaded")
	}
	if got := spoolNames(t, spool); len(got) != 0 {
		t.Errorf("spool holds %v", got)
	}
}

func TestGuardConfirmsViaHelper(t *testing.T) {
	f, spool := newHelperFixture(t)
	f.pending = true
	welcomed := make(chan struct{})
	close(welcomed)
	done := make(chan bool, 1)
	go func() { done <- f.g.Guard(context.Background(), welcomed) }()
	// Guard's own 60 s timer plus the helper poll.
	req := answer(t, f, spool, 2, upgradehelper.Result{Action: upgradehelper.ActionConfirm, OK: true})
	if req.Action != upgradehelper.ActionConfirm || req.Version != "" {
		t.Errorf("request = %+v", req)
	}
	select {
	case ok := <-done:
		if !ok {
			t.Error("Guard = false, want true")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Guard did not return")
	}
	if f.confirmed.Load() != 0 {
		t.Error("helper mode confirmed by itself")
	}
	f.wantNoExit()
}

func TestRollBackFailedStartViaHelper(t *testing.T) {
	f, spool := newHelperFixture(t)
	f.pending = true
	done := make(chan bool, 1)
	go func() { done <- f.g.rollBackFailedStart(context.Background()) }()
	f.clk.BlockUntil(1) // the helper poll
	if req := readRequest(t, spool); req.Action != upgradehelper.ActionRollback || req.Version != "" {
		t.Errorf("request = %+v", req)
	}
	answer(t, f, spool, 1, upgradehelper.Result{Action: upgradehelper.ActionRollback, OK: true})
	select {
	case ok := <-done:
		if !ok {
			t.Error("rollBackFailedStart = false after the helper rolled back")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("rollBackFailedStart did not return")
	}
	if f.rolledBack.Load() != 0 {
		t.Error("helper mode rolled back by itself")
	}
	f.wantNoExit()
}

func TestRollBackFailedStartViaHelperRefused(t *testing.T) {
	f, spool := newHelperFixture(t)
	f.pending = true
	done := make(chan bool, 1)
	go func() { done <- f.g.rollBackFailedStart(context.Background()) }()
	answer(t, f, spool, 1, upgradehelper.Result{Action: upgradehelper.ActionRollback, Error: "nothing to roll back"})
	select {
	case ok := <-done:
		if ok {
			t.Error("rollBackFailedStart = true although the helper refused")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("rollBackFailedStart did not return")
	}
}

func TestGuardRollsBackViaHelper(t *testing.T) {
	f, spool := newHelperFixture(t)
	f.pending = true
	done := make(chan bool, 1)
	go func() { done <- f.g.Guard(context.Background(), make(chan struct{})) }()
	f.clk.BlockUntil(1)
	f.clk.Advance(ConfirmWindow)
	f.clk.BlockUntil(1) // the helper poll
	if req := readRequest(t, spool); req.Action != upgradehelper.ActionRollback || req.Version != "" {
		t.Errorf("request = %+v", req)
	}
	f.wantNoExit() // Exit(11) comes after the helper's answer
	answer(t, f, spool, 1, upgradehelper.Result{Action: upgradehelper.ActionRollback, OK: true})
	select {
	case code := <-f.exits:
		if code != 11 {
			t.Errorf("Exit(%d), want 11", code)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("no Exit after the rollback")
	}
	if ok := <-done; ok {
		t.Error("Guard = true after a rollback")
	}
	if f.rolledBack.Load() != 0 {
		t.Error("helper mode rolled back by itself")
	}
}
