package update

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tsix2019/omniviewplus/internal/ghrelease"
	"github.com/tsix2019/omniviewplus/internal/ghrelease/ghreleasetest"
	"github.com/tsix2019/omniviewplus/internal/ghrelease/ghtest"
	"github.com/tsix2019/omniviewplus/proto/capability"
	"github.com/tsix2019/omniviewplus/proto/validate"
)

// TestMain silences the default logger: many fetch tests publish releases
// whose SHA256SUMS lists no uncompressed agent, which the repository reports
// as a warning. Tests that check logs install their own logger.
func TestMain(m *testing.M) {
	slog.SetDefault(slog.New(slog.DiscardHandler))
	os.Exit(m.Run())
}

// publishSigned publishes version like a p2-07 release: the linux/amd64
// archive is an asset, and SHA256SUMS also lists the uncompressed agent
// ovp-agent_<version>_linux_amd64 with content "agent-<version>" (the file a
// hub bundles), which is not uploaded.
func publishSigned(gh *ghtest.Server, version string) {
	gh.PublishListed(version,
		map[string][]byte{
			"ovp-agent_" + version + "_linux_amd64.tar.gz": ghtest.TarGz(map[string][]byte{"ovp-agent": []byte("agent-" + version)}),
		},
		map[string][]byte{"ovp-agent_" + version + "_linux_amd64": []byte("agent-" + version)},
	)
}

// releaseSums returns the published SHA256SUMS and SHA256SUMS.sig of version.
func releaseSums(gh *ghtest.Server, version string) (sums, sig []byte) {
	return gh.File(version, "SHA256SUMS"), gh.File(version, "SHA256SUMS.sig")
}

func captureLog(r *Repo) *bytes.Buffer {
	var buf bytes.Buffer
	r.log = slog.New(slog.NewTextHandler(&buf, nil))
	return &buf
}

func TestSaveSignatureRejectsUnsignedOrForeignVersion(t *testing.T) {
	gh := ghtest.New(t, testRepo)
	publishSigned(gh, "0.2.0")
	sums, sig := releaseSums(gh, "0.2.0")
	r := openRepo(t, nil)

	badSig := []byte(strings.Repeat("A", 86) + "==\n")
	if err := r.SaveSignature("0.2.0", sums, badSig); err == nil {
		t.Error("an invalid signature was saved")
	}
	if err := r.SaveSignature("0.3.0", sums, sig); err == nil {
		t.Error("a SHA256SUMS that lists only 0.2.0 was saved for 0.3.0")
	}
	for _, v := range []string{"", "../0.2.0", "v0.2.0", "latest"} {
		if err := r.SaveSignature(v, sums, sig); err == nil {
			t.Errorf("SaveSignature(%q) succeeded", v)
		}
	}
	if _, _, ok := r.Signature("0.2.0"); ok {
		t.Fatal("a rejected signature is reported as stored")
	}

	if err := r.SaveSignature("0.2.0", sums, sig); err != nil {
		t.Fatal(err)
	}
	gotSums, gotSig, ok := r.Signature("0.2.0")
	if !ok || !bytes.Equal(gotSums, sums) || !bytes.Equal(gotSig, sig) {
		t.Fatalf("Signature = %q, %q, %v", gotSums, gotSig, ok)
	}
	// The files never enter the agent index, also after a restart.
	r2, err := OpenRepo(r.root)
	if err != nil {
		t.Fatal(err)
	}
	if l := r2.List(""); len(l) != 0 {
		t.Errorf("index = %+v", l)
	}
	if _, _, ok := r2.Signature("0.2.0"); !ok {
		t.Error("the signature did not survive a restart")
	}
}

// A release whose SHA256SUMS lists no uncompressed agent (one before p2-07)
// cannot be stored: an agent could not look up its file in it.
func TestSaveSignatureRequiresAListedAgent(t *testing.T) {
	gh := ghtest.New(t, testRepo)
	publishArchiveOnly(gh, "0.2.0")
	sums, sig := releaseSums(gh, "0.2.0")
	if err := openRepo(t, nil).SaveSignature("0.2.0", sums, sig); err == nil {
		t.Fatal("a SHA256SUMS without the uncompressed agent was saved")
	}
}

func TestSaveSignatureBoundsSizes(t *testing.T) {
	gh := ghtest.New(t, testRepo)
	listed := map[string][]byte{"ovp-agent_0.2.0_linux_amd64": []byte("agent-0.2.0")}
	for i := 0; len(listed)*100 < validate.MaxUpgradeSums+1024; i++ {
		listed[fmt.Sprintf("padding-%04d-%s", i, strings.Repeat("x", 30))] = nil
	}
	gh.PublishListed("0.2.0", nil, listed)
	sums, sig := releaseSums(gh, "0.2.0")
	if len(sums) <= validate.MaxUpgradeSums {
		t.Fatalf("test SHA256SUMS is only %d bytes", len(sums))
	}
	if err := openRepo(t, nil).SaveSignature("0.2.0", sums, sig); err == nil {
		t.Fatal("a SHA256SUMS larger than an Upgrade can carry was saved")
	}
}

func TestSignatureMissingFileIsNotOK(t *testing.T) {
	gh := ghtest.New(t, testRepo)
	publishSigned(gh, "0.2.0")
	sums, sig := releaseSums(gh, "0.2.0")
	r := openRepo(t, nil)
	captureLog(r)

	if _, _, ok := r.Signature("0.2.0"); ok {
		t.Fatal("ok without any file")
	}
	if err := r.SaveSignature("0.2.0", sums, sig); err != nil {
		t.Fatal(err)
	}
	// A successful save re-arms the warning for a later problem.
	logs := captureLog(r)
	if err := os.Remove(filepath.Join(r.root, "0.2.0", "SHA256SUMS.sig")); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		if _, _, ok := r.Signature("0.2.0"); ok {
			t.Fatal("ok without SHA256SUMS.sig")
		}
	}
	if n := strings.Count(logs.String(), "level=WARN"); n != 1 {
		t.Errorf("%d warnings for one version, want 1:\n%s", n, logs)
	}
}

func TestSignatureTamperedIsNotOK(t *testing.T) {
	gh := ghtest.New(t, testRepo)
	publishSigned(gh, "0.2.0")
	publishSigned(gh, "0.3.0")
	sums, sig := releaseSums(gh, "0.2.0")
	_, otherSig := releaseSums(gh, "0.3.0")
	r := openRepo(t, nil)
	if err := r.SaveSignature("0.2.0", sums, sig); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(r.root, "0.2.0", "SHA256SUMS.sig"), otherSig, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, ok := r.Signature("0.2.0"); ok {
		t.Fatal("ok with a signature of another file")
	}
}

func TestSignatureWithoutKeyIsNotOKAndQuiet(t *testing.T) {
	gh := ghtest.New(t, testRepo)
	publishSigned(gh, "0.2.0")
	sums, sig := releaseSums(gh, "0.2.0")
	r := openRepo(t, nil)
	if err := r.SaveSignature("0.2.0", sums, sig); err != nil {
		t.Fatal(err)
	}
	logs := captureLog(r)
	ghreleasetest.SetPublicKey(t, make(ed25519.PublicKey, ed25519.PublicKeySize))
	if _, _, ok := r.Signature("0.2.0"); ok {
		t.Fatal("ok with the placeholder key")
	}
	if err := r.SaveSignature("0.2.0", sums, sig); err == nil {
		t.Error("saved with the placeholder key")
	}
	if strings.Contains(logs.String(), "level=WARN") {
		t.Errorf("a development build warns about signatures:\n%s", logs)
	}
}

func TestFetchStoresSignature(t *testing.T) {
	gh := ghtest.New(t, testRepo)
	publishSigned(gh, "0.3.0")
	c := &ghrelease.Client{Repo: testRepo, HTTP: gh.Client()}
	rel, err := c.Latest(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	r := openRepo(t, nil)
	f, err := r.Fetch(context.Background(), c, rel, "linux", "amd64")
	if err != nil {
		t.Fatal(err)
	}
	sums, _, ok := r.Signature("0.3.0")
	if !ok {
		t.Fatal("Fetch did not store the signed SHA256SUMS")
	}
	if ghrelease.ParseSums(sums)[f.Name] != f.SHA256 {
		t.Errorf("stored SHA256SUMS does not list %s with %s", f.Name, f.SHA256)
	}
}

func TestFetchWithoutListedAgentStillStoresTheAgent(t *testing.T) {
	gh := ghtest.New(t, testRepo)
	publishArchiveOnly(gh, "0.3.0")
	c := &ghrelease.Client{Repo: testRepo, HTTP: gh.Client()}
	rel, err := c.Latest(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	r := openRepo(t, nil)
	captureLog(r)
	if _, err := r.Fetch(context.Background(), c, rel, "linux", "amd64"); err != nil {
		t.Fatal(err)
	}
	if _, _, ok := r.Signature("0.3.0"); ok {
		t.Error("a SHA256SUMS without the uncompressed agent was stored")
	}
}

func TestImportPicksUpDroppedSignature(t *testing.T) {
	gh := ghtest.New(t, testRepo)
	publishSigned(gh, "0.2.0")
	sums, sig := releaseSums(gh, "0.2.0")
	src := bundle(t, map[string]string{"ovp-agent_0.2.0_linux_amd64": "agent-0.2.0"})
	r := openRepo(t, nil)
	if _, err := r.ImportUpTo(context.Background(), src, "0.2.0"); err != nil {
		t.Fatal(err)
	}
	if _, _, ok := r.Signature("0.2.0"); ok {
		t.Fatal("ok before SHA256SUMS was dropped in")
	}
	// The files arrive after the agents were first imported (review A3-3).
	os.WriteFile(filepath.Join(src, "SHA256SUMS"), sums, 0o644)
	os.WriteFile(filepath.Join(src, "SHA256SUMS.sig"), sig, 0o644)
	if _, err := r.ImportUpTo(context.Background(), src, "0.2.0"); err != nil {
		t.Fatal(err)
	}
	if got, _, ok := r.Signature("0.2.0"); !ok || !bytes.Equal(got, sums) {
		t.Fatal("the dropped-in signature was not imported")
	}
}

func TestImportWithSignatureInOneGo(t *testing.T) {
	gh := ghtest.New(t, testRepo)
	publishSigned(gh, "0.2.0")
	sums, sig := releaseSums(gh, "0.2.0")
	src := bundle(t, map[string]string{"ovp-agent_0.2.0_linux_amd64": "agent-0.2.0"})
	os.WriteFile(filepath.Join(src, "SHA256SUMS"), sums, 0o644)
	os.WriteFile(filepath.Join(src, "SHA256SUMS.sig"), sig, 0o644)
	r := openRepo(t, nil)
	if n, err := r.ImportUpTo(context.Background(), src, ""); err != nil || n != 1 {
		t.Fatalf("ImportUpTo = %d, %v", n, err)
	}
	if _, _, ok := r.Signature("0.2.0"); !ok {
		t.Fatal("signature not imported")
	}
}

func TestUpgradeAttachesSignature(t *testing.T) {
	e := newUpgradeEnv(t, true, "")
	publishSigned(e.gh, "0.3.0")
	if _, err := e.svc.Upgrade(context.Background(), 7, "0.3.0"); err != nil {
		t.Fatal(err)
	}
	sums, sig := releaseSums(e.gh, "0.3.0")
	u := e.agents.sent[0]
	if !bytes.Equal(u.GetSums(), sums) || !bytes.Equal(u.GetSumsSig(), sig) {
		t.Fatalf("Upgrade carries sums %q, sig %q", u.GetSums(), u.GetSumsSig())
	}
	if ghrelease.ParseSums(u.GetSums())["ovp-agent_0.3.0_linux_amd64"] != u.GetSha256() {
		t.Error("the signed SHA256SUMS does not list the pushed file with its hash")
	}
}

func TestUpgradeFetchesSignatureForBundledAgent(t *testing.T) {
	e := newUpgradeEnv(t, true, "")
	e.devices.caps = []string{capability.UpgradeSigned}
	publishSigned(e.gh, "0.2.0") // the bundled 0.2.0 was released ...
	publishSigned(e.gh, "0.3.0") // ... but is no longer the latest
	if _, err := e.svc.Upgrade(context.Background(), 7, "0.2.0"); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"/repos/" + testRepo + "/releases/tags/v0.2.0", "/v0.2.0/SHA256SUMS", "/v0.2.0/SHA256SUMS.sig"} {
		if !requestedPath(e.gh, p) {
			t.Errorf("%s was not requested", p)
		}
	}
	sums, sig := releaseSums(e.gh, "0.2.0")
	if u := e.agents.sent[0]; !bytes.Equal(u.GetSums(), sums) || !bytes.Equal(u.GetSumsSig(), sig) {
		t.Fatalf("Upgrade carries sums %q", u.GetSums())
	}
	if _, _, ok := e.svc.repo.Signature("0.2.0"); !ok {
		t.Error("the fetched signature was not stored")
	}
	// Stored now: a second push needs no GitHub request.
	n := len(e.gh.Requests())
	e.svc.Upgrade(context.Background(), 7, "0.2.0")
	if len(e.gh.Requests()) != n {
		t.Error("the stored signature was fetched again")
	}
}

func requestedPath(gh *ghtest.Server, suffix string) bool {
	for _, r := range gh.Requests() {
		if strings.HasSuffix(r.Path, suffix) {
			return true
		}
	}
	return false
}

func TestUpgradeSignatureUnavailableForSignedAgent(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		e := newUpgradeEnv(t, enabled, "")
		e.devices.caps = []string{"probe.icmp", capability.UpgradeSigned}
		publishAgent(e.gh, "0.3.0") // GitHub has no signed list for 0.2.0
		_, err := e.svc.Upgrade(context.Background(), 7, "0.2.0")
		wantOpError(t, err, http.StatusConflict, "signature_unavailable")
		if msg := err.Error(); !strings.Contains(msg, "SHA256SUMS.sig of release 0.2.0") || !strings.Contains(msg, "<data_dir>/agents/0.2.0/") {
			t.Errorf("enabled=%v: message = %q", enabled, msg)
		}
		if len(e.agents.sent) != 0 {
			t.Errorf("enabled=%v: an upgrade was sent", enabled)
		}
		if !enabled && len(e.gh.Requests()) != 0 {
			t.Errorf("GitHub was contacted although update checks are disabled")
		}
	}
}

func TestUpgradeWithoutSignatureForOldAgent(t *testing.T) {
	e := newUpgradeEnv(t, false, "")
	e.devices.caps = []string{"probe.icmp"}
	if _, err := e.svc.Upgrade(context.Background(), 7, "0.2.0"); err != nil {
		t.Fatal(err)
	}
	if u := e.agents.sent[0]; len(u.GetSums()) != 0 || len(u.GetSumsSig()) != 0 || u.GetSha256() == "" {
		t.Fatalf("Upgrade = %v", u)
	}
}

func TestUpgradeSignatureMismatch(t *testing.T) {
	e := newUpgradeEnv(t, false, "")
	e.devices.caps = []string{capability.UpgradeSigned}
	// The release lists other bytes for 0.2.0 than the repository holds.
	e.gh.PublishListed("0.2.0", nil, map[string][]byte{"ovp-agent_0.2.0_linux_amd64": []byte("released bytes")})
	sums, sig := releaseSums(e.gh, "0.2.0")
	if err := e.svc.repo.SaveSignature("0.2.0", sums, sig); err != nil {
		t.Fatal(err)
	}
	var logs bytes.Buffer
	e.svc.log = slog.New(slog.NewTextHandler(&logs, nil))
	_, err := e.svc.Upgrade(context.Background(), 7, "0.2.0")
	wantOpError(t, err, http.StatusBadGateway, "signature_mismatch")
	if len(e.agents.sent) != 0 {
		t.Error("an upgrade was sent")
	}
	if !strings.Contains(logs.String(), "level=WARN") {
		t.Errorf("no warning logged:\n%s", logs.String())
	}
}

func TestUpgradeNoKeyBuild(t *testing.T) {
	e := newUpgradeEnv(t, true, "")
	e.devices.caps = []string{capability.UpgradeSigned}
	publishSigned(e.gh, "0.2.0")
	ghreleasetest.SetPublicKey(t, make(ed25519.PublicKey, ed25519.PublicKeySize))
	if _, err := e.svc.Upgrade(context.Background(), 7, "0.2.0"); err != nil {
		t.Fatal(err)
	}
	if n := len(e.gh.Requests()); n != 0 {
		t.Errorf("%d GitHub requests; a hub without a release key fetches no signature", n)
	}
	if u := e.agents.sent[0]; len(u.GetSums()) != 0 || len(u.GetSumsSig()) != 0 {
		t.Fatalf("Upgrade = %v", u)
	}
}

// A version whose signature GitHub could not provide is not asked for again
// for a while, so repeated pushes cannot exhaust the API rate limit (review
// N3-1).
func TestUpgradeSignatureLookupBacksOff(t *testing.T) {
	e := newUpgradeEnv(t, true, "")
	publishAgent(e.gh, "0.3.0") // no release 0.2.0 on GitHub
	tags := func() int {
		n := 0
		for _, r := range e.gh.Requests() {
			if strings.Contains(r.Path, "/releases/tags/") {
				n++
			}
		}
		return n
	}
	for range 3 {
		if _, err := e.svc.Upgrade(context.Background(), 7, "0.2.0"); err != nil {
			t.Fatal(err)
		}
	}
	if n := tags(); n != 1 {
		t.Fatalf("%d tag lookups, want 1", n)
	}
	e.clock.Advance(signatureRetryAfter + time.Second)
	e.svc.Upgrade(context.Background(), 7, "0.2.0")
	if n := tags(); n != 2 {
		t.Fatalf("%d tag lookups after the back-off, want 2", n)
	}
}

// A reader must never pair the SHA256SUMS of one save with the .sig of
// another: both lists here are valid, so every read must succeed, and every
// save too (on Windows a rename fails while a reader holds the file open).
func TestSignatureReadsNeverMixTwoSaves(t *testing.T) {
	gh := ghtest.New(t, testRepo)
	gh.PublishListed("0.2.0", nil, map[string][]byte{"ovp-agent_0.2.0_linux_amd64": []byte("agent-0.2.0")})
	sumsA, sigA := releaseSums(gh, "0.2.0")
	gh.PublishListed("0.2.0", nil, map[string][]byte{
		"ovp-agent_0.2.0_linux_amd64": []byte("agent-0.2.0"), "ovp-agent_0.2.0_linux_arm64": []byte("arm"),
	})
	sumsB, sigB := releaseSums(gh, "0.2.0")
	r := openRepo(t, nil)
	captureLog(r)
	if err := r.SaveSignature("0.2.0", sumsA, sigA); err != nil {
		t.Fatal(err)
	}

	const rounds = 300
	saveErr := make(chan error, 1)
	stop := make(chan struct{})
	go func() {
		defer close(stop)
		for i := range rounds {
			sums, sig := sumsA, sigA
			if i%2 == 0 {
				sums, sig = sumsB, sigB
			}
			if err := r.SaveSignature("0.2.0", sums, sig); err != nil {
				saveErr <- err
				return
			}
		}
	}()
	reads, bad := 0, 0
	for done := false; !done; reads++ {
		select {
		case <-stop:
			done = true
		default:
		}
		sums, _, err := r.signature("0.2.0")
		if err != nil {
			bad++
			continue
		}
		if !bytes.Equal(sums, sumsA) && !bytes.Equal(sums, sumsB) {
			t.Fatalf("read a list that was never saved: %q", sums)
		}
	}
	select {
	case err := <-saveErr:
		t.Fatalf("SaveSignature failed during concurrent reads: %v", err)
	default:
	}
	if bad != 0 {
		t.Fatalf("%d of %d reads failed while saves were running", bad, reads)
	}
}

// A stored list that does not name the pushed file at all (here it lists only
// another architecture of the same version) is a mismatch, not a pass.
func TestUpgradeSignatureNotListingTheFile(t *testing.T) {
	e := newUpgradeEnv(t, false, "")
	e.devices.caps = []string{capability.UpgradeSigned}
	e.gh.PublishListed("0.2.0", nil, map[string][]byte{"ovp-agent_0.2.0_linux_arm64": []byte("agent-0.2.0-arm64")})
	sums, sig := releaseSums(e.gh, "0.2.0")
	if err := e.svc.repo.SaveSignature("0.2.0", sums, sig); err != nil {
		t.Fatal(err)
	}
	e.svc.log = slog.New(slog.DiscardHandler)
	_, err := e.svc.Upgrade(context.Background(), 7, "0.2.0") // linux/amd64
	wantOpError(t, err, http.StatusBadGateway, "signature_mismatch")
	if len(e.agents.sent) != 0 {
		t.Error("an upgrade was sent")
	}
}
