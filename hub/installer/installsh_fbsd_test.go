package installer

import (
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/tsix2019/omniviewplus/internal/ghrelease/ghtest"
)

// fakeFreeBSD returns a directory, for the front of PATH, whose uname
// reports FreeBSD on machine.
func fakeFreeBSD(t *testing.T, machine string) string {
	t.Helper()
	dir := t.TempDir()
	script := "#!/bin/sh\ncase \"$1\" in\n  -m) echo " + machine + " ;;\n  *) echo FreeBSD ;;\nesac\n"
	if err := os.WriteFile(filepath.Join(dir, "uname"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
}

// onFreeBSD returns the PATH entry for a fake FreeBSD on machine in front of
// the real PATH.
func onFreeBSD(t *testing.T, machine string) string {
	t.Helper()
	return "PATH=" + fakeFreeBSD(t, machine) + string(os.PathListSeparator) + os.Getenv("PATH")
}

// freebsdAgent returns the fake agent marked as a FreeBSD executable (ELF
// OS ABI 9, byte 8 of the header). Linux does not look at that byte, so the
// copy still runs here; tests that run it need a Linux amd64 host.
func freebsdAgent(t *testing.T) []byte {
	t.Helper()
	if runtime.GOOS != "linux" || runtime.GOARCH != "amd64" {
		t.Skip("needs a Linux amd64 host: the fake FreeBSD agent is this test binary with another ELF OS ABI")
	}
	b := append([]byte(nil), fakeAgent(t)...)
	if len(b) < 8 || string(b[:4]) != "\x7fELF" || b[7] != 0 {
		t.Fatalf("the fake agent is not a Linux ELF executable: % x", b[:8])
	}
	b[7] = 9
	return b
}

func TestInstallShRecognisesFreeBSD(t *testing.T) {
	r := runInstallShWith(t, "", []string{onFreeBSD(t, "amd64")}, "", "--hub", "https://hub.example.test", "--enroll-token", "x", "--dry-run")
	if r.code != 0 {
		t.Fatalf("dry run failed: exit %d\n%s", r.code, r.out)
	}
	for _, want := range []string{"system: freebsd/amd64, service manager: rcd", "the newest ovp-agent for freebsd_amd64",
		"/usr/local/etc/rc.d/ovp_agent", "sysrc ovp_agent_enable=YES"} {
		if !strings.Contains(r.out, want) {
			t.Errorf("output lacks %q:\n%s", want, r.out)
		}
	}
	// The systemd-only steps are not announced.
	if strings.Contains(r.out, "ovp-agent-upgrade.path") {
		t.Errorf("the systemd upgrade helper is announced on FreeBSD:\n%s", r.out)
	}
}

// Only freebsd/amd64 is built.
func TestInstallShRejectsOtherFreeBSDArchitectures(t *testing.T) {
	for _, machine := range []string{"arm64", "i386", "riscv64"} {
		r := runInstallShWith(t, "", []string{onFreeBSD(t, machine)}, "", "--hub", "https://hub.example.test", "--enroll-token", "x", "--dry-run")
		if r.code == 0 || !strings.Contains(r.out, "unsupported architecture on FreeBSD: "+machine+" (only amd64 is built)") {
			t.Errorf("%s FreeBSD: exit %d, output:\n%s", machine, r.code, r.out)
		}
	}
}

// The grants are systemd's: under rc.d they give the service nothing, and
// the dry run says so instead of announcing root-equivalent privileges. The
// flags still reach "ovp-agent install", which keeps the choice in the
// configuration file as on every other system.
func TestInstallShFreeBSDGrantFlags(t *testing.T) {
	r := runInstallShWith(t, "", []string{onFreeBSD(t, "amd64")}, "", "--hub", "https://hub.example.test", "--token", "x",
		"--enable-docker", "--disable-smart", "--enable-journal", "--dry-run")
	if r.code != 0 {
		t.Fatalf("exit %d\n%s", r.code, r.out)
	}
	if !strings.Contains(r.out, "grant nothing under rc.d") {
		t.Errorf("the dry run does not say that the grants do nothing under rc.d:\n%s", r.out)
	}
	for _, unwanted := range []string{"root-equivalent", "systemd-journal group", "take back the privileges"} {
		if strings.Contains(r.out, unwanted) {
			t.Errorf("the dry run announces %q under rc.d:\n%s", unwanted, r.out)
		}
	}

	agent := freebsdAgent(t)
	name := "ovp-agent_9.9.9_freebsd_amd64"
	hub := fakeHub(t, map[string][]byte{"SHA256SUMS": []byte(hexSum(agent) + "  " + name + "\n"), name: agent})
	r = runInstallShWith(t, "", []string{onFreeBSD(t, "amd64")}, hub.URL, "--token", "x", "--enable-docker", "--disable-smart", "--enable-journal")
	if r.code != 0 {
		t.Fatalf("exit %d\n%s", r.code, r.out)
	}
	if want := argv("install", "--hub", hub.URL, "--enable-docker", "--enable-smart=false", "--enable-journal"); !strings.Contains(r.log, want) {
		t.Errorf("want line:\n%s\ngot:\n%s", want, r.log)
	}
}

// From the hub and from GitHub the script picks the freebsd_amd64 files that
// the release publishes (Task 15): ovp-agent_<v>_freebsd_amd64 on the hub's
// /dl/ and ovp-agent_<v>_freebsd_amd64.tar.gz in the release.
func TestInstallShFreeBSDDownloads(t *testing.T) {
	agent := freebsdAgent(t)
	name := "ovp-agent_9.9.9_freebsd_amd64"
	linux := fakeAgent(t)
	hub := fakeHub(t, map[string][]byte{
		"SHA256SUMS":                  []byte(hexSum(linux) + "  ovp-agent_9.9.9_linux_amd64\n" + hexSum(agent) + "  " + name + "\n"),
		name:                          agent,
		"ovp-agent_9.9.9_linux_amd64": linux,
	})
	r := runInstallShWith(t, "", []string{onFreeBSD(t, "amd64")}, hub.URL, "--no-service")
	if r.code != 0 || !strings.Contains(r.out, "downloaded "+name+" from") {
		t.Fatalf("exit %d\n%s", r.code, r.out)
	}
	if b, _ := os.ReadFile(filepath.Join(r.installDir, "ovp-agent")); string(b) != string(agent) {
		t.Fatal("the FreeBSD binary was not installed")
	}

	archiveName := name + ".tar.gz"
	archive := ghtest.TarGz(map[string][]byte{"ovp-agent": agent, "LICENSE": []byte("x")})
	mirror := githubMirror(t, map[string][]byte{"SHA256SUMS": []byte(hexSum(archive) + "  " + archiveName + "\n"), archiveName: archive})
	r = runInstallShWith(t, "", []string{onFreeBSD(t, "amd64")}, fakeHub(t, nil).URL, "--no-service", "--github-mirror", mirror.URL)
	if r.code != 0 || !strings.Contains(r.out, "downloaded "+archiveName+" from GitHub Releases") {
		t.Fatalf("exit %d\n%s", r.code, r.out)
	}
	if b, _ := os.ReadFile(filepath.Join(r.installDir, "ovp-agent")); string(b) != string(agent) {
		t.Fatal("the FreeBSD binary from the archive was not installed")
	}
}

// The ELF header's OS ABI byte tells a FreeBSD executable from a Linux one.
// FreeBSD could run a Linux binary through its Linux emulation, and Linux
// does not look at the byte at all, so the script checks it before it runs
// anything: on FreeBSD only ABI 9, on Linux only 0 (System V) or 3 (GNU).
func TestInstallShChecksTheELFOSABI(t *testing.T) {
	freebsd := freebsdAgent(t)
	linux := fakeAgent(t)

	name := "ovp-agent_9.9.9_freebsd_amd64"
	hub := fakeHub(t, map[string][]byte{"SHA256SUMS": []byte(hexSum(linux) + "  " + name + "\n"), name: linux})
	r := runInstallShWith(t, "", []string{onFreeBSD(t, "amd64")}, hub.URL, "--token", "x")
	if r.code == 0 || !strings.Contains(r.out, "is not a 64-bit FreeBSD executable") {
		t.Errorf("a Linux binary on FreeBSD: exit %d\n%s", r.code, r.out)
	}
	if r.log != "" {
		t.Errorf("a Linux binary was run on FreeBSD: %s", r.log)
	}

	name = "ovp-agent_9.9.9_" + platform()
	hub = fakeHub(t, map[string][]byte{"SHA256SUMS": []byte(hexSum(freebsd) + "  " + name + "\n"), name: freebsd})
	r = runInstallSh(t, hub.URL, "--token", "x")
	if r.code == 0 || !strings.Contains(r.out, "is not a Linux executable") {
		t.Errorf("a FreeBSD binary on Linux: exit %d\n%s", r.code, r.out)
	}
	if r.log != "" {
		t.Errorf("a FreeBSD binary was run on Linux: %s", r.log)
	}

	// A truncated header is refused too.
	short := []byte("\x7fELF\x02\x01\x01")
	name = "ovp-agent_9.9.9_freebsd_amd64"
	hub = fakeHub(t, map[string][]byte{"SHA256SUMS": []byte(hexSum(short) + "  " + name + "\n"), name: short})
	r = runInstallShWith(t, "", []string{onFreeBSD(t, "amd64")}, hub.URL, "--token", "x")
	if r.code == 0 || !strings.Contains(r.out, "not a 64-bit FreeBSD executable") {
		t.Errorf("a truncated header on FreeBSD: exit %d\n%s", r.code, r.out)
	}
}

// fetchStub serves the files in $FIXTURES by the last element of the URL
// and logs its arguments, and whether the variables that turn off
// libfetch's certificate checks reached it, to $FETCH_LOG.
const fetchStub = `#!/bin/sh
printf 'fetch %s|peer=%s|host=%s\n' "$*" "${SSL_NO_VERIFY_PEER-unset}" "${SSL_NO_VERIFY_HOSTNAME-unset}" >> "$FETCH_LOG"
out=''
url=''
while [ $# -gt 0 ]; do
  case "$1" in
    -o) out=$2; shift 2 ;;
    -*) shift ;;
    *) url=$1; shift ;;
  esac
done
[ -f "$FIXTURES/${url##*/}" ] || exit 1
cp "$FIXTURES/${url##*/}" "$out"
`

// The base system of FreeBSD has neither curl nor wget: the script downloads
// with /usr/bin/fetch, which checks certificates by default (fetch(3)), so it
// may fetch over https, and verifies with sha256(1). The variables that turn
// that check off do not reach it. /usr/bin/fetch is found below
// OVP_TEST_ROOT in the tests.
func TestInstallShFreeBSDFetchAndSha256(t *testing.T) {
	agent := freebsdAgent(t)
	sha256sum, err := exec.LookPath("sha256sum")
	if err != nil {
		t.Skip("sha256sum not found")
	}
	name := "ovp-agent_9.9.9_freebsd_amd64"
	fixtures := t.TempDir()
	for file, data := range map[string][]byte{"SHA256SUMS": []byte(hexSum(agent) + "  " + name + "\n"), name: agent} {
		if err := os.WriteFile(filepath.Join(fixtures, file), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	bin := toolDir(t, "uname", "curl", "wget", "uclient-fetch", "sha256sum", "shasum", "openssl")
	for file, content := range map[string]string{
		"uname":  "#!/bin/sh\ncase \"$1\" in -m) echo amd64 ;; *) echo FreeBSD ;; esac\n",
		"sha256": "#!/bin/sh\nprintf 'sha256 %s\\n' \"$*\" >> \"$FETCH_LOG\"\n[ \"$1\" = -q ] && [ $# -eq 1 ] || exit 2\n" + shQuote(sha256sum) + " | cut -d ' ' -f 1\n",
	} {
		if err := os.WriteFile(filepath.Join(bin, file), []byte(content), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "usr", "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "usr", "bin", "fetch"), []byte(fetchStub), 0o755); err != nil {
		t.Fatal(err)
	}
	fetchLog := filepath.Join(t.TempDir(), "fetch.log")
	env := []string{"PATH=" + bin, "OVP_TEST_ROOT=" + root, "FIXTURES=" + fixtures, "FETCH_LOG=" + fetchLog,
		"SSL_NO_VERIFY_PEER=1", "SSL_NO_VERIFY_HOSTNAME=1"}

	r := runInstallShWith(t, "", env, "", "--hub", "https://hub.example", "--token", "tok-123")
	if r.code != 0 {
		t.Fatalf("exit %d\n%s", r.code, r.out)
	}
	if want := argv("install", "--hub", "https://hub.example"); !strings.Contains(r.log, want) {
		t.Errorf("the agent was not asked to register the service:\n%s", r.log)
	}
	b, _ := os.ReadFile(fetchLog)
	calls := string(b)
	for _, want := range []string{
		"fetch -q -o ",
		" https://hub.example/dl/SHA256SUMS|peer=unset|host=unset\n",
		" https://hub.example/dl/" + name + "|peer=unset|host=unset\n",
		"sha256 -q\n",
	} {
		if !strings.Contains(calls, want) {
			t.Errorf("calls lack %q:\n%s", want, calls)
		}
	}
	if strings.Contains(r.out, "WARNING") {
		t.Errorf("fetch(1) verifies certificates, no warning is due:\n%s", r.out)
	}

	// Without /usr/bin/fetch there is nothing to download with.
	if err := os.Remove(filepath.Join(root, "usr", "bin", "fetch")); err != nil {
		t.Fatal(err)
	}
	r = runInstallShWith(t, "", env, "", "--hub", "https://hub.example", "--token", "tok-123")
	if r.code == 0 || !strings.Contains(r.out, "need curl, wget, uclient-fetch or fetch") {
		t.Errorf("exit %d\n%s", r.code, r.out)
	}
	// Nor anything to verify with: sha256 is the last FreeBSD tool.
	if err := os.Remove(filepath.Join(bin, "sha256")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "usr", "bin", "fetch"), []byte(fetchStub), 0o755); err != nil {
		t.Fatal(err)
	}
	r = runInstallShWith(t, "", env, "", "--hub", "https://hub.example", "--token", "tok-123")
	if r.code == 0 || !strings.Contains(r.out, "need sha256sum, shasum, sha256 or openssl") {
		t.Errorf("exit %d\n%s", r.code, r.out)
	}
	if r.log != "" {
		t.Errorf("ran something without a SHA-256 tool: %s", r.log)
	}
}

// freebsdStubs returns a directory of stubs for service(8), sysrc(8) and
// su(1) that log their name and arguments to logPath. su runs nothing.
func freebsdStubs(t *testing.T, logPath string) string {
	t.Helper()
	dir := t.TempDir()
	for _, tool := range []string{"service", "sysrc", "su", "systemctl", "rc-service", "rc-update"} {
		script := "#!/bin/sh\nprintf '%s %s\\n' \"$(basename \"$0\")\" \"$*\" >>" + shQuote(logPath) + "\n"
		if err := os.WriteFile(filepath.Join(dir, tool), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// The rc.d block of --uninstall runs on FreeBSD only (phase 6 item 6): on
// Linux a file at /usr/local/etc/rc.d/ovp_agent is not the agent's service,
// so neither service(8) nor sysrc(8) runs and the file stays.
func TestInstallShUninstallLeavesRcdAloneOffFreeBSD(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("needs uname to report Linux")
	}
	sh := lookSh(t)
	root := t.TempDir()
	rcd := filepath.Join(root, "usr", "local", "etc", "rc.d", "ovp_agent")
	if err := os.MkdirAll(filepath.Dir(rcd), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(rcd, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	toolLog := filepath.Join(t.TempDir(), "tools.log")
	script := filepath.Join(t.TempDir(), "install.sh")
	if err := os.WriteFile(script, []byte(render(installSh, "")), 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(sh, script, "--uninstall")
	cmd.Env = append(os.Environ(), "OVP_INSTALL_DIR="+filepath.Join(root, "custom"), "OVP_TEST_ROOT="+root,
		"PATH="+freebsdStubs(t, toolLog)+string(os.PathListSeparator)+os.Getenv("PATH"))
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if b, _ := os.ReadFile(toolLog); strings.Contains(string(b), "service ") || strings.Contains(string(b), "sysrc ") {
		t.Errorf("--uninstall on Linux ran the rc.d steps: %q\n%s", b, out)
	}
	if _, err := os.Lstat(rcd); err != nil {
		t.Errorf("--uninstall on Linux removed %s: %v\n%s", rcd, err, out)
	}
}

// --uninstall on FreeBSD stops the rc.d service, even one rc.conf no longer
// enables, takes ovp_agent_enable out of rc.conf, and removes the script,
// the /usr/local/bin link and /opt/ovp-agent, as "ovp-agent uninstall" does,
// without running the installed binary. The configuration and the state
// directory stay.
func TestInstallShFreeBSDUninstall(t *testing.T) {
	sh := lookSh(t)
	agent := testBinary(t)
	root := t.TempDir()
	files := map[string][]byte{
		"usr/local/etc/rc.d/ovp_agent":        []byte("#!/bin/sh\n"),
		"opt/ovp-agent/ovp-agent":             agent,
		"opt/ovp-agent/ovp-agent.bak":         agent,
		"opt/ovp-agent/.ovp-update-1/x":       []byte("x"),
		"usr/local/etc/ovp-agent/config.yaml": []byte("hub: x"),
		"var/db/ovp-agent/state.json":         []byte("{}"),
	}
	for rel, data := range files {
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, data, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(root, "usr", "local", "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(root, "opt", "ovp-agent", "ovp-agent"), filepath.Join(root, "usr", "local", "bin", "ovp-agent")); err != nil {
		t.Fatal(err)
	}
	logs := t.TempDir()
	agentLog, toolLog := filepath.Join(logs, "agent.log"), filepath.Join(logs, "tools.log")
	script := filepath.Join(t.TempDir(), "install.sh")
	if err := os.WriteFile(script, []byte(render(installSh, "")), 0o755); err != nil {
		t.Fatal(err)
	}
	path := "PATH=" + fakeFreeBSD(t, "amd64") + string(os.PathListSeparator) + freebsdStubs(t, toolLog) + string(os.PathListSeparator) + os.Getenv("PATH")

	cmd := exec.Command(sh, script, "--uninstall", "--dry-run")
	cmd.Env = append(os.Environ(), "OVP_INSTALL_DIR="+filepath.Join(root, "custom"), "OVP_TEST_ROOT="+root, "OVP_FAKE_LOG="+agentLog, path)
	out, err := cmd.CombinedOutput()
	if err != nil || !strings.Contains(string(out), "stop the rc.d service ovp_agent") || !strings.Contains(string(out), "sysrc -x ovp_agent_enable") {
		t.Errorf("dry run: %v\n%s", err, out)
	}

	cmd = exec.Command(sh, script, "--uninstall")
	cmd.Env = append(os.Environ(), "OVP_INSTALL_DIR="+filepath.Join(root, "custom"), "OVP_TEST_ROOT="+root, "OVP_FAKE_LOG="+agentLog, path)
	out, err = cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if b, _ := os.ReadFile(agentLog); len(b) != 0 {
		t.Errorf("--uninstall ran the installed binary: %q", b)
	}
	b, _ := os.ReadFile(toolLog)
	calls := strings.TrimSpace(string(b))
	// /opt/ovp-agent belongs to the account running the test, so su is not
	// needed for it; see TestInstallShFreeBSDUninstallDeletesAsTheServiceUser.
	if want := "service ovp_agent onestop\nsysrc -x ovp_agent_enable"; calls != want {
		t.Errorf("calls %q, want %q\n%s", calls, want, out)
	}
	for _, rel := range []string{"usr/local/etc/rc.d/ovp_agent", "usr/local/bin/ovp-agent", "opt/ovp-agent"} {
		if _, err := os.Lstat(filepath.Join(root, rel)); !os.IsNotExist(err) {
			t.Errorf("%s is still there\n%s", rel, out)
		}
	}
	for _, rel := range []string{"usr/local/etc/ovp-agent/config.yaml", "var/db/ovp-agent/state.json"} {
		if _, err := os.Stat(filepath.Join(root, rel)); err != nil {
			t.Errorf("%s was removed: %v", rel, err)
		}
	}
}

// FreeBSD's su has no -s option (there -s sets a MAC label), and the
// service user's shell is nologin: the script empties a service-owned
// /opt/ovp-agent with "su -f -m", which runs root's own shell (csh before
// FreeBSD 14), so the command must mean the same to sh and csh. The stub su
// checks the arguments and hands the command to the real su of this Linux
// host, which runs it with sh as the service user. Needs root and an
// ovp-agent user, like TestInstallShUninstallDeletesAsTheServiceUser.
func TestInstallShFreeBSDUninstallDeletesAsTheServiceUser(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("needs root")
	}
	u, err := user.Lookup("ovp-agent")
	if err != nil {
		t.Skip("needs an ovp-agent user")
	}
	realSu, err := exec.LookPath("su")
	if err != nil {
		t.Skip("su not found")
	}
	sh := lookSh(t)
	root := t.TempDir()
	if err := os.Chmod(root, 0o755); err != nil {
		t.Fatal(err)
	}
	owned := filepath.Join(root, "opt", "ovp-agent")
	for _, rel := range []string{"ovp-agent", ".ovp-update-1/ovp-agent", "..x", ".hidden", "-n", "a b"} {
		p := filepath.Join(owned, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("x"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	chown := exec.Command("chown", "-R", u.Uid+":"+u.Gid, owned)
	if out, err := chown.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	logPath := filepath.Join(t.TempDir(), "su.log")
	stubs := t.TempDir()
	su := "#!/bin/sh\nprintf '%s\\n' \"$*\" >>" + shQuote(logPath) + "\n" +
		"[ $# -eq 5 ] && [ \"$1\" = -f ] && [ \"$2\" = -m ] && [ \"$3\" = ovp-agent ] && [ \"$4\" = -c ] || exit 2\n" +
		"exec " + shQuote(realSu) + " -s /bin/sh -c \"$5\" ovp-agent\n"
	if err := os.WriteFile(filepath.Join(stubs, "su"), []byte(su), 0o755); err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(t.TempDir(), "install.sh")
	if err := os.WriteFile(script, []byte(render(installSh, "")), 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(sh, script, "--uninstall")
	cmd.Env = append(os.Environ(), "OVP_INSTALL_DIR="+filepath.Join(root, "custom"), "OVP_TEST_ROOT="+root,
		"PATH="+fakeFreeBSD(t, "amd64")+string(os.PathListSeparator)+stubs+string(os.PathListSeparator)+os.Getenv("PATH"))
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if _, err := os.Lstat(owned); !os.IsNotExist(err) {
		t.Errorf("%s is still there: %v\n%s", owned, err, out)
	}
	b, _ := os.ReadFile(logPath)
	if !strings.HasPrefix(string(b), "-f -m ovp-agent -c ") {
		t.Errorf("su was called as %q", b)
	}
}
