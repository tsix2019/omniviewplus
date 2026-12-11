package installer

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/tsix2019/omniviewplus/internal/ghrelease/ghtest"
)

func findPowerShell(t *testing.T) string {
	t.Helper()
	for _, name := range []string{"powershell", "pwsh"} {
		if p, err := exec.LookPath(name); err == nil {
			return p
		}
	}
	t.Skip("PowerShell not found")
	return ""
}

func writePs1(t *testing.T, hubURL string) string {
	t.Helper()
	script := filepath.Join(t.TempDir(), "install.ps1")
	if err := os.WriteFile(script, []byte(render(installPs1, hubURL)), 0o644); err != nil {
		t.Fatal(err)
	}
	return script
}

// runPowerShellCheck runs check, a PowerShell command that gets the path of
// the rendered script as $args[0] and exits non-zero on failure.
func runPowerShellCheck(t *testing.T, check string) []byte {
	t.Helper()
	ps := findPowerShell(t)
	script := writePs1(t, "https://mon.example.com")
	out, err := exec.Command(ps, "-NoProfile", "-NonInteractive", "-Command", "& { "+check+" } '"+script+"'").CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	return out
}

// Runs on every OS that has PowerShell: the script must parse without errors.
func TestInstallPs1Parses(t *testing.T) {
	runPowerShellCheck(t, `$errs = $null; [System.Management.Automation.Language.Parser]::ParseFile($args[0], [ref]$null, [ref]$errs) | Out-Null; `+
		`if ($errs.Count -gt 0) { $errs | ForEach-Object { Write-Output $_.Message }; exit 1 }`)
}

// Nothing downloaded or given by the user is ever evaluated as code.
func TestInstallPs1NeverInvokesExpressions(t *testing.T) {
	runPowerShellCheck(t, `$ast = [System.Management.Automation.Language.Parser]::ParseFile($args[0], [ref]$null, [ref]$null); `+
		`$found = $ast.FindAll({ param($n) $n -is [System.Management.Automation.Language.CommandAst] -and `+
		`@('iex', 'Invoke-Expression', 'Start-Process') -contains $n.GetCommandName() }, $true); `+
		`if (@($found).Count -gt 0) { $found | ForEach-Object { Write-Output $_.Extent.Text }; exit 1 }`)
}

type psRun struct {
	code       int
	out        string
	installDir string
	log        string // arguments the fake agent was called with, one call per line
}

func skipUnlessWindows(t *testing.T) {
	t.Helper()
	if runtime.GOOS != "windows" {
		t.Skip("install.ps1 behaviour tests run on Windows only")
	}
}

func runInstallPs1(t *testing.T, hubURL string, args ...string) psRun {
	t.Helper()
	return runInstallPs1With(t, "", nil, hubURL, args...)
}

// runInstallPs1With runs the rendered script with -File, OVP_INSTALL_DIR set
// to installDir (a fresh "agent" path when empty) and env added to the
// environment.
func runInstallPs1With(t *testing.T, installDir string, env []string, hubURL string, args ...string) psRun {
	t.Helper()
	skipUnlessWindows(t)
	ps := findPowerShell(t)
	script := writePs1(t, hubURL)
	dir := t.TempDir()
	if installDir == "" {
		installDir = filepath.Join(dir, "agent")
	}
	r := psRun{installDir: installDir}
	logPath := filepath.Join(dir, "agent.log")
	full := append([]string{"-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-File", script}, args...)
	cmd := exec.Command(ps, full...)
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

// fakeAgentExe returns the fake ovp-agent.exe (see TestMain).
func fakeAgentExe(t *testing.T) []byte {
	t.Helper()
	skipUnlessWindows(t)
	return testBinary(t)
}

func windowsArch() string {
	if runtime.GOARCH == "arm64" {
		return "arm64"
	}
	return "amd64"
}

// hubWithAgent serves exe as the only ovp-agent.exe for this machine.
func hubWithAgent(t *testing.T, exe []byte) string {
	t.Helper()
	name := "ovp-agent_9.9.9_windows_" + windowsArch() + ".exe"
	return fakeHub(t, map[string][]byte{"SHA256SUMS": []byte(hexSum(exe) + "  " + name + "\n"), name: exe}).URL
}

func TestInstallPs1DryRun(t *testing.T) {
	r := runInstallPs1(t, "", "-Hub", "https://mon.example.com/", "-EnrollToken", "enr-secret", "-DryRun")
	if r.code != 0 {
		t.Fatalf("exit %d\n%s", r.code, r.out)
	}
	for _, want := range []string{"[dry-run]", "windows/" + windowsArch(), "https://mon.example.com/dl/SHA256SUMS"} {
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

func TestInstallPs1FromHub(t *testing.T) {
	exe := fakeAgentExe(t)
	name := "ovp-agent_9.9.9_windows_" + windowsArch() + ".exe"
	sums := strings.Repeat("0", 64) + "  ovp-agent_9.9.8_windows_" + windowsArch() + ".exe\n" + hexSum(exe) + "  " + name + "\n"
	hub := fakeHub(t, map[string][]byte{"SHA256SUMS": []byte(sums), name: exe})

	r := runInstallPs1(t, hub.URL, "-Token", "tok-123", "-Name", "win 1")
	if r.code != 0 {
		t.Fatalf("exit %d\n%s", r.code, r.out)
	}
	// The script only downloads, verifies and calls "ovp-agent install" from
	// the temporary copy; copying the binary into place is the agent's job.
	if _, err := os.Stat(r.installDir); !os.IsNotExist(err) {
		t.Error("the script must not copy the binary itself when a service is registered")
	}
	// "version" runs without the tokens; "install" gets them through
	// OVP_TOKEN, never as an argument.
	want := "version\ninstall --hub " + hub.URL + " --name win 1\nenv OVP_TOKEN=tok-123 OVP_ENROLL_TOKEN=\n"
	if r.log != want {
		t.Errorf("agent was not asked to register the service.\nwant:\n%s\ngot:\n%s", want, r.log)
	}
	if strings.Contains(r.out, "tok-123") {
		t.Error("the token must not be echoed")
	}
}

// The tokens can come from OVP_TOKEN and OVP_ENROLL_TOKEN; -Token and
// -EnrollToken win over them.
func TestInstallPs1TokenFromEnvironment(t *testing.T) {
	hub := hubWithAgent(t, fakeAgentExe(t))

	for _, c := range []struct {
		env  []string
		args []string
		want string
	}{
		{[]string{"OVP_ENROLL_TOKEN=enr-env"}, nil, "env OVP_TOKEN= OVP_ENROLL_TOKEN=enr-env\n"},
		{[]string{"OVP_TOKEN=tok-env"}, nil, "env OVP_TOKEN=tok-env OVP_ENROLL_TOKEN=\n"},
		{[]string{"OVP_TOKEN=tok-env"}, []string{"-Token", "tok-flag"}, "env OVP_TOKEN=tok-flag OVP_ENROLL_TOKEN=\n"},
		{[]string{"OVP_ENROLL_TOKEN=enr-env"}, []string{"-EnrollToken", "enr-flag"}, "env OVP_TOKEN= OVP_ENROLL_TOKEN=enr-flag\n"},
	} {
		r := runInstallPs1With(t, "", c.env, hub, c.args...)
		if r.code != 0 {
			t.Fatalf("%v: exit %d\n%s", c.env, r.code, r.out)
		}
		if want := "version\ninstall --hub " + hub + "\n" + c.want; r.log != want {
			t.Errorf("%v %v:\nwant:\n%s\ngot:\n%s", c.env, c.args, want, r.log)
		}
		if strings.Contains(r.out, "-env") || strings.Contains(r.out, "-flag") {
			t.Errorf("the token must not be echoed:\n%s", r.out)
		}
	}
}

// Run the documented ways, in the user's own session: through
// Invoke-Expression and through a script block. Neither leaves the script's
// preferences or the token variables behind in the session.
func TestInstallPs1InSession(t *testing.T) {
	hub := hubWithAgent(t, fakeAgentExe(t))
	ps := findPowerShell(t)
	for name, invoke := range map[string]string{
		"iex":         `iex $text`,
		"scriptblock": `& ([scriptblock]::Create($text)) -EnrollToken enr-param`,
	} {
		dir := t.TempDir()
		logPath := filepath.Join(dir, "agent.log")
		command := `$text = [IO.File]::ReadAllText($args[0]); $env:OVP_ENROLL_TOKEN = 'enr-env'; ` + invoke + `; ` +
			`Write-Output ("after: " + $ErrorActionPreference + " [" + $env:OVP_TOKEN + $env:OVP_ENROLL_TOKEN + "]")`
		cmd := exec.Command(ps, "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-Command",
			"& { "+command+" } '"+writePs1(t, hub)+"'")
		cmd.Env = append(os.Environ(), "OVP_INSTALL_DIR="+filepath.Join(dir, "agent"), "OVP_FAKE_LOG="+logPath)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%s: %v\n%s", name, err, out)
		}
		if !strings.Contains(string(out), "after: Continue []") {
			t.Errorf("%s: the session was changed:\n%s", name, out)
		}
		want := "enr-env"
		if name == "scriptblock" {
			want = "enr-param"
		}
		if b, _ := os.ReadFile(logPath); !strings.Contains(string(b), "install --hub "+hub+"\nenv OVP_TOKEN= OVP_ENROLL_TOKEN="+want+"\n") {
			t.Errorf("%s: agent log:\n%s", name, b)
		}
	}
}

func TestInstallPs1NoServiceThenUninstall(t *testing.T) {
	exe := fakeAgentExe(t)
	hub := hubWithAgent(t, exe)

	r := runInstallPs1(t, hub, "-NoService")
	if r.code != 0 {
		t.Fatalf("exit %d\n%s", r.code, r.out)
	}
	bin := filepath.Join(r.installDir, "ovp-agent.exe")
	if b, err := os.ReadFile(bin); err != nil || string(b) != string(exe) {
		t.Fatalf("-NoService must place the binary itself: %v", err)
	}
	if strings.Contains(r.log, "install") {
		t.Errorf("-NoService must skip service registration, got: %s", r.log)
	}

	// Uninstall with the same install directory removes the binary and the
	// agent's leftovers, nothing else; the agent gets no token.
	for _, f := range []string{"ovp-agent.exe.bak", "ovp-agent.exe.failed", "ovp-agent.exe.123.new", "keep.txt", "ovp-agent.exe.keep"} {
		if err := os.WriteFile(filepath.Join(r.installDir, f), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	u := runInstallPs1With(t, r.installDir, []string{"OVP_TOKEN=tok-env"}, hub, "-Uninstall")
	if u.code != 0 {
		t.Fatalf("uninstall: exit %d\n%s", u.code, u.out)
	}
	if u.log != "uninstall\n" {
		t.Errorf("ovp-agent uninstall was not called (or got a token): %q", u.log)
	}
	for _, f := range []string{"ovp-agent.exe", "ovp-agent.exe.bak", "ovp-agent.exe.failed", "ovp-agent.exe.123.new"} {
		if _, err := os.Stat(filepath.Join(r.installDir, f)); !os.IsNotExist(err) {
			t.Errorf("%s still present after -Uninstall", f)
		}
	}
	for _, f := range []string{"keep.txt", "ovp-agent.exe.keep"} {
		if _, err := os.Stat(filepath.Join(r.installDir, f)); err != nil {
			t.Errorf("-Uninstall removed an unrelated file: %v", err)
		}
	}
}

// -NoService never writes through something other than a plain file.
func TestInstallPs1NoServiceRefusesDirectoryAtBinary(t *testing.T) {
	hub := hubWithAgent(t, fakeAgentExe(t))
	dir := filepath.Join(t.TempDir(), "agent")
	if err := os.MkdirAll(filepath.Join(dir, "ovp-agent.exe"), 0o755); err != nil {
		t.Fatal(err)
	}
	r := runInstallPs1With(t, dir, nil, hub, "-NoService")
	if r.code == 0 || !strings.Contains(r.out, "not a regular file") {
		t.Fatalf("exit %d\n%s", r.code, r.out)
	}
}

func TestInstallPs1RejectsTamperedDownload(t *testing.T) {
	skipUnlessWindows(t)
	name := "ovp-agent_9.9.9_windows_" + windowsArch() + ".exe"
	hub := fakeHub(t, map[string][]byte{
		"SHA256SUMS": []byte(strings.Repeat("a", 64) + "  " + name + "\n"),
		name:         []byte("MZ not the signed binary"),
	})
	gh := fakeHub(t, nil)
	r := runInstallPs1(t, hub.URL, "-Token", "tok-123", "-GithubMirror", gh.URL)
	if r.code == 0 || !strings.Contains(r.out, "SHA-256 mismatch") {
		t.Fatalf("exit %d\n%s", r.code, r.out)
	}
	if strings.Contains(r.out, "GitHub") {
		t.Errorf("a mismatch must not fall back to GitHub:\n%s", r.out)
	}
	if r.log != "" {
		t.Fatalf("a tampered binary must not be executed, but it ran: %s", r.log)
	}
	if _, err := os.Stat(filepath.Join(r.installDir, "ovp-agent.exe")); !os.IsNotExist(err) {
		t.Fatal("a tampered binary must not be installed")
	}
}

// A file that verifies but is not a Windows executable is never run.
func TestInstallPs1RejectsNonPE(t *testing.T) {
	skipUnlessWindows(t)
	notPE := []byte("@echo off\r\necho pwned\r\n")
	name := "ovp-agent_9.9.9_windows_" + windowsArch() + ".exe"
	hub := fakeHub(t, map[string][]byte{"SHA256SUMS": []byte(hexSum(notPE) + "  " + name + "\n"), name: notPE})

	r := runInstallPs1(t, hub.URL, "-NoService")
	if r.code == 0 || !strings.Contains(r.out, "not a Windows executable") {
		t.Fatalf("exit %d\n%s", r.code, r.out)
	}
	if r.log != "" || strings.Contains(r.out, "pwned") {
		t.Fatalf("a non-PE file was executed: %s", r.log)
	}
	if _, err := os.Stat(filepath.Join(r.installDir, "ovp-agent.exe")); !os.IsNotExist(err) {
		t.Fatal("a non-PE file was installed")
	}
}

// Lines that only resemble the wanted entry must not be picked, even when
// they come last: the file name has to be well formed and match exactly
// (letter case included), and the hash has to be strict.
func TestInstallPs1IgnoresMalformedSums(t *testing.T) {
	exe := fakeAgentExe(t)
	suffix := "_windows_" + windowsArch() + ".exe"
	good := "ovp-agent_9.9.9" + suffix
	bad := []byte("MZ bad")
	sum := hexSum(bad)
	sums := hexSum(exe) + "  " + good + "\n" +
		sum + "  ../ovp-agent_9.9.10" + suffix + "\n" + // path
		sum + "  xovp-agent_9.9.10" + suffix + "\n" + // prefix
		sum + "  ovp-agent_9.9.10" + suffix + ".sig\n" + // suffix
		sum + "  ovp-agent_9_9" + suffix + "\n" + // "_" in the version
		sum + "  ovp-agent_9..9" + suffix + "\n" + // ".."
		strings.ToUpper(sum) + "  ovp-agent_9.9.11" + suffix + "\n" + // upper-case hash
		sum + "  OVP-AGENT_9.9.11" + strings.ToUpper(suffix) + "\n" + // upper-case name
		sum + " ovp-agent_9.9.12" + suffix + "\n" + // one space
		sum + "\tovp-agent_9.9.12" + suffix + "\n" + // tab
		sum + "  ovp-agent_9.9.13" + suffix + " \n" + // trailing space
		sum + "  ovp-agent_9.9.14" + suffix + "\r\n" // CRLF
	files := map[string][]byte{"SHA256SUMS": []byte(sums), good: exe}
	for _, v := range []string{"9.9.10", "9.9.11", "9.9.12", "9.9.13", "9.9.14"} {
		files["ovp-agent_"+v+suffix] = bad
	}
	hub := fakeHub(t, files)
	gh := fakeHub(t, nil)

	r := runInstallPs1(t, hub.URL, "-NoService", "-GithubMirror", gh.URL)
	if r.code != 0 {
		t.Fatalf("exit %d\n%s", r.code, r.out)
	}
	if b, _ := os.ReadFile(filepath.Join(r.installDir, "ovp-agent.exe")); string(b) != string(exe) {
		t.Fatalf("a malformed SHA256SUMS line was used:\n%s", r.out)
	}
	if !strings.Contains(r.out, "downloaded "+good) {
		t.Errorf("wrong file:\n%s", r.out)
	}
}

// A file name listed twice is ambiguous and treated as not listed, so the
// script goes on to GitHub instead of picking one of the two hashes.
func TestInstallPs1DuplicateSumsLineIsNotListed(t *testing.T) {
	exe := fakeAgentExe(t)
	name := "ovp-agent_9.9.9_windows_" + windowsArch() + ".exe"
	sums := hexSum(exe) + "  " + name + "\n" + strings.Repeat("3", 64) + "  " + name + "\n"
	hub := fakeHub(t, map[string][]byte{"SHA256SUMS": []byte(sums), name: exe})
	gh := fakeHub(t, nil)

	r := runInstallPs1(t, hub.URL, "-NoService", "-GithubMirror", gh.URL)
	if r.code == 0 || !strings.Contains(r.out, "trying GitHub") {
		t.Fatalf("exit %d\n%s", r.code, r.out)
	}
	if _, err := os.Stat(filepath.Join(r.installDir, "ovp-agent.exe")); !os.IsNotExist(err) {
		t.Fatal("installed from an ambiguous SHA256SUMS")
	}
}

func TestInstallPs1FallsBackToGitHubThroughMirror(t *testing.T) {
	exe := fakeAgentExe(t)
	hub := fakeHub(t, nil) // hub has no agent files
	archiveName := "ovp-agent_9.9.9_windows_" + windowsArch() + ".zip"
	archive := ghtest.Zip(map[string][]byte{"ovp-agent.exe": exe, "LICENSE": []byte("x")})
	sums := hexSum(archive) + "  " + archiveName + "\n" + strings.Repeat("2", 64) + "  SHA256SUMS.sig\n"
	mirror := githubMirror(t, map[string][]byte{"SHA256SUMS": []byte(sums), archiveName: archive})

	r := runInstallPs1(t, hub.URL, "-NoService", "-GithubMirror", mirror.URL+"/")
	if r.code != 0 {
		t.Fatalf("exit %d\n%s", r.code, r.out)
	}
	if b, _ := os.ReadFile(filepath.Join(r.installDir, "ovp-agent.exe")); string(b) != string(exe) {
		t.Fatal("binary from the GitHub archive was not installed")
	}
	if strings.Contains(r.log, "install") {
		t.Errorf("-NoService must skip service registration, got: %s", r.log)
	}
}

func TestInstallPs1GitHubTamperedArchiveFails(t *testing.T) {
	exe := fakeAgentExe(t)
	hub := fakeHub(t, nil)
	archiveName := "ovp-agent_9.9.9_windows_" + windowsArch() + ".zip"
	archive := ghtest.Zip(map[string][]byte{"ovp-agent.exe": exe})
	sums := strings.Repeat("4", 64) + "  " + archiveName + "\n"
	mirror := githubMirror(t, map[string][]byte{"SHA256SUMS": []byte(sums), archiveName: archive})

	r := runInstallPs1(t, hub.URL, "-NoService", "-GithubMirror", mirror.URL)
	if r.code == 0 || !strings.Contains(r.out, "SHA-256 mismatch") {
		t.Fatalf("exit %d\n%s", r.code, r.out)
	}
	if _, err := os.Stat(filepath.Join(r.installDir, "ovp-agent.exe")); !os.IsNotExist(err) {
		t.Fatal("a tampered archive must not be installed")
	}
}

// Only an archive member named exactly ovp-agent.exe is used.
func TestInstallPs1GitHubArchiveWithoutAgent(t *testing.T) {
	exe := fakeAgentExe(t)
	hub := fakeHub(t, nil)
	archiveName := "ovp-agent_9.9.9_windows_" + windowsArch() + ".zip"
	archive := ghtest.Zip(map[string][]byte{"sub/ovp-agent.exe": exe, "OVP-AGENT.EXE": exe})
	mirror := githubMirror(t, map[string][]byte{"SHA256SUMS": []byte(hexSum(archive) + "  " + archiveName + "\n"), archiveName: archive})

	r := runInstallPs1(t, hub.URL, "-NoService", "-GithubMirror", mirror.URL)
	if r.code == 0 || !strings.Contains(r.out, "does not contain ovp-agent.exe") {
		t.Fatalf("exit %d\n%s", r.code, r.out)
	}
	if r.log != "" {
		t.Fatalf("ran something: %s", r.log)
	}
}

func TestInstallPs1RequiresToken(t *testing.T) {
	r := runInstallPs1(t, "", "-Hub", "https://mon.example.com")
	if r.code == 0 || !strings.Contains(r.out, "-Token or -EnrollToken") {
		t.Fatalf("exit %d\n%s", r.code, r.out)
	}
}

func TestInstallPs1ArgumentErrors(t *testing.T) {
	for name, c := range map[string]struct {
		args []string
		want string
	}{
		"no hub":              {[]string{"-Token", "t"}, "-Hub is required"},
		"bad scheme":          {[]string{"-Hub", "ftp://x.example", "-Token", "t"}, "-Hub must start with"},
		"bad mirror scheme":   {[]string{"-Hub", "https://x.example", "-Token", "t", "-GithubMirror", "file:///C:/x"}, "-GithubMirror must start with"},
		"quote in name":       {[]string{"-Hub", "https://x.example", "-Token", "t", "-Name", `a" --hub "https://evil.example`}, "-Name must not"},
		"backslash at end":    {[]string{"-Hub", "https://x.example", "-Token", "t", "-Name", `a b\`}, "-Name must not"},
		"control char in hub": {[]string{"-Hub", "https://x.example/\tx", "-Token", "t"}, "-Hub must not"},
	} {
		r := runInstallPs1(t, "", c.args...)
		if r.code == 0 || !strings.Contains(r.out, c.want) || r.log != "" {
			t.Errorf("%s: exit %d, log %q, output:\n%s", name, r.code, r.log, r.out)
		}
	}
}

func TestRenderReplacesPs1Placeholder(t *testing.T) {
	out := render(installPs1, "https://mon.example.com")
	if strings.Contains(out, hubPlaceholder) || !strings.Contains(out, "$HubDefault = 'https://mon.example.com'\n") {
		t.Fatal("placeholder was not rendered")
	}
}

// Windows PowerShell 5.1 reads a script file without a byte order mark in
// the ANSI code page, so the script is kept to ASCII.
func TestInstallPs1IsASCII(t *testing.T) {
	for i, line := range strings.Split(installPs1, "\n") {
		if !isASCII(line) {
			t.Errorf("install.ps1:%d is not ASCII: %q", i+1, line)
		}
	}
}

func TestPs1TemplateHasOnePlaceholder(t *testing.T) {
	if n := strings.Count(installPs1, hubPlaceholder); n != 1 {
		t.Fatalf("install.ps1 holds %d placeholders, want exactly one", n)
	}
	if !strings.Contains(installPs1, "$HubDefault = '"+hubPlaceholder+"'\n") {
		t.Fatal("the placeholder must be the whole single-quoted value of $HubDefault")
	}
}

// PowerShell also ends single-quoted strings at the typographic quotes
// U+2018 to U+201B, so render drops any address that is not plain ASCII.
func TestRenderRefusesNonASCII(t *testing.T) {
	for _, u := range []string{
		"https://x.example/\u2019; calc; \u2019",
		"https://x.example/\u2018",
		"https://x.example/\u201a",
		"https://x.example/\u201b",
		"https://b\u00fccher.example",
		"https://x.example/\u0085",
	} {
		if out := render(installPs1, u); !strings.Contains(out, "$HubDefault = ''\n") || strings.Contains(out, "x.example") {
			t.Errorf("render(install.ps1, %q) did not drop the address", u)
		}
		if out := render(installSh, u); !strings.Contains(out, "HUB_DEFAULT=''\n") || strings.Contains(out, "x.example") {
			t.Errorf("render(install.sh, %q) did not drop the address", u)
		}
	}
}

func TestInstallPs1UnsafeRenderedURLNeedsHub(t *testing.T) {
	for _, u := range []string{
		"https://x.example/'; Write-Output injected; '",
		"https://x.example/\u2019; Write-Output injected; \u2019",
	} {
		r := runInstallPs1(t, u, "-Token", "t")
		if r.code == 0 || strings.Contains(r.out, "injected") || !strings.Contains(r.out, "-Hub is required") {
			t.Errorf("%q: exit %d, output:\n%s", u, r.code, r.out)
		}
	}
}
