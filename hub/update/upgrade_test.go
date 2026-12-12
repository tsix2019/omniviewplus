package update

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/hub/store"
	"github.com/tsix2019/omniviewplus/internal/clock"
	"github.com/tsix2019/omniviewplus/internal/ghrelease"
	"github.com/tsix2019/omniviewplus/internal/ghrelease/ghtest"
	ovpv1 "github.com/tsix2019/omniviewplus/proto/ovp/v1"
)

type fakeDevices struct {
	dev  *store.Device
	caps []string
}

func (f *fakeDevices) GetDevice(_ context.Context, id int64) (*store.Device, error) {
	if f.dev == nil || f.dev.ID != id {
		return nil, store.ErrNotFound
	}
	return f.dev, nil
}

func (f *fakeDevices) DeviceCapabilities(_ context.Context, id int64) ([]string, error) {
	if f.dev == nil || f.dev.ID != id {
		return nil, store.ErrNotFound
	}
	return append([]string{}, f.caps...), nil
}

type fakeAgents struct {
	online bool
	refuse bool // SendUpgrade reports false, as if the connection just dropped
	sent   []*ovpv1.Upgrade
}

func (f *fakeAgents) Online(int64) bool { return f.online }
func (f *fakeAgents) SendUpgrade(_ int64, u *ovpv1.Upgrade) bool {
	if f.refuse {
		return false
	}
	f.sent = append(f.sent, u)
	return true
}
func (f *fakeAgents) OnUpgradeResult(func(int64, *ovpv1.UpgradeResult)) {}

type upgradeEnv struct {
	svc      *Service
	gh       *ghtest.Server
	agents   *fakeAgents
	dev      *store.Device
	devices  *fakeDevices
	settings *memSettings
	clock    *clock.Fake
}

// newUpgradeEnv builds a hub at version 0.1.0 whose repository holds agent
// 0.1.0 and 0.2.0 for linux/amd64 and 0.2.0 for linux/armv7, with one online
// linux/amd64 device running agent 0.1.0.
func newUpgradeEnv(t *testing.T, enabled bool, publicURL string) *upgradeEnv {
	t.Helper()
	gh := ghtest.New(t, testRepo)
	repo := openRepo(t, map[string]string{
		"ovp-agent_0.1.0_linux_amd64": "agent-0.1.0",
		"ovp-agent_0.2.0_linux_amd64": "agent-0.2.0",
		"ovp-agent_0.2.0_linux_armv7": "agent-0.2.0-armv7",
	})
	e := &upgradeEnv{
		gh:       gh,
		agents:   &fakeAgents{online: true},
		dev:      &store.Device{ID: 7, Name: "web-1", OS: "linux", Arch: "amd64", AgentVersion: "0.1.0", InstallType: "binary"},
		settings: newMemSettings(),
		clock:    clock.NewFake(t0),
	}
	e.devices = &fakeDevices{dev: e.dev}
	e.svc = New(Options{
		Settings: e.settings, Devices: e.devices, Agents: e.agents,
		Clock: e.clock, Repo: repo, Enabled: enabled, Version: "0.1.0", PublicURL: publicURL,
		GitHub: &ghrelease.Client{Repo: testRepo, HTTP: gh.Client()},
	})
	return e
}

func wantOpError(t *testing.T, err error, status int, code string) {
	t.Helper()
	var op *OpError
	if !errors.As(err, &op) {
		t.Fatalf("got %v (%T), want *OpError %d %s", err, err, status, code)
	}
	if op.Status != status || op.Code != code {
		t.Fatalf("got %d %s (%s), want %d %s", op.Status, op.Code, op.Message, status, code)
	}
}

func TestUpgradeSendsBundledVersion(t *testing.T) {
	e := newUpgradeEnv(t, true, "https://mon.example.com/")
	out, err := e.svc.Upgrade(context.Background(), 7, "0.2.0")
	if err != nil {
		t.Fatal(err)
	}
	if out != (UpgradeOutcome{DeviceID: 7, FromVersion: "0.1.0", Version: "0.2.0"}) {
		t.Errorf("outcome = %+v", out)
	}
	if len(e.agents.sent) != 1 {
		t.Fatalf("sent %d upgrades, want 1", len(e.agents.sent))
	}
	u := e.agents.sent[0]
	f, _ := e.svc.repo.Lookup("0.2.0", "linux", "amd64")
	if u.GetVersion() != "0.2.0" || u.GetSha256() != f.SHA256 || u.GetSize() != uint64(f.Size) {
		t.Errorf("upgrade = %v", u)
	}
	if u.GetUrl() != "https://mon.example.com/dl/ovp-agent_0.2.0_linux_amd64" {
		t.Errorf("url = %q", u.GetUrl())
	}
}

func TestUpgradeURLIsRelativeWithoutPublicURL(t *testing.T) {
	e := newUpgradeEnv(t, true, "")
	if _, err := e.svc.Upgrade(context.Background(), 7, "v0.2.0"); err != nil { // "v" prefix is tolerated
		t.Fatal(err)
	}
	if got := e.agents.sent[0].GetUrl(); got != "/dl/ovp-agent_0.2.0_linux_amd64" {
		t.Errorf("url = %q", got)
	}
}

func TestUpgradeDefaultsToNewestAvailable(t *testing.T) {
	e := newUpgradeEnv(t, true, "")
	out, err := e.svc.Upgrade(context.Background(), 7, "")
	if err != nil || out.Version != "0.2.0" {
		t.Fatalf("outcome = %+v, %v", out, err)
	}
}

func TestUpgradeMapsArmToArmv7(t *testing.T) {
	e := newUpgradeEnv(t, true, "")
	e.dev.Arch = "arm" // Hello.arch is GOARCH
	if _, err := e.svc.Upgrade(context.Background(), 7, "0.2.0"); err != nil {
		t.Fatal(err)
	}
	if got := e.agents.sent[0].GetUrl(); got != "/dl/ovp-agent_0.2.0_linux_armv7" {
		t.Errorf("url = %q", got)
	}
}

func TestUpgradeRefusals(t *testing.T) {
	cases := []struct {
		name    string
		mutate  func(e *upgradeEnv)
		id      int64
		version string
		status  int
		code    string
	}{
		{"unknown device", nil, 99, "0.2.0", http.StatusNotFound, "not_found"},
		{"docker install", func(e *upgradeEnv) { e.dev.InstallType = "docker" }, 7, "0.2.0", http.StatusConflict, "managed_install"},
		{"offline", func(e *upgradeEnv) { e.agents.online = false }, 7, "0.2.0", http.StatusConflict, "device_offline"},
		{"dropped while sending", func(e *upgradeEnv) { e.agents.refuse = true }, 7, "0.2.0", http.StatusConflict, "device_offline"},
		{"garbage version", nil, 7, "latest", http.StatusBadRequest, "invalid_version"},
		{"older than the hub", nil, 7, "0.0.9", http.StatusBadRequest, "invalid_version"},
		{"same version", nil, 7, "0.1.0", http.StatusConflict, "already_up_to_date"},
		{"downgrade", func(e *upgradeEnv) { e.dev.AgentVersion = "0.3.0" }, 7, "0.2.0", http.StatusConflict, "already_up_to_date"},
		{"nothing newer", func(e *upgradeEnv) { e.dev.AgentVersion = "0.2.0" }, 7, "", http.StatusConflict, "already_up_to_date"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := newUpgradeEnv(t, true, "")
			if tc.mutate != nil {
				tc.mutate(e)
			}
			_, err := e.svc.Upgrade(context.Background(), tc.id, tc.version)
			wantOpError(t, err, tc.status, tc.code)
			if len(e.agents.sent) != 0 {
				t.Errorf("an upgrade was sent despite the refusal")
			}
		})
	}
}

// publishAgent publishes a release of version with the linux/amd64 agent, as
// releases since p2-07 are made (see publishSigned).
func publishAgent(gh *ghtest.Server, version string) { publishSigned(gh, version) }

// publishArchiveOnly publishes a release as made before p2-07: SHA256SUMS
// lists only the archive, not the uncompressed agent.
func publishArchiveOnly(gh *ghtest.Server, version string) {
	gh.Publish(version, map[string][]byte{
		"ovp-agent_" + version + "_linux_amd64.tar.gz": ghtest.TarGz(map[string][]byte{"ovp-agent": []byte("agent-" + version)}),
	})
}

func TestUpgradeFetchesFromGitHubOnDemand(t *testing.T) {
	e := newUpgradeEnv(t, true, "")
	publishAgent(e.gh, "0.3.0")
	out, err := e.svc.Upgrade(context.Background(), 7, "0.3.0")
	if err != nil || out.Version != "0.3.0" {
		t.Fatalf("outcome = %+v, %v", out, err)
	}
	f, ok := e.svc.repo.Lookup("0.3.0", "linux", "amd64")
	if !ok || e.agents.sent[0].GetSha256() != f.SHA256 {
		t.Errorf("fetched file not stored or wrong hash sent: %+v", f)
	}
}

func TestUpgradeDefaultUsesLatestKnownRelease(t *testing.T) {
	e := newUpgradeEnv(t, true, "")
	publishAgent(e.gh, "0.3.0")
	e.settings.SetSetting(context.Background(), KeyLatest, "0.3.0") // a previous check saw 0.3.0
	out, err := e.svc.Upgrade(context.Background(), 7, "")
	if err != nil || out.Version != "0.3.0" {
		t.Fatalf("outcome = %+v, %v", out, err)
	}
}

func TestUpgradeUnavailableVersion(t *testing.T) {
	e := newUpgradeEnv(t, true, "")
	publishAgent(e.gh, "0.3.0")
	_, err := e.svc.Upgrade(context.Background(), 7, "0.2.5") // GitHub's latest is 0.3.0, not 0.2.5
	wantOpError(t, err, http.StatusNotFound, "agent_unavailable")
}

func TestUpgradeNeverContactsGitHubWhenChecksDisabled(t *testing.T) {
	e := newUpgradeEnv(t, false, "")
	publishAgent(e.gh, "0.3.0")
	_, err := e.svc.Upgrade(context.Background(), 7, "0.3.0")
	wantOpError(t, err, http.StatusNotFound, "agent_unavailable")
	if n := len(e.gh.Requests()); n != 0 {
		t.Errorf("%d requests sent although update checks are disabled", n)
	}
	// Bundled versions still work offline.
	if _, err := e.svc.Upgrade(context.Background(), 7, "0.2.0"); err != nil {
		t.Errorf("bundled upgrade failed: %v", err)
	}
}

func TestUpgradeRejectsTamperedDownload(t *testing.T) {
	e := newUpgradeEnv(t, true, "")
	publishAgent(e.gh, "0.3.0")
	e.gh.Replace("ovp-agent_0.3.0_linux_amd64.tar.gz", ghtest.TarGz(map[string][]byte{"ovp-agent": []byte("evil")}))
	_, err := e.svc.Upgrade(context.Background(), 7, "0.3.0")
	wantOpError(t, err, http.StatusBadGateway, "download_failed")
	if len(e.agents.sent) != 0 {
		t.Error("a tampered agent must never be pushed")
	}
	if _, ok := e.svc.repo.Lookup("0.3.0", "linux", "amd64"); ok {
		t.Error("a tampered agent must never be stored")
	}
}

func TestUpgradeGitHubDown(t *testing.T) {
	e := newUpgradeEnv(t, true, "")
	e.gh.SetAPIStatus(http.StatusServiceUnavailable)
	_, err := e.svc.Upgrade(context.Background(), 7, "0.3.0")
	wantOpError(t, err, http.StatusBadGateway, "download_failed")
}

// addAgents imports extra agent binaries into the environment's repository.
func addAgents(t *testing.T, e *upgradeEnv, files map[string]string) {
	t.Helper()
	if _, err := e.svc.repo.Import(bundle(t, files)); err != nil {
		t.Fatal(err)
	}
}

func TestUpgradeUnsupportedPlatform(t *testing.T) {
	for _, p := range [][2]string{
		{"plan9", "amd64"},
		{"linux", "sparc64"},
		{"linux", "../../amd64"},
		{"../linux", "amd64"},
		{"linux/amd64", ""},
		{"", ""},
	} {
		e := newUpgradeEnv(t, true, "")
		publishAgent(e.gh, "0.3.0")
		e.dev.OS, e.dev.Arch = p[0], p[1]
		for _, v := range []string{"", "0.2.0", "0.3.0"} {
			_, err := e.svc.Upgrade(context.Background(), 7, v)
			wantOpError(t, err, http.StatusNotFound, "agent_unavailable")
		}
		if n := len(e.gh.Requests()); n != 0 {
			t.Errorf("%q/%q: %d GitHub requests for an unsupported platform", p[0], p[1], n)
		}
		if len(e.agents.sent) != 0 {
			t.Errorf("%q/%q: an upgrade was sent", p[0], p[1])
		}
	}
}

func TestUpgradeDefaultSkipsPrereleases(t *testing.T) {
	e := newUpgradeEnv(t, true, "")
	addAgents(t, e, map[string]string{"ovp-agent_0.3.0-rc.1_linux_amd64": "agent-0.3.0-rc.1"})
	e.settings.SetSetting(context.Background(), KeyLatest, "0.4.0-beta.1")
	out, err := e.svc.Upgrade(context.Background(), 7, "")
	if err != nil || out.Version != "0.2.0" {
		t.Fatalf("default on a release hub = %+v, %v; want 0.2.0", out, err)
	}
	// An explicitly requested pre-release is still offered.
	e.dev.AgentVersion = "0.2.0"
	out, err = e.svc.Upgrade(context.Background(), 7, "0.3.0-rc.1")
	if err != nil || out.Version != "0.3.0-rc.1" {
		t.Fatalf("explicit pre-release = %+v, %v", out, err)
	}
	if got := e.agents.sent[1].GetUrl(); got != "/dl/ovp-agent_0.3.0-rc.1_linux_amd64" {
		t.Errorf("url = %q", got)
	}
}

func TestUpgradeDefaultOffersPrereleasesOnPrereleaseHub(t *testing.T) {
	e := newUpgradeEnv(t, true, "")
	e.svc.version = "0.1.0-rc.1"
	addAgents(t, e, map[string]string{"ovp-agent_0.3.0-rc.1_linux_amd64": "agent-0.3.0-rc.1"})
	out, err := e.svc.Upgrade(context.Background(), 7, "")
	if err != nil || out.Version != "0.3.0-rc.1" {
		t.Fatalf("default on a pre-release hub = %+v, %v; want 0.3.0-rc.1", out, err)
	}
}

func TestUpgradeSharesTheCheckCooldown(t *testing.T) {
	e := newUpgradeEnv(t, true, "")
	publishAgent(e.gh, "0.3.0")
	ctx := context.Background()
	if _, err := e.svc.CheckNow(ctx); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		_, err := e.svc.Upgrade(ctx, 7, "0.2.5")
		wantOpError(t, err, http.StatusNotFound, "agent_unavailable")
	}
	if _, err := e.svc.Upgrade(ctx, 7, "0.3.0"); err != nil {
		t.Fatal(err)
	}
	if n := apiRequests(e.gh); n != 1 {
		t.Errorf("%d API requests, want 1 (Upgrade must reuse the check inside its cooldown)", n)
	}
}

func apiRequests(gh *ghtest.Server) int {
	n := 0
	for _, r := range gh.Requests() {
		if r.Host == "api.github.com" {
			n++
		}
	}
	return n
}

func archiveRequests(gh *ghtest.Server) int {
	n := 0
	for _, r := range gh.Requests() {
		if strings.HasSuffix(r.Path, ".tar.gz") {
			n++
		}
	}
	return n
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// gateArchives makes every agent archive download announce itself on started
// and then wait until gate is closed (or its request is cancelled).
func gateArchives(e *upgradeEnv) (started chan struct{}, gate chan struct{}) {
	started, gate = make(chan struct{}, 32), make(chan struct{})
	next := e.gh.Client().Transport
	e.svc.gh = &ghrelease.Client{Repo: testRepo, HTTP: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if strings.HasSuffix(r.URL.Path, ".tar.gz") {
			started <- struct{}{}
			select {
			case <-gate:
			case <-r.Context().Done():
				return nil, r.Context().Err()
			}
		}
		return next.RoundTrip(r)
	})}}
	return started, gate
}

// countingAgents is a concurrency-safe Agents fake.
type countingAgents struct {
	mu   sync.Mutex
	sent int
}

func (a *countingAgents) Online(int64) bool { return true }
func (a *countingAgents) SendUpgrade(int64, *ovpv1.Upgrade) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.sent++
	return true
}
func (a *countingAgents) OnUpgradeResult(func(int64, *ovpv1.UpgradeResult)) {}

func awaitErr(t *testing.T, ch <-chan error, what string) error {
	t.Helper()
	select {
	case err := <-ch:
		return err
	case <-time.After(10 * time.Second):
		t.Fatalf("timed out waiting for %s", what)
		return nil
	}
}

func TestUpgradeConcurrentCallsDownloadOnce(t *testing.T) {
	const n = 8
	e := newUpgradeEnv(t, true, "")
	publishAgent(e.gh, "0.3.0")
	started, gate := gateArchives(e)
	agents := &countingAgents{}
	e.svc.agents = agents
	joined := make(chan struct{}, n)
	e.svc.joinedFetch = func() { joined <- struct{}{} }

	errs := make(chan error, n)
	for range n {
		go func() {
			_, err := e.svc.Upgrade(context.Background(), 7, "0.3.0")
			errs <- err
		}()
	}
	await(t, started, "the archive download")
	for range n - 1 {
		await(t, joined, "the other callers to join the download")
	}
	close(gate)
	for range n {
		if err := awaitErr(t, errs, "Upgrade"); err != nil {
			t.Error(err)
		}
	}
	if got := archiveRequests(e.gh); got != 1 {
		t.Errorf("%d archive requests, want 1", got)
	}
	if got := apiRequests(e.gh); got != 1 {
		t.Errorf("%d API requests, want 1", got)
	}
	if agents.sent != n {
		t.Errorf("sent %d upgrades, want %d", agents.sent, n)
	}
}

func TestUpgradeWaiterRetriesWhenFirstCallerGivesUp(t *testing.T) {
	e := newUpgradeEnv(t, true, "")
	publishAgent(e.gh, "0.3.0")
	started, gate := gateArchives(e)
	joined := make(chan struct{}, 1)
	e.svc.joinedFetch = func() { joined <- struct{}{} }

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	first := make(chan error, 1)
	go func() {
		_, err := e.svc.Upgrade(ctx, 7, "0.3.0")
		first <- err
	}()
	await(t, started, "the first download")
	second := make(chan error, 1)
	go func() {
		_, err := e.svc.Upgrade(context.Background(), 7, "0.3.0")
		second <- err
	}()
	await(t, joined, "the second caller to join")
	cancel()
	wantOpError(t, awaitErr(t, first, "the cancelled Upgrade"), http.StatusBadGateway, "download_failed")
	close(gate)
	if err := awaitErr(t, second, "the second Upgrade"); err != nil {
		t.Fatalf("the waiting caller inherited the first caller's cancellation: %v", err)
	}
	if got := archiveRequests(e.gh); got != 1 { // the cancelled request never reached the server
		t.Errorf("%d archive requests reached GitHub, want 1", got)
	}
	if _, ok := e.svc.repo.Lookup("0.3.0", "linux", "amd64"); !ok {
		t.Error("the retried download was not stored")
	}
}

func TestUpgradeErrorsHideMirrorCredentials(t *testing.T) {
	e := newUpgradeEnv(t, true, "")
	publishAgent(e.gh, "0.3.0")
	next := e.gh.Client().Transport
	e.svc.gh = &ghrelease.Client{
		Repo:   testRepo,
		Mirror: "https://ovpuser:s3cretpw@mirror.example/t0kenpath",
		HTTP: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			if r.URL.Hostname() == "mirror.example" {
				return nil, errors.New("connection refused")
			}
			return next.RoundTrip(r)
		})},
	}
	_, err := e.svc.Upgrade(context.Background(), 7, "0.3.0")
	wantOpError(t, err, http.StatusBadGateway, "download_failed")
	for _, secret := range []string{"ovpuser", "s3cretpw", "t0kenpath"} {
		if strings.Contains(err.Error(), secret) {
			t.Errorf("error %q leaks %q", err, secret)
		}
	}
}

func TestUpgradeRejectsDoubleVPrefix(t *testing.T) {
	for _, v := range []string{"vv0.2.0", "vV0.2.0", "V0.2.0"} {
		e := newUpgradeEnv(t, true, "")
		_, err := e.svc.Upgrade(context.Background(), 7, v)
		wantOpError(t, err, http.StatusBadRequest, "invalid_version")
		if n := len(e.gh.Requests()); n != 0 {
			t.Errorf("%q: %d GitHub requests", v, n)
		}
	}
}

func TestUpgradeDefaultIgnoresLatestOlderThanHub(t *testing.T) {
	e := newUpgradeEnv(t, true, "")
	e.svc.version = "0.5.0" // the repository only holds older agents
	e.settings.SetSetting(context.Background(), KeyLatest, "0.4.0")
	_, err := e.svc.Upgrade(context.Background(), 7, "")
	wantOpError(t, err, http.StatusConflict, "already_up_to_date")
}

// An agent without a release version (a development build, or one that
// reported none) gets any valid target at or above the hub's own version.
func TestUpgradeDeviceWithoutReleaseVersion(t *testing.T) {
	for _, from := range []string{"dev", ""} {
		for _, v := range []string{"0.1.0", "0.2.0", ""} {
			e := newUpgradeEnv(t, true, "")
			e.dev.AgentVersion = from
			want := v
			if v == "" {
				want = "0.2.0"
			}
			out, err := e.svc.Upgrade(context.Background(), 7, v)
			if err != nil || out != (UpgradeOutcome{DeviceID: 7, FromVersion: from, Version: want}) {
				t.Errorf("from %q to %q: %+v, %v", from, v, out, err)
			}
		}
		e := newUpgradeEnv(t, true, "")
		e.dev.AgentVersion = from
		_, err := e.svc.Upgrade(context.Background(), 7, "0.0.9")
		wantOpError(t, err, http.StatusBadRequest, "invalid_version")
	}
}

func TestUpgradeCancelledWaiterIsNotAWarning(t *testing.T) {
	e := newUpgradeEnv(t, true, "")
	publishAgent(e.gh, "0.3.0")
	var logs bytes.Buffer
	e.svc.log = slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	started, gate := gateArchives(e)
	joined := make(chan struct{}, 1)
	e.svc.joinedFetch = func() { joined <- struct{}{} }

	first := make(chan error, 1)
	go func() {
		_, err := e.svc.Upgrade(context.Background(), 7, "0.3.0")
		first <- err
	}()
	await(t, started, "the first download")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	second := make(chan error, 1)
	go func() {
		_, err := e.svc.Upgrade(ctx, 7, "0.3.0")
		second <- err
	}()
	await(t, joined, "the second caller to join")
	cancel()
	wantOpError(t, awaitErr(t, second, "the cancelled waiter"), http.StatusBadGateway, "download_failed")
	close(gate)
	if err := awaitErr(t, first, "the first Upgrade"); err != nil {
		t.Fatal(err)
	}
	if out := logs.String(); strings.Contains(out, "level=WARN") || !strings.Contains(out, "level=DEBUG") {
		t.Errorf("a caller giving up must be logged at debug level only:\n%s", out)
	}
}

// failingSettings accepts reads but fails every write.
type failingSettings struct{ *memSettings }

func (failingSettings) SetSetting(context.Context, string, string) error {
	return errors.New("database is locked")
}

func TestUpgradeCheckFailureMessageIsNeutral(t *testing.T) {
	e := newUpgradeEnv(t, true, "")
	publishAgent(e.gh, "0.3.0")
	e.svc.settings = failingSettings{e.settings}
	_, err := e.svc.Upgrade(context.Background(), 7, "0.3.0")
	wantOpError(t, err, http.StatusBadGateway, "download_failed")
	if msg := err.Error(); strings.Contains(msg, "reach GitHub") || !strings.Contains(msg, "update check failed") {
		t.Errorf("message = %q", msg)
	}
}

func TestUpgradeErrorsHideLocalPaths(t *testing.T) {
	e := newUpgradeEnv(t, true, "")
	publishAgent(e.gh, "0.3.0")
	root := e.svc.repo.root
	if err := os.RemoveAll(root); err != nil { // the next Fetch cannot create its download directory
		t.Fatal(err)
	}
	_, err := e.svc.Upgrade(context.Background(), 7, "0.3.0")
	wantOpError(t, err, http.StatusBadGateway, "download_failed")
	if msg := err.Error(); strings.Contains(msg, root) || strings.Contains(msg, filepath.ToSlash(root)) {
		t.Errorf("message %q reveals the repository path", msg)
	}
}
