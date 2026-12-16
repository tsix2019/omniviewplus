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
	"sync"
	"testing"

	"github.com/tsix2019/omniviewplus/internal/ghrelease"
	"github.com/tsix2019/omniviewplus/internal/ghrelease/ghtest"
)

// The fake ovp-agent is this test binary itself: install.sh and install.ps1
// refuse to run anything but a native executable, so a script cannot stand
// in. Run under the name ovp-agent (ovp-agent.exe on Windows), it logs its
// arguments as a quoted list (see argv) and, on a separate "env" line, the
// tokens it received through the environment, then prints a version line.
func TestMain(m *testing.M) {
	if name := filepath.Base(os.Args[0]); name == "ovp-agent" || name == "ovp-agent.exe" {
		fakeAgentMain()
	}
	os.Exit(m.Run())
}

func fakeAgentMain() {
	if f, err := os.OpenFile(os.Getenv("OVP_FAKE_LOG"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644); err == nil {
		fmt.Fprintf(f, "%q\n", os.Args[1:])
		if tok, enr := os.Getenv("OVP_TOKEN"), os.Getenv("OVP_ENROLL_TOKEN"); tok+enr != "" {
			fmt.Fprintf(f, "env OVP_TOKEN=%s OVP_ENROLL_TOKEN=%s\n", tok, enr)
		}
		f.Close()
	}
	// OVP_FAKE_OWNER_LOG: also note who owns the running file (see
	// fileOwner), as "ovp-agent install" checks that before it goes on.
	if p := os.Getenv("OVP_FAKE_OWNER_LOG"); p != "" && fileOwner != nil {
		if exe, err := os.Executable(); err == nil {
			if f, err := os.OpenFile(p, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644); err == nil {
				fmt.Fprintf(f, "%s %s\n", strings.Join(os.Args[1:2], ""), fileOwner(exe))
				f.Close()
			}
		}
	}
	fmt.Println("ovp-agent 9.9.9")
	os.Exit(0)
}

// fileOwner describes the owner and mode of a file; set on Unix only.
var fileOwner func(path string) string

// argv returns the log line of the fake agent for a call with args. Every
// argument is quoted, so argument boundaries are part of the comparison.
func argv(args ...string) string {
	return fmt.Sprintf("%q\n", args)
}

var (
	fakeAgentOnce  sync.Once
	fakeAgentBytes []byte
	fakeAgentErr   error
)

// fakeAgent returns the contents of the fake ovp-agent (see TestMain). It
// skips the test where install.sh cannot run.
func fakeAgent(t *testing.T) []byte {
	t.Helper()
	lookSh(t)
	return testBinary(t)
}

// testBinary returns the contents of this test binary, the fake ovp-agent.
func testBinary(t *testing.T) []byte {
	t.Helper()
	fakeAgentOnce.Do(func() {
		exe, err := os.Executable()
		if err != nil {
			fakeAgentErr = err
			return
		}
		fakeAgentBytes, fakeAgentErr = os.ReadFile(exe)
	})
	if fakeAgentErr != nil {
		t.Fatal(fakeAgentErr)
	}
	return fakeAgentBytes
}

// scriptAgent is not a native executable; install.sh must never run it.
const scriptAgent = `#!/bin/sh
printf '%s\n' "$*" >> "$OVP_FAKE_LOG"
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

// agentHub serves the fake agent as the only ovp-agent for this platform.
func agentHub(t *testing.T) (*httptest.Server, []byte) {
	t.Helper()
	agent := fakeAgent(t)
	name := "ovp-agent_9.9.9_" + platform()
	return fakeHub(t, map[string][]byte{"SHA256SUMS": []byte(hexSum(agent) + "  " + name + "\n"), name: agent}), agent
}

// toolDir returns a directory of symlinks to the tools install.sh uses,
// leaving out the ones named in except, for use as PATH.
func toolDir(t *testing.T, except ...string) string {
	t.Helper()
	bin := t.TempDir()
	skip := map[string]bool{}
	for _, e := range except {
		skip[e] = true
	}
	for _, tool := range []string{"uname", "dd", "od", "hexdump", "tr", "id", "cat", "curl", "wget", "uclient-fetch",
		"awk", "cut", "sed", "mktemp", "chmod", "chown", "rm", "rmdir", "mkdir", "cp", "mv", "basename", "tar",
		"find", "sha256sum", "shasum", "openssl", "readlink"} {
		if skip[tool] {
			continue
		}
		if p, err := exec.LookPath(tool); err == nil {
			if err := os.Symlink(p, filepath.Join(bin, tool)); err != nil {
				t.Fatal(err)
			}
		}
	}
	return bin
}

func TestInstallShFromHub(t *testing.T) {
	agent := fakeAgent(t)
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
	want := argv("install", "--hub", hub.URL, "--name", "web 1") + "env OVP_TOKEN=tok-123 OVP_ENROLL_TOKEN=\n"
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

// --enable-docker and --enable-smart reach "ovp-agent install" unchanged;
// without them nothing is passed, so the agent keeps the stored choice.
func TestInstallShPassesPrivilegeFlags(t *testing.T) {
	hub, _ := agentHub(t)
	r := runInstallSh(t, hub.URL, "--token", "tok", "--enable-smart", "--enable-docker")
	if r.code != 0 {
		t.Fatalf("exit %d\n%s", r.code, r.out)
	}
	if want := argv("install", "--hub", hub.URL, "--enable-docker", "--enable-smart"); !strings.Contains(r.log, want) {
		t.Errorf("want line:\n%s\ngot:\n%s", want, r.log)
	}
	r = runInstallSh(t, hub.URL, "--token", "tok")
	if r.code != 0 || strings.Contains(r.log, "--enable-") {
		t.Errorf("exit %d; the flags were passed without being asked for:\n%s", r.code, r.log)
	}
	r = runInstallSh(t, hub.URL, "--help")
	for _, want := range []string{"--enable-docker", "--enable-smart", "--disable-docker", "--disable-smart", "root-equivalent",
		"--enable-journal", "--disable-journal", "systemd-journal", "OVP_SYSTEM_LOGS=true"} {
		if r.code != 0 || !strings.Contains(r.out, want) {
			t.Errorf("--help does not document %s:\n%s", want, r.out)
		}
	}
}

// A grant is taken back through the script, which runs a fresh root-owned
// download, instead of running the service-owned binary as root.
func TestInstallShRevokesPrivileges(t *testing.T) {
	hub, _ := agentHub(t)
	for _, c := range []struct {
		args []string
		want []string
	}{
		{[]string{"--disable-docker", "--disable-smart"}, []string{"--enable-docker=false", "--enable-smart=false"}},
		{[]string{"--enable-docker=false", "--enable-smart=0"}, []string{"--enable-docker=false", "--enable-smart=false"}},
		{[]string{"--enable-docker=true", "--disable-smart"}, []string{"--enable-docker", "--enable-smart=false"}},
		// The last word wins, as for the agent's own flags.
		{[]string{"--enable-docker", "--disable-docker"}, []string{"--enable-docker=false"}},
		// --enable-journal (P5-a) follows the same pattern, after the other two.
		{[]string{"--enable-journal"}, []string{"--enable-journal"}},
		{[]string{"--enable-journal=true", "--enable-docker"}, []string{"--enable-docker", "--enable-journal"}},
		{[]string{"--disable-journal"}, []string{"--enable-journal=false"}},
		{[]string{"--enable-journal=0", "--disable-smart"}, []string{"--enable-smart=false", "--enable-journal=false"}},
		{[]string{"--enable-journal", "--disable-journal"}, []string{"--enable-journal=false"}},
	} {
		r := runInstallSh(t, hub.URL, append([]string{"--token", "tok"}, c.args...)...)
		if r.code != 0 {
			t.Fatalf("%q: exit %d\n%s", c.args, r.code, r.out)
		}
		if want := argv(append([]string{"install", "--hub", hub.URL}, c.want...)...); !strings.Contains(r.log, want) {
			t.Errorf("%q: want line:\n%s\ngot:\n%s", c.args, want, r.log)
		}
	}
	r := runInstallSh(t, hub.URL, "--token", "tok", "--enable-docker=maybe")
	if r.code == 0 || !strings.Contains(r.out, "--enable-docker takes true or false") || r.log != "" {
		t.Errorf("a bad value must stop the script before the agent runs: exit %d\n%s\nagent log: %s", r.code, r.out, r.log)
	}
	r = runInstallSh(t, hub.URL, "--token", "tok", "--enable-journal=maybe")
	if r.code == 0 || !strings.Contains(r.out, "--enable-journal takes true or false") || r.log != "" {
		t.Errorf("a bad value must stop the script before the agent runs: exit %d\n%s\nagent log: %s", r.code, r.out, r.log)
	}
	for flag, want := range map[string]string{
		"--enable-journal":  "[dry-run] let the service read the system journal (--enable-journal",
		"--disable-journal": "[dry-run] take back the system journal access (--disable-journal)",
	} {
		r = runInstallSh(t, "", "--hub", "https://mon.example.com", "--token", "tok", flag, "--dry-run")
		if r.code != 0 || !strings.Contains(r.out, want) {
			t.Errorf("dry-run with %s does not say %q: exit %d\n%s", flag, want, r.code, r.out)
		}
	}
}

// --probe-write (decision D7) reaches "ovp-agent install", which keeps it in
// the configuration file; --probe-write=false turns it off again, and
// without the option the stored choice stays.
func TestInstallShPassesProbeWrite(t *testing.T) {
	hub, _ := agentHub(t)
	for _, c := range []struct {
		args []string
		want []string
	}{
		{[]string{"--probe-write"}, []string{"--probe-write"}},
		{[]string{"--probe-write=true"}, []string{"--probe-write"}},
		{[]string{"--probe-write=false"}, []string{"--probe-write=false"}},
		{[]string{"--probe-write=0"}, []string{"--probe-write=false"}},
		// The last word wins.
		{[]string{"--probe-write", "--probe-write=false"}, []string{"--probe-write=false"}},
		{[]string{"--probe-write", "--enable-docker"}, []string{"--enable-docker", "--probe-write"}},
	} {
		r := runInstallSh(t, hub.URL, append([]string{"--token", "tok"}, c.args...)...)
		if r.code != 0 {
			t.Fatalf("%q: exit %d\n%s", c.args, r.code, r.out)
		}
		if want := argv(append([]string{"install", "--hub", hub.URL}, c.want...)...); !strings.Contains(r.log, want) {
			t.Errorf("%q: want line:\n%s\ngot:\n%s", c.args, want, r.log)
		}
	}
	r := runInstallSh(t, hub.URL, "--token", "tok")
	if r.code != 0 || strings.Contains(r.log, "--probe-write") {
		t.Errorf("exit %d; --probe-write was passed without being asked for:\n%s", r.code, r.log)
	}
	r = runInstallSh(t, hub.URL, "--token", "tok", "--probe-write=maybe")
	if r.code == 0 || !strings.Contains(r.out, "--probe-write takes true or false") || r.log != "" {
		t.Errorf("a bad value must stop the script before the agent runs: exit %d\n%s\nagent log: %s", r.code, r.out, r.log)
	}
	r = runInstallSh(t, hub.URL, "--help")
	for _, want := range []string{"--probe-write ", "--probe-write=false"} {
		if r.code != 0 || !strings.Contains(r.out, want) {
			t.Errorf("--help does not document %s:\n%s", want, r.out)
		}
	}
	r = runInstallSh(t, "", "--hub", "https://mon.example.com", "--token", "tok", "--probe-write", "--dry-run")
	if r.code != 0 || !strings.Contains(r.out, "[dry-run] let multistep probes send write requests (--probe-write)") {
		t.Errorf("dry-run does not mention --probe-write: exit %d\n%s", r.code, r.out)
	}
}

// The panel's command can hand the token over in the environment:
// curl … | sudo OVP_TOKEN=… sh -s -- --hub …; --token still wins.
func TestInstallShTokenFromEnvironment(t *testing.T) {
	hub, _ := agentHub(t)

	r := runInstallShWith(t, "", []string{"OVP_ENROLL_TOKEN=enr-env"}, hub.URL)
	if r.code != 0 {
		t.Fatalf("exit %d\n%s", r.code, r.out)
	}
	if want := argv("install", "--hub", hub.URL) + "env OVP_TOKEN= OVP_ENROLL_TOKEN=enr-env\n"; !strings.Contains(r.log, want) {
		t.Errorf("want lines:\n%s\ngot:\n%s", want, r.log)
	}
	if strings.Contains(r.out, "enr-env") {
		t.Error("the token must not be echoed")
	}

	r = runInstallShWith(t, "", []string{"OVP_TOKEN=tok-env"}, hub.URL)
	if r.code != 0 {
		t.Fatalf("exit %d\n%s", r.code, r.out)
	}
	if want := argv("install", "--hub", hub.URL) + "env OVP_TOKEN=tok-env OVP_ENROLL_TOKEN=\n"; !strings.Contains(r.log, want) {
		t.Errorf("want lines:\n%s\ngot:\n%s", want, r.log)
	}

	r = runInstallShWith(t, "", []string{"OVP_TOKEN=tok-env"}, hub.URL, "--token", "tok-flag")
	if r.code != 0 {
		t.Fatalf("exit %d\n%s", r.code, r.out)
	}
	if want := argv("install", "--hub", hub.URL) + "env OVP_TOKEN=tok-flag OVP_ENROLL_TOKEN=\n"; !strings.Contains(r.log, want) {
		t.Errorf("want lines:\n%s\ngot:\n%s", want, r.log)
	}
}

func TestInstallShRejectsTamperedDownload(t *testing.T) {
	agent := fakeAgent(t)
	name := "ovp-agent_9.9.9_" + platform()
	sums := hexSum(agent) + "  " + name + "\n"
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

// A file that verifies but is not an ELF executable is never run on Linux.
func TestInstallShRejectsNonELF(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("the ELF check applies to Linux")
	}
	name := "ovp-agent_9.9.9_" + platform()
	hub := fakeHub(t, map[string][]byte{
		"SHA256SUMS": []byte(hexSum([]byte(scriptAgent)) + "  " + name + "\n"),
		name:         []byte(scriptAgent),
	})

	r := runInstallSh(t, hub.URL, "--token", "tok-123")
	if r.code == 0 || !strings.Contains(r.out, "not an ELF executable") {
		t.Fatalf("exit %d\n%s", r.code, r.out)
	}
	if r.log != "" {
		t.Fatalf("a non-ELF file was executed: %s", r.log)
	}
}

// Lines that only resemble the wanted entry must not be picked, even when
// they come last: the file name has to be well formed and the hash strict.
func TestInstallShIgnoresMalformedSums(t *testing.T) {
	agent := fakeAgent(t)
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
	if b, _ := os.ReadFile(filepath.Join(r.installDir, "ovp-agent")); string(b) != string(agent) {
		t.Fatalf("a malformed SHA256SUMS line was used:\n%s", r.out)
	}
	if !strings.Contains(r.out, "downloaded "+good) || strings.Contains(r.log, "pwned") {
		t.Errorf("wrong file:\n%s\nlog: %s", r.out, r.log)
	}
}

// A file name listed twice is ambiguous and treated as not listed, so the
// script goes on to GitHub instead of picking one of the two hashes.
func TestInstallShDuplicateSumsLineIsNotListed(t *testing.T) {
	agent := fakeAgent(t)
	name := "ovp-agent_9.9.9_" + platform()
	sums := hexSum(agent) + "  " + name + "\n" + strings.Repeat("3", 64) + "  " + name + "\n"
	hub := fakeHub(t, map[string][]byte{"SHA256SUMS": []byte(sums), name: agent})
	gh := fakeHub(t, nil)

	r := runInstallSh(t, hub.URL, "--no-service", "--github-mirror", gh.URL)
	if r.code == 0 || !strings.Contains(r.out, "from the hub; trying GitHub") {
		t.Fatalf("exit %d\n%s", r.code, r.out)
	}
	if _, err := os.Stat(filepath.Join(r.installDir, "ovp-agent")); !os.IsNotExist(err) {
		t.Fatal("installed from an ambiguous SHA256SUMS")
	}
}

// githubMirror serves a release under the mirror prefix.
func githubMirror(t *testing.T, files map[string][]byte) *httptest.Server {
	t.Helper()
	const base = "/https://github.com/tsix2019/omniviewplus/releases/latest/download/"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, ok := files[strings.TrimPrefix(r.URL.Path, base)]
		if !ok || !strings.HasPrefix(r.URL.Path, base) {
			http.NotFound(w, r)
			return
		}
		w.Write(data)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestInstallShFallsBackToGitHubThroughMirror(t *testing.T) {
	agent := fakeAgent(t)
	hub := fakeHub(t, nil) // hub has no agent files
	archiveName := "ovp-agent_9.9.9_" + platform() + ".tar.gz"
	archive := ghtest.TarGz(map[string][]byte{"ovp-agent": agent, "LICENSE": []byte("x")})
	sums := hexSum(archive) + "  " + archiveName + "\n" + strings.Repeat("2", 64) + "  SHA256SUMS.sig\n"
	mirror := githubMirror(t, map[string][]byte{"SHA256SUMS": []byte(sums), archiveName: archive})

	r := runInstallSh(t, hub.URL, "--no-service", "--github-mirror", mirror.URL+"/")
	if r.code != 0 {
		t.Fatalf("exit %d\n%s", r.code, r.out)
	}
	bin := filepath.Join(r.installDir, "ovp-agent")
	if b, _ := os.ReadFile(bin); string(b) != string(agent) {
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
	agent := fakeAgent(t)
	hub := fakeHub(t, nil)
	archiveName := "ovp-agent_9.9.9_" + platform() + ".tar.gz"
	archive := ghtest.TarGz(map[string][]byte{"ovp-agent": agent})
	sums := strings.Repeat("4", 64) + "  " + archiveName + "\n"
	mirror := githubMirror(t, map[string][]byte{"SHA256SUMS": []byte(sums), archiveName: archive})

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
	hub, _ := agentHub(t)
	bin := toolDir(t, "sha256sum", "shasum", "openssl")

	r := runInstallShWith(t, "", []string{"PATH=" + bin}, hub.URL, "--no-service")
	if r.code == 0 || !strings.Contains(r.out, "need sha256sum, shasum or openssl") {
		t.Fatalf("exit %d\n%s", r.code, r.out)
	}
	if _, err := os.Stat(filepath.Join(r.installDir, "ovp-agent")); !os.IsNotExist(err) {
		t.Fatal("installed without verification")
	}
}

// Any wget that does not report itself as GNU Wget counts as BusyBox wget,
// which does not verify TLS certificates. With nothing else to download
// with, https is refused unless --insecure-download is given, and then a
// warning is printed; plain http goes ahead.
func TestInstallShBusyBoxWget(t *testing.T) {
	// Both stubs serve the fixtures by the last path element of the URL.
	// One answers --help and --version like BusyBox; the other prints
	// nothing, like a BusyBox built without usage texts.
	const serve = `printf '%s\n' "$*" >> "$WGET_LOG"
out=''
url=''
while [ $# -gt 0 ]; do
  case "$1" in
    -O) out=$2; shift 2 ;;
    -*) shift ;;
    *) url=$1; shift ;;
  esac
done
cp "$FIXTURES/${url##*/}" "$out"
`
	stubs := map[string]string{
		"banner": `#!/bin/sh
case "$1" in
  --help | --version) echo 'BusyBox v1.36.1 (2024-01-01 00:00:00 UTC) multi-call binary.' >&2; echo 'Usage: wget [-cqS] [-O FILE] URL...' >&2; exit 1 ;;
esac
` + serve,
		"silent": `#!/bin/sh
case "$1" in
  --help | --version) exit 1 ;;
esac
` + serve,
	}
	for kind, stub := range stubs {
		t.Run(kind, func(t *testing.T) { testNonGNUWget(t, stub) })
	}
}

func testNonGNUWget(t *testing.T, stub string) {
	agent := fakeAgent(t)
	name := "ovp-agent_9.9.9_" + platform()
	fixtures := t.TempDir()
	for file, data := range map[string][]byte{"SHA256SUMS": []byte(hexSum(agent) + "  " + name + "\n"), name: agent} {
		if err := os.WriteFile(filepath.Join(fixtures, file), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	bin := toolDir(t, "curl", "wget", "uclient-fetch")
	if err := os.WriteFile(filepath.Join(bin, "wget"), []byte(stub), 0o755); err != nil {
		t.Fatal(err)
	}
	run := func(hubURL string, args ...string) (shRun, string) {
		wgetLog := filepath.Join(t.TempDir(), "wget.log")
		env := []string{"PATH=" + bin, "FIXTURES=" + fixtures, "WGET_LOG=" + wgetLog}
		r := runInstallShWith(t, "", env, "", append([]string{"--hub", hubURL}, args...)...)
		b, _ := os.ReadFile(wgetLog)
		return r, string(b)
	}

	r, calls := run("https://hub.example", "--token", "tok-123")
	if r.code == 0 || !strings.Contains(r.out, "does not verify TLS certificates") || !strings.Contains(r.out, "--insecure-download") {
		t.Fatalf("exit %d\n%s", r.code, r.out)
	}
	if calls != "" || r.log != "" {
		t.Fatalf("downloaded or ran something before refusing:\nwget: %s\nagent: %s", calls, r.log)
	}

	r, calls = run("https://hub.example", "--no-service", "--insecure-download")
	if r.code != 0 || !strings.Contains(r.out, "WARNING: --insecure-download") {
		t.Fatalf("exit %d\n%s", r.code, r.out)
	}
	if b, _ := os.ReadFile(filepath.Join(r.installDir, "ovp-agent")); string(b) != string(agent) {
		t.Fatal("binary not installed with --insecure-download")
	}
	if !strings.Contains(calls, "https://hub.example/dl/"+name) || strings.Contains(calls, "-q") {
		t.Errorf("insecure downloads must not be quiet: %q", calls)
	}

	r, _ = run("http://hub.example", "--no-service")
	if r.code != 0 || strings.Contains(r.out, "WARNING") {
		t.Fatalf("plain http with a non-GNU wget: exit %d\n%s", r.code, r.out)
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

// uninstall runs install.sh --uninstall against installDir and returns the
// fake agent's log.
func uninstall(t *testing.T, hubURL, installDir string) string {
	t.Helper()
	sh := lookSh(t)
	script := filepath.Join(t.TempDir(), "install.sh")
	if err := os.WriteFile(script, []byte(render(installSh, hubURL)), 0o755); err != nil {
		t.Fatal(err)
	}
	logPath := filepath.Join(t.TempDir(), "agent.log")
	cmd := exec.Command(sh, script, "--uninstall")
	cmd.Env = append(os.Environ(), "OVP_INSTALL_DIR="+installDir, "OVP_FAKE_LOG="+logPath)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("uninstall: %v\n%s", err, out)
	}
	b, _ := os.ReadFile(logPath)
	return string(b)
}

func TestInstallShUninstall(t *testing.T) {
	// Install first, then uninstall with the same install dir.
	hub, _ := agentHub(t)
	r := runInstallSh(t, hub.URL, "--no-service")
	if r.code != 0 {
		t.Fatalf("install: exit %d\n%s", r.code, r.out)
	}
	// Uninstall removes only the ovp-agent file in the install directory.
	other := filepath.Join(r.installDir, "ovp-agent-other")
	if err := os.WriteFile(other, []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}

	log := uninstall(t, hub.URL, r.installDir)
	if _, err := os.Stat(filepath.Join(r.installDir, "ovp-agent")); !os.IsNotExist(err) {
		t.Error("binary still present after --uninstall")
	}
	if _, err := os.Stat(other); err != nil {
		t.Errorf("--uninstall removed an unrelated file: %v", err)
	}
	if log != "" {
		t.Errorf("--uninstall ran the installed binary: %q", log)
	}
}

// stubTools returns a directory of scripts named after the service manager
// tools that log their name and arguments to logPath, for use first on PATH.
func stubTools(t *testing.T, logPath string) string {
	t.Helper()
	dir := t.TempDir()
	for _, tool := range []string{"systemctl", "rc-service", "rc-update", "launchctl"} {
		script := "#!/bin/sh\nprintf '%s %s\\n' \"$(basename \"$0\")\" \"$*\" >>" + shQuote(logPath) + "\n"
		if err := os.WriteFile(filepath.Join(dir, tool), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func shQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

// --uninstall removes the service and the agent's files itself and never runs
// the installed binary: under systemd and OpenRC it belongs to the service
// user, who may have replaced it, and the script runs as root. OVP_TEST_ROOT
// (honoured only with OVP_INSTALL_DIR) moves the system paths into a
// temporary directory. The installed binaries are the fake agent, which logs
// any call.
func TestInstallShUninstallRemovesServiceWithoutRunningTheAgent(t *testing.T) {
	sh := lookSh(t)
	agent := testBinary(t)
	type layout struct {
		name    string
		files   map[string]string // relative path: content; "agent" is the fake agent, made executable
		links   map[string]string // relative path: symlink target
		want    []string          // service manager calls
		removed []string
	}
	keep := map[string]string{"etc/ovp-agent/config.yaml": "hub: x", "var/lib/ovp-agent/state.json": "{}"}
	owned := map[string]string{"opt/ovp-agent/ovp-agent": "agent", "opt/ovp-agent/ovp-agent.bak": "agent",
		"opt/ovp-agent/ovp-agent.failed": "x", "opt/ovp-agent/ovp-agent.123.new": "x",
		"opt/ovp-agent/.ovp-agent-upgrade-1": "x", "opt/ovp-agent/.ovp-update-1/ovp-agent": "agent"}
	with := func(extra map[string]string) map[string]string {
		m := map[string]string{}
		for _, src := range []map[string]string{keep, owned, extra} {
			for k, v := range src {
				m[k] = v
			}
		}
		return m
	}
	cases := []layout{
		{
			name:    "systemd, layout before the root-owned binary",
			files:   with(map[string]string{"etc/systemd/system/ovp-agent.service": "[Unit]"}),
			links:   map[string]string{"usr/local/bin/ovp-agent": "/opt/ovp-agent/ovp-agent"},
			want:    []string{"systemctl disable --now ovp-agent.service", "systemctl daemon-reload"},
			removed: []string{"etc/systemd/system/ovp-agent.service", "usr/local/bin/ovp-agent", "opt/ovp-agent"},
		},
		{
			// The upgrade helper's path unit goes first, so that it cannot
			// start the helper while the rest is removed (plan p2-07, D34).
			name: "systemd with the upgrade helper",
			files: with(map[string]string{"etc/systemd/system/ovp-agent.service": "[Unit]",
				"etc/systemd/system/ovp-agent-upgrade.path": "[Path]", "etc/systemd/system/ovp-agent-upgrade.service": "[Service]",
				"var/lib/ovp-agent/upgrade/result": "{}"}),
			links: map[string]string{"usr/local/bin/ovp-agent": "/opt/ovp-agent/ovp-agent"},
			want: []string{"systemctl disable --now ovp-agent-upgrade.path", "systemctl stop ovp-agent-upgrade.service",
				"systemctl disable --now ovp-agent.service", "systemctl daemon-reload"},
			removed: []string{"etc/systemd/system/ovp-agent-upgrade.path", "etc/systemd/system/ovp-agent-upgrade.service",
				"etc/systemd/system/ovp-agent.service", "usr/local/bin/ovp-agent", "opt/ovp-agent"},
		},
		{
			name:    "openrc",
			files:   with(map[string]string{"etc/init.d/ovp-agent": "#!/sbin/openrc-run"}),
			links:   map[string]string{"usr/local/bin/ovp-agent": "/opt/ovp-agent/ovp-agent"},
			want:    []string{"rc-service ovp-agent stop", "rc-update del ovp-agent default"},
			removed: []string{"etc/init.d/ovp-agent", "usr/local/bin/ovp-agent", "opt/ovp-agent"},
		},
		{
			name: "procd",
			files: map[string]string{"etc/openwrt_release": "", "usr/bin/ovp-agent": "agent", "etc/ovp-agent/config.yaml": "hub: x",
				"etc/init.d/ovp-agent": "init"},
			want:    []string{"ovp-agent stop", "ovp-agent disable"},
			removed: []string{"etc/init.d/ovp-agent", "usr/bin/ovp-agent"},
		},
	}
	if runtime.GOOS == "darwin" {
		cases = []layout{{
			name:    "launchd",
			files:   map[string]string{"Library/LaunchDaemons/com.tsix2019.omniviewplus.agent.plist": "<plist/>", "usr/local/bin/ovp-agent": "agent"},
			want:    []string{"launchctl bootout system/com.tsix2019.omniviewplus.agent"},
			removed: []string{"Library/LaunchDaemons/com.tsix2019.omniviewplus.agent.plist", "usr/local/bin/ovp-agent"},
		}}
	}
	for _, c := range cases {
		root := t.TempDir()
		logs := t.TempDir()
		agentLog, toolLog := filepath.Join(logs, "agent.log"), filepath.Join(logs, "tools.log")
		for rel, content := range c.files {
			p := filepath.Join(root, rel)
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatal(err)
			}
			data, mode := []byte(content), os.FileMode(0o644)
			switch content {
			case "agent":
				data, mode = agent, 0o755
			case "init": // the procd init script: logs its arguments like the stubs
				data, mode = []byte("#!/bin/sh\nprintf 'ovp-agent %s\\n' \"$*\" >>"+shQuote(toolLog)+"\n"), 0o755
			}
			if err := os.WriteFile(p, data, mode); err != nil {
				t.Fatal(err)
			}
		}
		for rel, target := range c.links {
			p := filepath.Join(root, rel)
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(filepath.Join(root, target), p); err != nil {
				t.Fatal(err)
			}
		}
		script := filepath.Join(t.TempDir(), "install.sh")
		if err := os.WriteFile(script, []byte(render(installSh, "")), 0o755); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command(sh, script, "--uninstall")
		cmd.Env = append(os.Environ(), "OVP_INSTALL_DIR="+filepath.Join(root, "custom"), "OVP_TEST_ROOT="+root,
			"OVP_FAKE_LOG="+agentLog, "PATH="+stubTools(t, toolLog)+string(os.PathListSeparator)+os.Getenv("PATH"))
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%s: %v\n%s", c.name, err, out)
		}
		if b, _ := os.ReadFile(agentLog); len(b) != 0 {
			t.Errorf("%s: --uninstall ran the installed binary: %q", c.name, b)
		}
		b, _ := os.ReadFile(toolLog)
		if got := strings.Split(strings.TrimSpace(string(b)), "\n"); strings.Join(got, "|") != strings.Join(c.want, "|") {
			t.Errorf("%s: service manager calls %q, want %q\n%s", c.name, got, c.want, out)
		}
		for _, rel := range c.removed {
			if _, err := os.Lstat(filepath.Join(root, rel)); !os.IsNotExist(err) {
				t.Errorf("%s: %s is still there", c.name, rel)
			}
		}
		for rel := range keep {
			if _, ok := c.files[rel]; !ok {
				continue
			}
			if _, err := os.Stat(filepath.Join(root, rel)); err != nil {
				t.Errorf("%s: %s was removed: %v", c.name, rel, err)
			}
		}
	}
}

// A symlink at /opt/ovp-agent is not followed.
func TestInstallShUninstallRefusesSymlinkedOwnedDir(t *testing.T) {
	sh := lookSh(t)
	root := t.TempDir()
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "keep"), []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "opt"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "opt", "ovp-agent")); err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(t.TempDir(), "install.sh")
	if err := os.WriteFile(script, []byte(render(installSh, "")), 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(sh, script, "--uninstall")
	cmd.Env = append(os.Environ(), "OVP_INSTALL_DIR="+filepath.Join(root, "custom"), "OVP_TEST_ROOT="+root)
	out, err := cmd.CombinedOutput()
	if err == nil || !strings.Contains(string(out), "symlink") {
		t.Errorf("err = %v, want a refusal naming the symlink\n%s", err, out)
	}
	if b, err := os.ReadFile(filepath.Join(outside, "keep")); err != nil || string(b) != "keep" {
		t.Errorf("the symlink target was changed: %q, %v", b, err)
	}
}

// uninstallIn runs install.sh --uninstall with the system paths below root
// (OVP_TEST_ROOT) and returns its output and error.
func uninstallIn(t *testing.T, root string) (string, error) {
	t.Helper()
	sh := lookSh(t)
	script := filepath.Join(t.TempDir(), "install.sh")
	if err := os.WriteFile(script, []byte(render(installSh, "")), 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(sh, script, "--uninstall")
	cmd.Env = append(os.Environ(), "OVP_INSTALL_DIR="+filepath.Join(t.TempDir(), "custom"), "OVP_TEST_ROOT="+root)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// OVP_TEST_ROOT must be an absolute directory other than /, also when it
// only resolves to / (spelled //, /./ or through ..; /usr/.. because /tmp
// is a symlink on macOS), and the hooks say when
// they change what the script does.
func TestInstallShUninstallTestHooks(t *testing.T) {
	for _, root := range []string{"relative/dir", "/", "//", "/./", "/usr/..", filepath.Join(t.TempDir(), "missing")} {
		out, err := uninstallIn(t, root)
		if err == nil || !strings.Contains(out, "OVP_TEST_ROOT must") {
			t.Errorf("OVP_TEST_ROOT=%q: err = %v, want a refusal\n%s", root, err, out)
		}
	}
	out, err := uninstallIn(t, t.TempDir())
	if err != nil || !strings.Contains(out, "test hook OVP_TEST_ROOT") {
		t.Errorf("err = %v, want a log line for OVP_TEST_ROOT\n%s", err, out)
	}
	sh := lookSh(t)
	script := filepath.Join(t.TempDir(), "install.sh")
	if err := os.WriteFile(script, []byte(render(installSh, "")), 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(sh, script, "--uninstall")
	cmd.Env = append(os.Environ(), "OVP_INSTALL_DIR="+filepath.Join(t.TempDir(), "custom"))
	b, err := cmd.CombinedOutput()
	if err != nil || !strings.Contains(string(b), "the service and /opt/ovp-agent were left alone") {
		t.Errorf("err = %v, want a log line saying that the service removal is skipped\n%s", err, b)
	}
}

// The script deletes a directory of its own account directly only if no
// other account can write anywhere in it: a directory that others may
// write to could be swapped for a symlink while rm walks it.
func TestInstallShUninstallRefusesSharedDirInOwnedDir(t *testing.T) {
	lookSh(t)
	root := t.TempDir()
	shared := filepath.Join(root, "opt", "ovp-agent", ".ovp-update-1")
	if err := os.MkdirAll(shared, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(shared, 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(shared, "keep"), []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := uninstallIn(t, root)
	if err == nil || !strings.Contains(out, "another account can write") {
		t.Errorf("err = %v, want a refusal naming the shared directory\n%s", err, out)
	}
	// The refusal says how to remove it safely: a plain rm -rf as root is
	// the race this check avoids.
	for _, want := range []string{"not with a plain rm -rf as root", "pkill -KILL -u ovp-agent"} {
		if !strings.Contains(out, want) {
			t.Errorf("the refusal lacks %q\n%s", want, out)
		}
	}
	if _, err := os.Stat(filepath.Join(shared, "keep")); err != nil {
		t.Errorf("the shared directory was emptied: %v", err)
	}
}

// A symlink at the binary's path is replaced, never written through, and
// --uninstall removes the link, not what it points to. A symlink left under
// the temporary name next to it is removed, not followed.
func TestInstallShSymlinkAtBinary(t *testing.T) {
	hub, agent := agentHub(t)
	outside := t.TempDir()
	targetFile := filepath.Join(outside, "file")
	targetDir := filepath.Join(outside, "dir")
	if err := os.WriteFile(targetFile, []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(targetDir, 0o755); err != nil {
		t.Fatal(err)
	}
	unchanged := func() {
		t.Helper()
		if b, err := os.ReadFile(targetFile); err != nil || string(b) != "keep" {
			t.Errorf("the symlink target was changed: %q, %v", b, err)
		}
		if entries, _ := os.ReadDir(targetDir); len(entries) != 0 {
			t.Errorf("something was written into the symlinked directory: %v", entries)
		}
	}

	for _, target := range []string{targetFile, targetDir} {
		dir := filepath.Join(t.TempDir(), "bin")
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		bin := filepath.Join(dir, "ovp-agent")
		if err := os.Symlink(target, bin); err != nil {
			t.Fatal(err)
		}
		r := runInstallShWith(t, dir, nil, hub.URL, "--no-service")
		if r.code != 0 {
			t.Fatalf("exit %d\n%s", r.code, r.out)
		}
		info, err := os.Lstat(bin)
		if err != nil || !info.Mode().IsRegular() {
			t.Fatalf("%s is not a regular file after --no-service: %v %v", bin, info, err)
		}
		if b, _ := os.ReadFile(bin); string(b) != string(agent) {
			t.Error("wrong binary installed")
		}
		unchanged()
	}

	// A leftover ovp-agent.new symlink is removed, not written through.
	dir := filepath.Join(t.TempDir(), "bin")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(targetFile, filepath.Join(dir, "ovp-agent.new")); err != nil {
		t.Fatal(err)
	}
	r := runInstallShWith(t, dir, nil, hub.URL, "--no-service")
	if r.code != 0 {
		t.Fatalf("exit %d\n%s", r.code, r.out)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "ovp-agent")); string(b) != string(agent) {
		t.Error("wrong binary installed")
	}
	if _, err := os.Lstat(filepath.Join(dir, "ovp-agent.new")); !os.IsNotExist(err) {
		t.Error("ovp-agent.new is still there")
	}
	unchanged()

	// --uninstall removes a symlink at the binary's path, not its target.
	dir = filepath.Join(t.TempDir(), "bin")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "ovp-agent")
	if err := os.Symlink(targetFile, link); err != nil {
		t.Fatal(err)
	}
	uninstall(t, hub.URL, dir)
	if _, err := os.Lstat(link); !os.IsNotExist(err) {
		t.Error("the symlink is still there after --uninstall")
	}
	unchanged()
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

// fakeDarwin returns a PATH entry whose uname reports Darwin for -s and
// passes everything else to the real uname, so that install.sh takes its
// macOS paths on the Linux test machine.
func fakeDarwin(t *testing.T) string {
	t.Helper()
	real, err := exec.LookPath("uname")
	if err != nil {
		t.Skip("uname not found")
	}
	dir := t.TempDir()
	script := "#!/bin/sh\nif [ \"$1\" = -s ]; then echo Darwin; exit 0; fi\nexec " + shQuote(real) + " \"$@\"\n"
	if err := os.WriteFile(filepath.Join(dir, "uname"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
}

// brewLink makes p a symlink to target, as Homebrew links its binaries.
func brewLink(t *testing.T, p, target string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, p); err != nil {
		t.Fatal(err)
	}
}

func isSymlink(p string) bool {
	fi, err := os.Lstat(p)
	return err == nil && fi.Mode()&os.ModeSymlink != 0
}

// On an Intel Mac Homebrew links its ovp-agent at /usr/local/bin/ovp-agent,
// the path of --no-service there. Replacing that link would break brew
// upgrade, so the script refuses (it has no --force) and says which brew
// command removes the cask or formula first.
func TestInstallShNoServiceKeepsTheHomebrewLink(t *testing.T) {
	agent := fakeAgent(t)
	name := "ovp-agent_9.9.9_darwin_" + ghrelease.ArchName(runtime.GOARCH)
	hub := fakeHub(t, map[string][]byte{"SHA256SUMS": []byte(hexSum(agent) + "  " + name + "\n"), name: agent})
	path := "PATH=" + fakeDarwin(t) + string(os.PathListSeparator) + os.Getenv("PATH")
	for target, want := range map[string]string{
		"../Caskroom/ovp-agent/1.2.3/ovp-agent":   "brew uninstall --cask ovp-agent",
		"../Cellar/ovp-agent/1.2.3/bin/ovp-agent": "brew uninstall ovp-agent",
	} {
		dir := filepath.Join(t.TempDir(), "bin")
		brewLink(t, filepath.Join(dir, "ovp-agent"), target)
		r := runInstallShWith(t, dir, []string{path}, hub.URL, "--no-service")
		if r.code == 0 || !strings.Contains(r.out, want) {
			t.Errorf("link to %s: exit %d, want a refusal naming %q\n%s", target, r.code, want, r.out)
		}
		if !isSymlink(filepath.Join(dir, "ovp-agent")) {
			t.Errorf("link to %s: --no-service replaced Homebrew's link", target)
		}
		if _, err := os.Lstat(filepath.Join(dir, "ovp-agent.new")); !os.IsNotExist(err) {
			t.Errorf("link to %s: a temporary file was left: %v", target, err)
		}
	}

	// The dry run says so instead of promising the copy.
	dir := filepath.Join(t.TempDir(), "bin")
	brewLink(t, filepath.Join(dir, "ovp-agent"), "../Caskroom/ovp-agent/1.2.3/ovp-agent")
	r := runInstallShWith(t, dir, []string{path}, hub.URL, "--no-service", "--dry-run")
	if r.code != 0 || !strings.Contains(r.out, "Homebrew's link") || !strings.Contains(r.out, "brew uninstall --cask ovp-agent") ||
		strings.Contains(r.out, "copy the binary to") {
		t.Errorf("--dry-run: exit %d, want the refusal and no copy\n%s", r.code, r.out)
	}
	if !isSymlink(filepath.Join(dir, "ovp-agent")) {
		t.Error("--dry-run changed Homebrew's link")
	}

	// Any other symlink is replaced as before.
	dir = filepath.Join(t.TempDir(), "bin")
	brewLink(t, filepath.Join(dir, "ovp-agent"), "/opt/ovp-agent/ovp-agent")
	if r := runInstallShWith(t, dir, []string{path}, hub.URL, "--no-service"); r.code != 0 || isSymlink(filepath.Join(dir, "ovp-agent")) {
		t.Errorf("another symlink: exit %d, want it replaced by the binary\n%s", r.code, r.out)
	}
}

// --uninstall on macOS removes the launchd service but leaves Homebrew's link
// at /usr/local/bin/ovp-agent alone, and says so.
func TestInstallShUninstallKeepsTheHomebrewLink(t *testing.T) {
	sh := lookSh(t)
	root := t.TempDir()
	logs := t.TempDir()
	toolLog := filepath.Join(logs, "tools.log")
	plist := filepath.Join(root, "Library", "LaunchDaemons", "com.tsix2019.omniviewplus.agent.plist")
	if err := os.MkdirAll(filepath.Dir(plist), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(plist, []byte("<plist/>"), 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "usr", "local", "bin", "ovp-agent")
	brewLink(t, link, "../Caskroom/ovp-agent/1.2.3/ovp-agent")
	script := filepath.Join(t.TempDir(), "install.sh")
	if err := os.WriteFile(script, []byte(render(installSh, "")), 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(sh, script, "--uninstall")
	cmd.Env = append(os.Environ(), "OVP_INSTALL_DIR="+filepath.Join(root, "custom"), "OVP_TEST_ROOT="+root,
		"PATH="+fakeDarwin(t)+string(os.PathListSeparator)+stubTools(t, toolLog)+string(os.PathListSeparator)+os.Getenv("PATH"))
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if !isSymlink(link) {
		t.Error("--uninstall removed Homebrew's link")
	}
	if !strings.Contains(string(out), "is Homebrew's link") || !strings.Contains(string(out), "left alone") {
		t.Errorf("--uninstall did not say it left the link alone:\n%s", out)
	}
	if _, err := os.Lstat(plist); !os.IsNotExist(err) {
		t.Errorf("the launchd service was not removed: %v", err)
	}
	if b, _ := os.ReadFile(toolLog); !strings.Contains(string(b), "launchctl bootout system/com.tsix2019.omniviewplus.agent") {
		t.Errorf("launchctl calls: %q", b)
	}
}
