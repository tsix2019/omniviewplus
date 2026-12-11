package installer

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/tsix2019/omniviewplus/internal/ghrelease"
	"github.com/tsix2019/omniviewplus/internal/ghrelease/ghtest"
)

// A stand-in for ovp-agent: logs its arguments, and on a separate "env" line
// the tokens it received through the environment, then prints a version line.
const fakeAgentSh = `#!/bin/sh
printf '%s\n' "$*" >> "$OVP_FAKE_LOG"
if [ -n "${OVP_TOKEN:-}${OVP_ENROLL_TOKEN:-}" ]; then
  printf 'env OVP_TOKEN=%s OVP_ENROLL_TOKEN=%s\n' "${OVP_TOKEN:-}" "${OVP_ENROLL_TOKEN:-}" >> "$OVP_FAKE_LOG"
fi
echo "ovp-agent 9.9.9"
`

func hexSum(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

// platform returns the <os>_<arch> suffix install.sh must detect on this machine.
func platform() string {
	return runtime.GOOS + "_" + ghrelease.ArchName(runtime.GOARCH)
}

type shRun struct {
	code       int
	out        string
	installDir string
	log        string // arguments the fake agent was called with, one call per line
}

// lookSh returns the shell the script tests run under, or skips the test.
func lookSh(t *testing.T) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("install.sh targets Linux and macOS; Windows uses install.ps1")
	}
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("sh not found")
	}
	return sh
}

func runInstallSh(t *testing.T, hubURL string, args ...string) shRun {
	t.Helper()
	return runInstallShWith(t, "", nil, hubURL, args...)
}

// runInstallShWith runs the rendered script with OVP_INSTALL_DIR set to
// installDir (a fresh "bin" path when empty) and env added to the environment.
func runInstallShWith(t *testing.T, installDir string, env []string, hubURL string, args ...string) shRun {
	t.Helper()
	sh := lookSh(t)
	dir := t.TempDir()
	script := filepath.Join(dir, "install.sh")
	if err := os.WriteFile(script, []byte(render(installSh, hubURL)), 0o755); err != nil {
		t.Fatal(err)
	}
	if installDir == "" {
		installDir = filepath.Join(dir, "bin")
	}
	r := shRun{installDir: installDir}
	logPath := filepath.Join(dir, "agent.log")
	cmd := exec.Command(sh, append([]string{script}, args...)...)
	cmd.Env = append(os.Environ(), "OVP_INSTALL_DIR="+r.installDir, "OVP_FAKE_LOG="+logPath)
	cmd.Env = append(cmd.Env, env...)
	out, err := cmd.CombinedOutput()
	r.out = string(out)
	if ee, ok := err.(*exec.ExitError); ok {
		r.code = ee.ExitCode()
	} else if err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(logPath); err == nil {
		r.log = string(b)
	}
	return r
}

// fakeHub serves the given files under /dl/.
func fakeHub(t *testing.T, files map[string][]byte) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, ok := files[strings.TrimPrefix(r.URL.Path, "/dl/")]
		if !ok || !strings.HasPrefix(r.URL.Path, "/dl/") {
			http.NotFound(w, r)
			return
		}
		w.Write(data)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestInstallShFromHub(t *testing.T) {
	agent := []byte(fakeAgentSh)
	newest := "ovp-agent_9.9.9_" + platform()
	sums := fmt.Sprintf("%s  ovp-agent_9.9.8_%s\n%s  %s\n%s  ovp-agent_9.9.9_plan9_vax\n",
		strings.Repeat("0", 64), platform(), hexSum(agent), newest, strings.Repeat("1", 64))
	hub := fakeHub(t, map[string][]byte{"SHA256SUMS": []byte(sums), newest: agent})

	r := runInstallSh(t, hub.URL, "--token", "tok-123", "--name=web 1")
	if r.code != 0 {
		t.Fatalf("exit %d\n%s", r.code, r.out)
	}
	// The script only downloads, verifies and calls "ovp-agent install" from
	// the temporary copy; copying the binary into place is the agent's job.
	if _, err := os.Stat(r.installDir); !os.IsNotExist(err) {
		t.Error("the script must not copy the binary itself when a service is registered")
	}
	// The hub address rendered into the script is used when --hub is omitted.
	// The token travels in OVP_TOKEN, not on the command line where every
	// local user could read it from the process list.
	want := "install --hub " + hub.URL + " --name web 1\nenv OVP_TOKEN=tok-123 OVP_ENROLL_TOKEN=\n"
	if !strings.Contains(r.log, want) {
		t.Errorf("agent was not asked to register the service.\nwant lines:\n%s\ngot:\n%s", want, r.log)
	}
	for _, line := range strings.Split(r.log, "\n") {
		if !strings.HasPrefix(line, "env ") && strings.Contains(line, "tok-123") {
			t.Errorf("the token was passed as an argument: %q", line)
		}
	}
	if strings.Contains(r.out, "tok-123") {
		t.Error("the token must not be echoed")
	}
}

func TestInstallShRejectsTamperedDownload(t *testing.T) {
	name := "ovp-agent_9.9.9_" + platform()
	sums := hexSum([]byte(fakeAgentSh)) + "  " + name + "\n"
	hub := fakeHub(t, map[string][]byte{"SHA256SUMS": []byte(sums), name: []byte("#!/bin/sh\necho pwned\n")})

	r := runInstallSh(t, hub.URL, "--token", "tok-123")
	if r.code == 0 || !strings.Contains(r.out, "SHA-256 mismatch") {
		t.Fatalf("exit %d\n%s", r.code, r.out)
	}
	if _, err := os.Stat(filepath.Join(r.installDir, "ovp-agent")); !os.IsNotExist(err) {
		t.Fatal("a tampered binary must not be installed")
	}
	if r.log != "" {
		t.Fatalf("a tampered binary must not be executed, but it ran: %s", r.log)
	}
}

// Lines that only resemble the wanted entry must not be picked, even when
// they come last: the file name has to be well formed and the hash strict.
func TestInstallShIgnoresMalformedSums(t *testing.T) {
	agent := []byte(fakeAgentSh)
	good := "ovp-agent_9.9.9_" + platform()
	bad := []byte("#!/bin/sh\necho pwned >> \"$OVP_FAKE_LOG\"\n")
	sum := hexSum(bad)
	sums := hexSum(agent) + "  " + good + "\n" +
		sum + "  ../ovp-agent_9.9.10_" + platform() + "\n" + // path
		sum + "  xovp-agent_9.9.10_" + platform() + "\n" + // prefix
		sum + "  ovp-agent_9.9.10_" + platform() + ".sig\n" + // suffix
		sum + "  ovp-agent_9_9_" + platform() + "\n" + // "_" in the version
		strings.ToUpper(sum) + "  ovp-agent_9.9.11_" + platform() + "\n" + // upper-case hash
		sum + " ovp-agent_9.9.12_" + platform() + "\n" + // one space
		sum + "  ovp-agent_9.9.13_" + platform() + " \n" + // trailing space
		sum + "  ovp-agent_9.9.14_" + platform() + "\r\n" // CRLF
	files := map[string][]byte{"SHA256SUMS": []byte(sums), good: agent}
	for _, v := range []string{"9.9.10", "9.9.11", "9.9.12", "9.9.13", "9.9.14"} {
		files["ovp-agent_"+v+"_"+platform()] = bad
	}
	hub := fakeHub(t, files)

	r := runInstallSh(t, hub.URL, "--no-service")
	if r.code != 0 {
		t.Fatalf("exit %d\n%s", r.code, r.out)
	}
	if b, _ := os.ReadFile(filepath.Join(r.installDir, "ovp-agent")); string(b) != fakeAgentSh {
		t.Fatalf("a malformed SHA256SUMS line was used:\n%s", r.out)
	}
	if !strings.Contains(r.out, "downloaded "+good) || strings.Contains(r.log, "pwned") {
		t.Errorf("wrong file:\n%s\nlog: %s", r.out, r.log)
	}
}

// A file name listed twice is ambiguous and treated as not listed, so the
// script goes on to GitHub instead of picking one of the two hashes.
func TestInstallShDuplicateSumsLineIsNotListed(t *testing.T) {
	agent := []byte(fakeAgentSh)
	name := "ovp-agent_9.9.9_" + platform()
	sums := hexSum(agent) + "  " + name + "\n" + strings.Repeat("3", 64) + "  " + name + "\n"
	hub := fakeHub(t, map[string][]byte{"SHA256SUMS": []byte(sums), name: agent})
	gh := fakeHub(t, nil)

	r := runInstallSh(t, hub.URL, "--no-service", "--github-mirror", gh.URL)
	if r.code == 0 || !strings.Contains(r.out, "trying GitHub Releases") {
		t.Fatalf("exit %d\n%s", r.code, r.out)
	}
	if _, err := os.Stat(filepath.Join(r.installDir, "ovp-agent")); !os.IsNotExist(err) {
		t.Fatal("installed from an ambiguous SHA256SUMS")
	}
}

func TestInstallShFallsBackToGitHubThroughMirror(t *testing.T) {
	hub := fakeHub(t, nil) // hub has no agent files
	archiveName := "ovp-agent_9.9.9_" + platform() + ".tar.gz"
	archive := ghtest.TarGz(map[string][]byte{"ovp-agent": []byte(fakeAgentSh), "LICENSE": []byte("x")})
	sums := hexSum(archive) + "  " + archiveName + "\n" + strings.Repeat("2", 64) + "  SHA256SUMS.sig\n"
	const base = "/https://github.com/tsix2019/omniviewplus/releases/latest/download/"
	mirror := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case base + "SHA256SUMS":
			w.Write([]byte(sums))
		case base + archiveName:
			w.Write(archive)
		default:
			http.NotFound(w, r)
		}
	}))
	defer mirror.Close()

	r := runInstallSh(t, hub.URL, "--no-service", "--github-mirror", mirror.URL+"/")
	if r.code != 0 {
		t.Fatalf("exit %d\n%s", r.code, r.out)
	}
	bin := filepath.Join(r.installDir, "ovp-agent")
	if b, _ := os.ReadFile(bin); string(b) != fakeAgentSh {
		t.Fatal("binary from the GitHub archive was not installed")
	}
	if info, err := os.Stat(bin); err != nil || info.Mode().Perm() != 0o755 {
		t.Errorf("installed binary must have mode 0755, got %v (%v)", info.Mode(), err)
	}
	if strings.Contains(r.log, "install") {
		t.Errorf("--no-service must skip service registration, got: %s", r.log)
	}
}

func TestInstallShGitHubTamperedArchiveFails(t *testing.T) {
	hub := fakeHub(t, nil)
	archiveName := "ovp-agent_9.9.9_" + platform() + ".tar.gz"
	archive := ghtest.TarGz(map[string][]byte{"ovp-agent": []byte(fakeAgentSh)})
	sums := strings.Repeat("4", 64) + "  " + archiveName + "\n"
	const base = "/https://github.com/tsix2019/omniviewplus/releases/latest/download/"
	mirror := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case base + "SHA256SUMS":
			w.Write([]byte(sums))
		case base + archiveName:
			w.Write(archive)
		default:
			http.NotFound(w, r)
		}
	}))
	defer mirror.Close()

	r := runInstallSh(t, hub.URL, "--no-service", "--github-mirror", mirror.URL)
	if r.code == 0 || !strings.Contains(r.out, "SHA-256 mismatch") {
		t.Fatalf("exit %d\n%s", r.code, r.out)
	}
	if _, err := os.Stat(filepath.Join(r.installDir, "ovp-agent")); !os.IsNotExist(err) {
		t.Fatal("a tampered archive must not be installed")
	}
}

// Without any SHA-256 tool the script stops before downloading anything; it
// never installs an unverified binary.
func TestInstallShNeedsHashTool(t *testing.T) {
	lookSh(t)
	bin := t.TempDir()
	for _, tool := range []string{"uname", "dd", "od", "hexdump", "tr", "id", "cat", "curl", "wget", "awk", "cut", "sed",
		"mktemp", "chmod", "chown", "rm", "rmdir", "mkdir", "cp", "mv", "basename", "tar", "find"} {
		if p, err := exec.LookPath(tool); err == nil {
			if err := os.Symlink(p, filepath.Join(bin, tool)); err != nil {
				t.Fatal(err)
			}
		}
	}
	agent := []byte(fakeAgentSh)
	name := "ovp-agent_9.9.9_" + platform()
	hub := fakeHub(t, map[string][]byte{"SHA256SUMS": []byte(hexSum(agent) + "  " + name + "\n"), name: agent})

	r := runInstallShWith(t, "", []string{"PATH=" + bin}, hub.URL, "--no-service")
	if r.code == 0 || !strings.Contains(r.out, "need sha256sum, shasum or openssl") {
		t.Fatalf("exit %d\n%s", r.code, r.out)
	}
	if _, err := os.Stat(filepath.Join(r.installDir, "ovp-agent")); !os.IsNotExist(err) {
		t.Fatal("installed without verification")
	}
}

func TestInstallShDryRunChangesNothing(t *testing.T) {
	r := runInstallSh(t, "", "--hub", "https://mon.example.com/", "--enroll-token", "enr-secret", "--dry-run")
	if r.code != 0 {
		t.Fatalf("exit %d\n%s", r.code, r.out)
	}
	for _, want := range []string{"[dry-run]", strings.Replace(platform(), "_", "/", 1), "https://mon.example.com/dl/SHA256SUMS"} {
		if !strings.Contains(r.out, want) {
			t.Errorf("dry-run output lacks %q:\n%s", want, r.out)
		}
	}
	if strings.Contains(r.out, "enr-secret") {
		t.Error("dry-run must not print the token")
	}
	if _, err := os.Stat(r.installDir); !os.IsNotExist(err) {
		t.Error("dry-run created the install directory")
	}
}

func TestInstallShUninstall(t *testing.T) {
	// Install first, then uninstall with the same install dir.
	agent := []byte(fakeAgentSh)
	name := "ovp-agent_9.9.9_" + platform()
	hub := fakeHub(t, map[string][]byte{"SHA256SUMS": []byte(hexSum(agent) + "  " + name + "\n"), name: agent})
	r := runInstallSh(t, hub.URL, "--no-service")
	if r.code != 0 {
		t.Fatalf("install: exit %d\n%s", r.code, r.out)
	}
	// Uninstall removes only the ovp-agent file in the install directory.
	other := filepath.Join(r.installDir, "ovp-agent-other")
	if err := os.WriteFile(other, []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}

	sh, _ := exec.LookPath("sh")
	script := filepath.Join(t.TempDir(), "install.sh")
	os.WriteFile(script, []byte(render(installSh, hub.URL)), 0o755)
	logPath := filepath.Join(t.TempDir(), "agent.log")
	cmd := exec.Command(sh, script, "--uninstall")
	cmd.Env = append(os.Environ(), "OVP_INSTALL_DIR="+r.installDir, "OVP_FAKE_LOG="+logPath)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("uninstall: %v\n%s", err, out)
	}
	if _, err := os.Stat(filepath.Join(r.installDir, "ovp-agent")); !os.IsNotExist(err) {
		t.Error("binary still present after --uninstall")
	}
	if _, err := os.Stat(other); err != nil {
		t.Errorf("--uninstall removed an unrelated file: %v", err)
	}
	if b, _ := os.ReadFile(logPath); !strings.Contains(string(b), "uninstall\n") {
		t.Errorf("ovp-agent uninstall was not called: %q", b)
	}
}

func TestInstallShArgumentErrors(t *testing.T) {
	for name, args := range map[string][]string{
		"unknown flag":      {"--hub", "https://x.example", "--token", "t", "--frobnicate"},
		"missing value":     {"--hub"},
		"no hub":            {"--token", "t"},
		"no token":          {"--hub", "https://x.example"},
		"bad scheme":        {"--hub", "ftp://x.example", "--token", "t"},
		"bad mirror scheme": {"--hub", "https://x.example", "--token", "t", "--github-mirror", "file:///etc"},
	} {
		r := runInstallSh(t, "", args...)
		if r.code == 0 || !strings.Contains(r.out, "ovp-install: error:") {
			t.Errorf("%s: exit %d, output:\n%s", name, r.code, r.out)
		}
	}
	// An unknown option's value is not echoed: it may be a mistyped token.
	r := runInstallSh(t, "", "--hub", "https://x.example", "--tokn=s3cret")
	if r.code == 0 || strings.Contains(r.out, "s3cret") {
		t.Errorf("exit %d, output:\n%s", r.code, r.out)
	}
}

func TestRenderReplacesPlaceholder(t *testing.T) {
	out := render(installSh, "https://mon.example.com")
	if strings.Contains(out, "@@HUB_URL@@") || !strings.Contains(out, "HUB_DEFAULT='https://mon.example.com'") {
		t.Fatal("placeholder was not rendered")
	}
}

func TestTemplateHasOnePlaceholder(t *testing.T) {
	if n := strings.Count(installSh, hubPlaceholder); n != 1 {
		t.Fatalf("install.sh holds %d placeholders, want exactly one", n)
	}
	if !strings.Contains(installSh, "HUB_DEFAULT='"+hubPlaceholder+"'\n") {
		t.Fatal("the placeholder must be the whole single-quoted value of HUB_DEFAULT")
	}
}

// render never lets a value break out of the single quotes around it: an
// address with a quote, a backslash, a backtick or a line break is dropped,
// and the script then requires --hub.
func TestRenderRefusesUnsafeURL(t *testing.T) {
	for _, u := range []string{
		"https://x.example/'; rm -rf / #",
		"https://x.example/\nrm -rf /",
		"https://x.example/\r",
		`https://x.example/\`,
		"https://x.example/`id`",
	} {
		out := render(installSh, u)
		if !strings.Contains(out, "HUB_DEFAULT=''\n") || strings.Contains(out, "x.example") {
			t.Errorf("render(%q) did not drop the address", u)
		}
	}
}

func TestInstallShUnsafeRenderedURLNeedsHub(t *testing.T) {
	r := runInstallSh(t, "https://x.example/'; echo injected; '", "--token", "t")
	if r.code == 0 || strings.Contains(r.out, "injected") || !strings.Contains(r.out, "--hub is required") {
		t.Errorf("exit %d, output:\n%s", r.code, r.out)
	}
}
