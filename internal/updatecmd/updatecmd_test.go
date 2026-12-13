package updatecmd

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tsix2019/omniviewplus/internal/ghrelease"
	"github.com/tsix2019/omniviewplus/internal/ghrelease/ghtest"
)

const repo = "tsix2019/omniviewplus"

type env struct {
	gh       *ghtest.Server
	opts     Options
	out      *bytes.Buffer
	exeDir   string
	replaced []string // "<version>:<content of the new binary>" per Replace call
}

// newEnv publishes release 0.2.0 with a hub archive (linux/armv7) and an
// agent archive (windows/amd64), and prepares options for a hub at `current`.
func newEnv(t *testing.T, current string) *env {
	t.Helper()
	e := &env{gh: ghtest.New(t, repo), out: &bytes.Buffer{}, exeDir: t.TempDir()}
	e.gh.Publish("0.2.0", map[string][]byte{
		"ovp-hub_0.2.0_linux_armv7.tar.gz": ghtest.TarGz(map[string][]byte{
			"ovp-hub":                            []byte("new-hub"),
			"agents/ovp-agent_0.2.0_linux_amd64": []byte("bundled-agent"),
			"LICENSE":                            []byte("license"),
		}),
		"ovp-agent_0.2.0_windows_amd64.zip": ghtest.Zip(map[string][]byte{"ovp-agent.exe": []byte("new-agent")}),
	})
	exe := filepath.Join(e.exeDir, "ovp-hub")
	os.WriteFile(exe, []byte("old-hub"), 0o755)
	e.opts = Options{
		Binary: "ovp-hub", Current: current, Enabled: true, InstallType: "binary",
		GitHub:  &ghrelease.Client{Repo: repo, HTTP: e.gh.Client()},
		ExePath: exe, GOOS: "linux", GOARCH: "arm", Out: e.out,
		Replace: func(newPath, wantVersion string) error {
			b, err := os.ReadFile(newPath)
			if err != nil {
				return err
			}
			e.replaced = append(e.replaced, wantVersion+":"+string(b))
			return nil
		},
	}
	return e
}

func (e *env) run() int { return Run(context.Background(), e.opts) }

func (e *env) wantOutput(t *testing.T, parts ...string) {
	t.Helper()
	for _, p := range parts {
		if !strings.Contains(e.out.String(), p) {
			t.Errorf("output lacks %q:\n%s", p, e.out.String())
		}
	}
}

func TestDisabledSendsNothing(t *testing.T) {
	e := newEnv(t, "0.1.0")
	e.opts.Enabled = false
	if code := e.run(); code != 1 {
		t.Errorf("exit %d, want 1", code)
	}
	e.wantOutput(t, "OVP_UPDATE_CHECK")
	if n := len(e.gh.Requests()); n != 0 {
		t.Errorf("%d requests sent while disabled", n)
	}
}

func TestUpToDate(t *testing.T) {
	e := newEnv(t, "0.2.0")
	if code := e.run(); code != 0 {
		t.Errorf("exit %d, want 0", code)
	}
	e.wantOutput(t, "Current version: 0.2.0", "Latest version:  0.2.0", "ovp-hub is up to date")
	if len(e.replaced) != 0 {
		t.Error("nothing should be replaced")
	}
}

func TestCheckOnly(t *testing.T) {
	e := newEnv(t, "0.1.0")
	e.opts.CheckOnly = true
	if code := e.run(); code != 0 {
		t.Errorf("exit %d, want 0", code)
	}
	e.wantOutput(t, "Latest version:  0.2.0", "https://github.com/tsix2019/omniviewplus/releases/tag/v0.2.0", "ovp-hub update")
	if n := len(e.gh.Requests()); n != 1 {
		t.Errorf("--check made %d requests, want exactly 1", n)
	}
	if len(e.replaced) != 0 {
		t.Error("--check must not replace anything")
	}
}

func TestManagedInstallsOnlyPrintGuidance(t *testing.T) {
	for typ, want := range map[string]string{
		"docker":  "docker pull ghcr.io/tsix2019/omniviewplus-hub:0.2.0",
		"package": "package manager",
	} {
		e := newEnv(t, "0.1.0")
		e.opts.InstallType = typ
		if code := e.run(); code != 0 {
			t.Errorf("%s: exit %d, want 0", typ, code)
		}
		e.wantOutput(t, "Latest version:  0.2.0", want)
		if len(e.replaced) != 0 || len(e.gh.Requests()) != 1 {
			t.Errorf("%s: a managed install must not download or replace anything", typ)
		}
	}
}

func TestHubUpdateReplacesBinaryAndBundledAgents(t *testing.T) {
	e := newEnv(t, "0.1.0")
	if code := e.run(); code != 0 {
		t.Fatalf("exit %d\n%s", code, e.out.String())
	}
	if len(e.replaced) != 1 || e.replaced[0] != "0.2.0:new-hub" {
		t.Fatalf("Replace calls = %v", e.replaced)
	}
	b, err := os.ReadFile(filepath.Join(e.exeDir, "agents", "ovp-agent_0.2.0_linux_amd64"))
	if err != nil || string(b) != "bundled-agent" {
		t.Errorf("bundled agent not installed next to the executable: %q, %v", b, err)
	}
	e.wantOutput(t, "Updated ovp-hub 0.1.0 -> 0.2.0", "Restart")
	entries, _ := os.ReadDir(e.exeDir)
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".ovp-update-") {
			t.Errorf("temporary directory %s left behind", entry.Name())
		}
	}
}

func TestAgentUpdateOnWindowsUsesZip(t *testing.T) {
	e := newEnv(t, "0.1.0")
	e.opts.Binary, e.opts.GOOS, e.opts.GOARCH = "ovp-agent", "windows", "amd64"
	e.opts.ExePath = filepath.Join(e.exeDir, "ovp-agent.exe")
	if code := e.run(); code != 0 {
		t.Fatalf("exit %d\n%s", code, e.out.String())
	}
	if len(e.replaced) != 1 || e.replaced[0] != "0.2.0:new-agent" {
		t.Fatalf("Replace calls = %v", e.replaced)
	}
	if _, err := os.Stat(filepath.Join(e.exeDir, "agents")); !os.IsNotExist(err) {
		t.Error("the agent has no bundled agents directory")
	}
}

func TestTamperedReleaseIsRejected(t *testing.T) {
	e := newEnv(t, "0.1.0")
	e.gh.Replace("ovp-hub_0.2.0_linux_armv7.tar.gz", ghtest.TarGz(map[string][]byte{
		"ovp-hub":                            []byte("evil-hub"),
		"agents/ovp-agent_0.2.0_linux_amd64": []byte("evil-agent"),
	}))
	if code := e.run(); code != 1 {
		t.Errorf("exit %d, want 1", code)
	}
	e.wantOutput(t, "Update failed")
	if len(e.replaced) != 0 {
		t.Error("a tampered release must never replace the binary")
	}
	if _, err := os.Stat(filepath.Join(e.exeDir, "agents")); !os.IsNotExist(err) {
		t.Error("files from a tampered release must not be installed")
	}
}

func TestGitHubUnreachable(t *testing.T) {
	e := newEnv(t, "0.1.0")
	e.gh.SetAPIStatus(http.StatusServiceUnavailable)
	if code := e.run(); code != 1 {
		t.Errorf("exit %d, want 1", code)
	}
	e.wantOutput(t, "Could not check for updates")
}

func TestDevelopmentBuild(t *testing.T) {
	e := newEnv(t, "dev")
	e.opts.CheckOnly = true
	if code := e.run(); code != 0 {
		t.Errorf("--check on a dev build: exit %d, want 0", code)
	}
	e.wantOutput(t, "Latest version:  0.2.0")

	e = newEnv(t, "dev")
	if code := e.run(); code != 1 {
		t.Errorf("update on a dev build: exit %d, want 1", code)
	}
	e.wantOutput(t, "development build")
	if len(e.replaced) != 0 {
		t.Error("a development build must not replace itself")
	}
}

func TestReplaceFailureIsReported(t *testing.T) {
	e := newEnv(t, "0.1.0")
	e.opts.Replace = func(string, string) error { return errors.New("new binary did not report version 0.2.0") }
	if code := e.run(); code != 1 {
		t.Errorf("exit %d, want 1", code)
	}
	e.wantOutput(t, "Update failed", "did not report version")
	if _, err := os.Lstat(filepath.Join(e.exeDir, "agents")); !os.IsNotExist(err) {
		t.Error("bundled agents must not be installed when Replace fails")
	}
}

func TestEnabledFromEnv(t *testing.T) {
	for in, want := range map[string]bool{"": true, "true": true, "1": true, "false": false, "0": false, "FALSE": false, "maybe": true} {
		if got := EnabledFromEnv(in); got != want {
			t.Errorf("EnabledFromEnv(%q) = %v, want %v", in, got, want)
		}
	}
}

// noLeftovers fails if a temporary file or directory of the update is still
// next to the executable or in the agents directory.
func (e *env) noLeftovers(t *testing.T) {
	t.Helper()
	for _, dir := range []string{e.exeDir, filepath.Join(e.exeDir, "agents")} {
		entries, _ := os.ReadDir(dir)
		for _, entry := range entries {
			if strings.HasPrefix(entry.Name(), ".ovp-update-") {
				t.Errorf("temporary %s left behind in %s", entry.Name(), dir)
			}
		}
	}
}

func TestNeverDowngrades(t *testing.T) {
	e := newEnv(t, "0.3.0")
	if code := e.run(); code != 0 {
		t.Errorf("exit %d, want 0", code)
	}
	e.wantOutput(t, "ovp-hub is up to date")
	if len(e.replaced) != 0 || len(e.gh.Requests()) != 1 {
		t.Error("an older release must not be downloaded or installed")
	}
}

func TestReplaceGetsAFileNextToTheExecutable(t *testing.T) {
	e := newEnv(t, "0.1.0")
	var dir string
	e.opts.Replace = func(newPath, wantVersion string) error {
		dir = filepath.Dir(newPath)
		return nil
	}
	if code := e.run(); code != 0 {
		t.Fatalf("exit %d\n%s", code, e.out.String())
	}
	a, err1 := os.Stat(dir)
	b, err2 := os.Stat(e.exeDir)
	if err1 != nil || err2 != nil || !os.SameFile(a, b) {
		t.Errorf("Replace got a file in %q, want the executable's directory %q", dir, e.exeDir)
	}
	e.noLeftovers(t)
}

func TestBundledAgentsAreWhitelisted(t *testing.T) {
	e := newEnv(t, "0.1.0")
	e.gh.Publish("0.2.0", map[string][]byte{
		"ovp-hub_0.2.0_linux_armv7.tar.gz": ghtest.TarGz(map[string][]byte{
			"ovp-hub":                                  []byte("new-hub"),
			"LICENSE":                                  []byte("license"),
			"ovp-agent_0.2.0_linux_arm64":              []byte("not under agents/"),
			"agents/ovp-agent_0.2.0_linux_amd64":       []byte("bundled-agent"),
			"agents/ovp-agent_0.2.0_windows_amd64.exe": []byte("bundled-windows-agent"),
			"agents/evil.sh":                           []byte("evil"),
			"agents/ovp-agent_0.2.0_linux_sparc":       []byte("unknown target"),
			"agents/ovp-agent_0.2.0_windows_arm64":     []byte("windows without .exe"),
			"agents/ovp-agent_v0.2.0_linux_386":        []byte("v prefix"),
			"agents/ovp-agent_0.1.0_linux_386":         []byte("other version"),
			"agents/sub/ovp-agent_0.2.0_linux_mips":    []byte("nested"),
		}),
	})
	if code := e.run(); code != 0 {
		t.Fatalf("exit %d\n%s", code, e.out.String())
	}
	entries, err := os.ReadDir(filepath.Join(e.exeDir, "agents"))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, entry := range entries {
		got = append(got, entry.Name())
	}
	want := []string{"ovp-agent_0.2.0_linux_amd64", "ovp-agent_0.2.0_windows_amd64.exe"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("agents/ holds %v, want %v", got, want)
	}
	for _, name := range []string{"LICENSE", "ovp-agent_0.2.0_linux_arm64"} {
		if _, err := os.Lstat(filepath.Join(e.exeDir, name)); !os.IsNotExist(err) {
			t.Errorf("%s was copied next to the executable", name)
		}
	}
	e.noLeftovers(t)
}

func TestAgentDoesNotInstallBundledAgents(t *testing.T) {
	e := newEnv(t, "0.1.0")
	e.gh.Publish("0.2.0", map[string][]byte{
		"ovp-agent_0.2.0_linux_armv7.tar.gz": ghtest.TarGz(map[string][]byte{
			"ovp-agent":                          []byte("new-agent"),
			"agents/ovp-agent_0.2.0_linux_amd64": []byte("bundled-agent"),
		}),
	})
	e.opts.Binary = "ovp-agent"
	e.opts.ExePath = filepath.Join(e.exeDir, "ovp-agent")
	if code := e.run(); code != 0 {
		t.Fatalf("exit %d\n%s", code, e.out.String())
	}
	if len(e.replaced) != 1 || e.replaced[0] != "0.2.0:new-agent" {
		t.Fatalf("Replace calls = %v", e.replaced)
	}
	if _, err := os.Lstat(filepath.Join(e.exeDir, "agents")); !os.IsNotExist(err) {
		t.Error("ovp-agent must not install an agents directory")
	}
}

func TestBinaryMustBeAtArchiveRoot(t *testing.T) {
	e := newEnv(t, "0.1.0")
	e.gh.Publish("0.2.0", map[string][]byte{
		"ovp-hub_0.2.0_linux_armv7.tar.gz": ghtest.TarGz(map[string][]byte{
			"bin/ovp-hub":                        []byte("nested-hub"),
			"agents/ovp-agent_0.2.0_linux_amd64": []byte("bundled-agent"),
		}),
	})
	if code := e.run(); code != 1 {
		t.Errorf("exit %d, want 1", code)
	}
	e.wantOutput(t, "Update failed", "does not contain ovp-hub")
	if len(e.replaced) != 0 {
		t.Error("nothing should be replaced")
	}
	if _, err := os.Lstat(filepath.Join(e.exeDir, "agents")); !os.IsNotExist(err) {
		t.Error("an archive without the binary must not install agents")
	}
	e.noLeftovers(t)
}

func TestFailuresLeaveNoTemporaryFiles(t *testing.T) {
	e := newEnv(t, "0.1.0")
	e.gh.Replace("ovp-hub_0.2.0_linux_armv7.tar.gz", []byte("tampered"))
	if code := e.run(); code != 1 {
		t.Errorf("tampered: exit %d, want 1", code)
	}
	e.noLeftovers(t)

	e = newEnv(t, "0.1.0")
	e.opts.Replace = func(string, string) error { return errors.New("trial run failed") }
	if code := e.run(); code != 1 {
		t.Errorf("replace failure: exit %d, want 1", code)
	}
	e.noLeftovers(t)
	if _, err := os.Lstat(filepath.Join(e.exeDir, "agents")); !os.IsNotExist(err) {
		t.Error("bundled agents must not be installed when Replace fails")
	}
}

func TestAgentsFailureAfterReplaceOnlyWarns(t *testing.T) {
	e := newEnv(t, "0.1.0")
	os.WriteFile(filepath.Join(e.exeDir, "agents"), []byte("not a directory"), 0o644)
	if code := e.run(); code != 0 {
		t.Errorf("exit %d, want 0", code)
	}
	if len(e.replaced) != 1 || e.replaced[0] != "0.2.0:new-hub" {
		t.Errorf("Replace calls = %v", e.replaced)
	}
	e.wantOutput(t, "Updated ovp-hub 0.1.0 -> 0.2.0", "Warning", "bundled agent binaries could not be installed", "on demand", "Restart")
	e.noLeftovers(t)
}

func TestStaleLeftoversAreRemoved(t *testing.T) {
	e := newEnv(t, "0.1.0")
	agents := filepath.Join(e.exeDir, "agents")
	os.MkdirAll(filepath.Join(e.exeDir, ".ovp-update-123", "x"), 0o755)
	os.WriteFile(filepath.Join(e.exeDir, ".ovp-update-123", "x", "ovp-hub"), []byte("stale"), 0o755)
	os.WriteFile(filepath.Join(e.exeDir, ".ovp-update-456"), []byte("stale staged binary"), 0o755)
	os.Mkdir(agents, 0o755)
	os.WriteFile(filepath.Join(agents, ".ovp-update-789"), []byte("stale agent"), 0o755)
	os.WriteFile(filepath.Join(agents, "keep"), []byte("not ours"), 0o644)
	os.WriteFile(filepath.Join(e.exeDir, "ovp-update-no-dot"), []byte("not ours"), 0o644)

	outside := t.TempDir()
	os.WriteFile(filepath.Join(outside, "victim"), []byte("victim"), 0o644)
	link := filepath.Join(e.exeDir, ".ovp-update-link")
	linked := os.Symlink(outside, link) == nil

	e.opts.Replace = func(string, string) error { return errors.New("stop after cleanup") }
	e.run()
	for _, gone := range []string{".ovp-update-123", ".ovp-update-456", filepath.Join("agents", ".ovp-update-789")} {
		if _, err := os.Lstat(filepath.Join(e.exeDir, gone)); !os.IsNotExist(err) {
			t.Errorf("stale %s was not removed", gone)
		}
	}
	for _, kept := range []string{filepath.Join("agents", "keep"), "ovp-update-no-dot"} {
		if _, err := os.Lstat(filepath.Join(e.exeDir, kept)); err != nil {
			t.Errorf("%s was removed: %v", kept, err)
		}
	}
	if linked {
		if _, err := os.Lstat(link); err != nil {
			t.Errorf("a symlink with the temporary prefix was removed: %v", err)
		}
		if _, err := os.Stat(filepath.Join(outside, "victim")); err != nil {
			t.Errorf("cleanup followed a symlink: %v", err)
		}
	}
}

func TestDestinationSymlinksAreNotFollowed(t *testing.T) {
	e := newEnv(t, "0.1.0")
	outside := filepath.Join(t.TempDir(), "victim")
	os.WriteFile(outside, []byte("victim"), 0o644)
	agents := filepath.Join(e.exeDir, "agents")
	os.Mkdir(agents, 0o755)
	if err := os.Symlink(outside, filepath.Join(agents, "ovp-agent_0.2.0_linux_amd64")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if code := e.run(); code != 0 {
		t.Fatalf("exit %d\n%s", code, e.out.String())
	}
	if b, _ := os.ReadFile(outside); string(b) != "victim" {
		t.Errorf("the symlink target was overwritten: %q", b)
	}
	dst := filepath.Join(agents, "ovp-agent_0.2.0_linux_amd64")
	fi, err := os.Lstat(dst)
	if err != nil || !fi.Mode().IsRegular() {
		t.Fatalf("%s is not a regular file: %v, %v", dst, fi, err)
	}
	if b, _ := os.ReadFile(dst); string(b) != "bundled-agent" {
		t.Errorf("bundled agent = %q", b)
	}
}

func TestSymlinkedAgentsDirIsNotWrittenThrough(t *testing.T) {
	for _, inside := range []bool{false, true} {
		e := newEnv(t, "0.1.0")
		target := t.TempDir()
		link := target
		if inside { // a relative link that stays below the executable's directory
			target, link = filepath.Join(e.exeDir, "elsewhere"), "elsewhere"
			os.Mkdir(target, 0o755)
		}
		if err := os.Symlink(link, filepath.Join(e.exeDir, "agents")); err != nil {
			t.Skipf("symlinks unavailable: %v", err)
		}
		// The binary is already replaced when the agents are installed, so a
		// refused agents/ only warns.
		if code := e.run(); code != 0 {
			t.Errorf("inside=%v: exit %d, want 0", inside, code)
		}
		e.wantOutput(t, "Warning", "bundled agent binaries could not be installed")
		if entries, _ := os.ReadDir(target); len(entries) != 0 {
			t.Errorf("inside=%v: files were written through the symlink: %v", inside, entries)
		}
		e.noLeftovers(t)
	}
}

func TestMirrorCredentialsAreNotPrinted(t *testing.T) {
	const mirror = "https://usr-secret:pw-secret@mirror.example"
	e := newEnv(t, "0.1.0")
	e.opts.GitHub.Mirror = mirror
	if code := e.run(); code != 0 {
		t.Fatalf("exit %d\n%s", code, e.out.String())
	}
	success := e.out.String()
	e = newEnv(t, "0.1.0")
	e.opts.GitHub.Mirror = mirror
	e.gh.Replace("ovp-hub_0.2.0_linux_armv7.tar.gz", []byte("tampered"))
	if code := e.run(); code != 1 {
		t.Errorf("exit %d, want 1", code)
	}
	for name, out := range map[string]string{"success": success, "failure": e.out.String()} {
		if strings.Contains(out, "secret") {
			t.Errorf("%s output leaks mirror credentials:\n%s", name, out)
		}
	}
}

func TestPackageInstallPrintsTheUpgradeCommand(t *testing.T) {
	e := newEnv(t, "0.1.0")
	e.opts.Binary = "ovp-agent"
	e.opts.InstallType = "package"
	e.opts.UpgradeHint = "scoop update ovp-agent"
	if code := e.run(); code != 0 {
		t.Errorf("exit %d, want 0", code)
	}
	e.wantOutput(t, "Latest version:  0.2.0",
		"This ovp-agent was installed by a package manager. Upgrade it with:\n  scoop update ovp-agent\n")
	if len(e.replaced) != 0 || len(e.gh.Requests()) != 1 {
		t.Error("a package-managed install must not download or replace anything")
	}
}

// "update --check" on a managed install must not suggest "ovp-agent update",
// which would only print the guidance again.
func TestManagedInstallCheckOnlyPrintsTheGuidance(t *testing.T) {
	for typ, want := range map[string]string{
		"docker":  "docker pull ghcr.io/tsix2019/omniviewplus-agent:0.2.0",
		"package": "Upgrade it with:\n  scoop update ovp-agent\n",
	} {
		e := newEnv(t, "0.1.0")
		e.opts.Binary = "ovp-agent"
		e.opts.CheckOnly = true
		e.opts.InstallType = typ
		e.opts.UpgradeHint = "scoop update ovp-agent"
		if code := e.run(); code != 0 {
			t.Errorf("%s: exit %d, want 0", typ, code)
		}
		e.wantOutput(t, "Latest version:  0.2.0", want)
		if strings.Contains(e.out.String(), "Run `ovp-agent update`") {
			t.Errorf("%s: --check must not suggest the self-upgrade:\n%s", typ, e.out.String())
		}
		if len(e.replaced) != 0 || len(e.gh.Requests()) != 1 {
			t.Errorf("%s: --check must not download or replace anything", typ)
		}
	}
}
