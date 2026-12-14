package installer

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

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

// Windows PowerShell 5.1 started from PowerShell 7 inherits a PSModulePath
// on which it cannot load the script functions of its Utility module (CI on
// windows-latest hit this with Get-FileHash), so the script calls none.
func TestInstallPs1AvoidsUtilityScriptFunctions(t *testing.T) {
	runPowerShellCheck(t, `$ast = [System.Management.Automation.Language.Parser]::ParseFile($args[0], [ref]$null, [ref]$null); `+
		`$bad = 'Get-FileHash', 'New-TemporaryFile', 'New-Guid', 'Format-Hex', 'Import-PowerShellDataFile', 'ConvertFrom-SddlString'; `+
		`$found = @($ast.FindAll({ param($n) $n -is [System.Management.Automation.Language.CommandAst] -and $bad -contains $n.GetCommandName() }, $true)); `+
		`if ($found.Count -gt 0) { $found | ForEach-Object { Write-Output $_.Extent.Text }; exit 1 }`)
}

// codeRunners defines $isRunner, which matches the AST nodes that run a
// string as code or start a program other than through the call operator.
const codeRunners = `$isRunner = { param($n)
	if ($n -is [System.Management.Automation.Language.CommandAst]) {
		return @('iex', 'Invoke-Expression', 'Start-Process', 'start', 'saps', 'icm', 'Invoke-Command') -contains $n.GetCommandName()
	}
	if ($n -is [System.Management.Automation.Language.InvokeMemberExpressionAst]) {
		$m = $n.Member.Extent.Text
		if (@('InvokeScript', 'AddScript', 'NewScriptBlock') -contains $m) { return $true }
		return $m -eq 'Create' -and $n.Expression -is [System.Management.Automation.Language.TypeExpressionAst] -and
			@('scriptblock', 'System.Management.Automation.ScriptBlock') -contains $n.Expression.TypeName.FullName
	}
	return $false
}
`

// Nothing downloaded or given by the user is ever evaluated as code.
func TestInstallPs1NeverInvokesExpressions(t *testing.T) {
	// The matcher itself finds every kind of runner, and not the call operator.
	sample := `iex 'x'; icm { 1 }; start notepad; saps notepad; [scriptblock]::Create('x'); ` +
		`[System.Management.Automation.ScriptBlock]::Create('x'); $ExecutionContext.InvokeCommand.InvokeScript('x'); & 'C:\x.exe' a`
	runPowerShellCheck(t, codeRunners+`$sample = @'
`+sample+`
'@
$n = @([System.Management.Automation.Language.Parser]::ParseInput($sample, [ref]$null, [ref]$null).FindAll($isRunner, $true)).Count
if ($n -ne 7) { Write-Output "matcher found $n of 7"; exit 1 }
`)

	runPowerShellCheck(t, codeRunners+`$ast = [System.Management.Automation.Language.Parser]::ParseFile($args[0], [ref]$null, [ref]$null)
$found = @($ast.FindAll($isRunner, $true))
if ($found.Count -gt 0) { $found | ForEach-Object { Write-Output $_.Extent.Text }; exit 1 }
`)
}

// runPs1Functions defines every function of the rendered script in a
// PowerShell session and runs body there, with a scratch directory in $dir.
// It returns the output lines.
func runPs1Functions(t *testing.T, body string) []string {
	t.Helper()
	load := `$script = $args[0]; $dir = $args[1]; ` +
		`$ast = [System.Management.Automation.Language.Parser]::ParseFile($script, [ref]$null, [ref]$null); ` +
		`foreach ($f in $ast.FindAll({ param($n) $n -is [System.Management.Automation.Language.FunctionDefinitionAst] }, $true)) { ` +
		`. ([scriptblock]::Create($f.Extent.Text)) }; `
	ps := findPowerShell(t)
	out, err := exec.Command(ps, "-NoProfile", "-NonInteractive", "-Command",
		"& { "+load+body+" } '"+writePs1(t, "")+"' '"+t.TempDir()+"'").CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	return strings.Split(strings.ReplaceAll(strings.TrimSpace(string(out)), "\r\n", "\n"), "\n")
}

// psChain is a PowerShell [Uri[]] expression for the addresses of a
// redirect chain; an address starting with "/" is a relative one.
func psChain(addrs ...string) string {
	var parts []string
	for _, a := range addrs {
		if strings.HasPrefix(a, "/") {
			parts = append(parts, "(New-Object Uri('"+a+"', [UriKind]::Relative))")
		} else {
			parts = append(parts, "([Uri]'"+a+"')")
		}
	}
	return "([Uri[]]@(" + strings.Join(parts, ", ") + "))"
}

// Every hop of a redirect chain is checked: once https, always https.
func TestInstallPs1RedirectChain(t *testing.T) {
	hops := func(n int) []string {
		var c []string
		for i := 0; i <= n; i++ {
			c = append(c, fmt.Sprintf("https://h%d.example/", i))
		}
		return c
	}
	cases := []struct {
		chain []string
		want  string // "ok", or the type of the exception
	}{
		{[]string{"https://a.example/x", "http://b.example/y", "https://c.example/z"}, "SecurityException"},
		{[]string{"https://a.example/x", "http://a.example/x"}, "SecurityException"},
		{[]string{"HTTPS://a.example/x", "HTTP://b.example/y"}, "SecurityException"},
		{[]string{"http://a.example/x", "https://b.example/y", "http://c.example/z"}, "SecurityException"},
		{[]string{"https://a.example/x", "file:///C:/Windows/win.ini"}, "SecurityException"},
		{[]string{"http://a.example/x", "ftp://b.example/y"}, "SecurityException"},
		{[]string{"https://a.example/x", "/y"}, "SecurityException"},
		{[]string{"https://a.example/x", "https://b.example/y", "https://c.example/z"}, "ok"},
		{[]string{"http://a.example/x", "http://b.example/y", "https://c.example/z"}, "ok"},
		{[]string{"http://a.example/x"}, "ok"},
		{hops(10), "ok"},
		{hops(11), "RuntimeException"},
	}
	var body strings.Builder
	for i, c := range cases {
		fmt.Fprintf(&body, "try { Assert-RedirectChain %s; 'case%d ok' } catch { 'case%d ' + $_.Exception.GetType().Name }; ", psChain(c.chain...), i, i)
	}
	lines := runPs1Functions(t, body.String())
	for i, c := range cases {
		if want := fmt.Sprintf("case%d %s", i, c.want); i >= len(lines) || lines[i] != want {
			t.Errorf("%v: want %q, got lines %q", c.chain, want, lines)
		}
	}
}

// Copy-Limited fails once the size limit is passed.
func TestInstallPs1CopyLimited(t *testing.T) {
	lines := runPs1Functions(t, `$data = [byte[]](1..10); `+
		`Copy-Limited (New-Object IO.MemoryStream(,$data)) (Join-Path $dir 'a') 10; 'a ' + (Get-Item (Join-Path $dir 'a')).Length; `+
		`try { Copy-Limited (New-Object IO.MemoryStream(,$data)) (Join-Path $dir 'b') 9; 'b ok' } catch { 'b ' + $_.Exception.GetType().Name }`)
	if got, want := strings.Join(lines, "|"), "a 10|b SecurityException"; got != want {
		t.Errorf("want %q, got %q", want, got)
	}
}

// redirector answers the paths in routes with a redirect to the address
// given, and anything else with 404.
func redirector(t *testing.T, routes map[string]string, hits *atomic.Int32) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if hits != nil {
			hits.Add(1)
		}
		loc, ok := routes[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Location", loc)
		w.WriteHeader(http.StatusFound)
	}))
	t.Cleanup(srv.Close)
	return srv
}

// A chain of plain-http redirects, relative ones included, is followed.
func TestInstallPs1FollowsHTTPRedirects(t *testing.T) {
	exe := fakeAgentExe(t)
	name := "ovp-agent_9.9.9_windows_" + windowsArch() + ".exe"
	target := fakeHub(t, map[string][]byte{"SHA256SUMS": []byte(hexSum(exe) + "  " + name + "\n"), name: exe})
	hub := redirector(t, map[string]string{
		"/dl/SHA256SUMS": target.URL + "/dl/SHA256SUMS",
		"/dl/" + name:    "../hop/" + name,
		"/hop/" + name:   target.URL + "/dl/" + name,
	}, nil)

	r := runInstallPs1(t, hub.URL, "-NoService")
	if r.code != 0 {
		t.Fatalf("exit %d\n%s", r.code, r.out)
	}
	if b, _ := os.ReadFile(filepath.Join(r.installDir, "ovp-agent.exe")); string(b) != string(exe) {
		t.Fatalf("the binary behind the redirects was not installed:\n%s", r.out)
	}
}

// A redirect loop stops after 10 redirects, and the reason is shown before
// GitHub is tried.
func TestInstallPs1RedirectLimit(t *testing.T) {
	skipUnlessWindows(t)
	var hits atomic.Int32
	hub := redirector(t, map[string]string{"/dl/SHA256SUMS": "/dl/SHA256SUMS"}, &hits)
	gh := fakeHub(t, nil)

	r := runInstallPs1(t, hub.URL, "-NoService", "-GithubMirror", gh.URL)
	if r.code == 0 || !strings.Contains(r.out, "more than 10 redirects") || !strings.Contains(r.out, "trying GitHub") {
		t.Fatalf("exit %d\n%s", r.code, r.out)
	}
	if n := hits.Load(); n != 11 {
		t.Errorf("the hub was asked %d times, want 11", n)
	}
}

// Get-File, over plain http: a redirect without a Location fails and leaves
// no file behind, and so does a body over the size limit; a protocol-relative
// Location ("//host:port/path") is resolved against the current address and
// followed.
func TestInstallPs1GetFileEdgeCases(t *testing.T) {
	skipUnlessWindows(t)
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/noloc":
			w.WriteHeader(http.StatusFound)
			w.Write([]byte("partial body"))
		case "/protocol-relative":
			w.Header().Set("Location", "//"+strings.TrimPrefix(srv.URL, "http://")+"/final")
			w.WriteHeader(http.StatusMovedPermanently)
		case "/final":
			w.Write([]byte("hello"))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	lines := runPs1Functions(t, strings.ReplaceAll(`
$a = Join-Path $dir 'a'
try { Get-File 'SRV/noloc' $a 1MB; 'a ok' } catch { 'a ' + $_.Exception.Message }
'a exists ' + (Test-Path -LiteralPath $a)
$b = Join-Path $dir 'b'
Get-File 'SRV/protocol-relative' $b 1MB
'b ' + [IO.File]::ReadAllText($b)
$c = Join-Path $dir 'c'
try { Get-File 'SRV/final' $c 3; 'c ok' } catch { 'c ' + $_.Exception.GetType().Name }
'c exists ' + (Test-Path -LiteralPath $c)
`, "SRV", srv.URL))
	want := "a HTTP 302 without a Location header|a exists False|b hello|c SecurityException|c exists False"
	if got := strings.Join(lines, "|"); got != want {
		t.Errorf("want %q\ngot  %q", want, got)
	}
}

// A session that had turned certificate validation off gets a warning; the
// callback is cleared for the install and put back afterwards.
func TestInstallPs1EnforcesCertificateValidation(t *testing.T) {
	hub := hubWithAgent(t, fakeAgentExe(t))
	ps := findPowerShell(t)
	dir := t.TempDir()
	command := `$text = [IO.File]::ReadAllText($args[0]); ` +
		`[Net.ServicePointManager]::ServerCertificateValidationCallback = { $true }; ` +
		`$before = [Net.ServicePointManager]::ServerCertificateValidationCallback; ` +
		`& ([scriptblock]::Create($text)) -NoService; ` +
		`Write-Output ("after: restored=" + [object]::ReferenceEquals($before, [Net.ServicePointManager]::ServerCertificateValidationCallback))`
	cmd := exec.Command(ps, "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-Command",
		"& { "+command+" } '"+writePs1(t, hub)+"'")
	cmd.Env = append(cleanEnv(), "OVP_INSTALL_DIR="+filepath.Join(dir, "agent"), "OVP_FAKE_LOG="+filepath.Join(dir, "agent.log"))
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if !strings.Contains(string(out), "warning: this session had replaced certificate validation") {
		t.Errorf("no warning:\n%s", out)
	}
	if !strings.Contains(string(out), "after: restored=True") {
		t.Errorf("the callback was not put back:\n%s", out)
	}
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

// cleanEnv returns this process's environment without any OVP_ variable,
// which would change what the script does.
func cleanEnv() []string {
	var env []string
	for _, e := range os.Environ() {
		if !strings.HasPrefix(strings.ToUpper(e), "OVP_") {
			env = append(env, e)
		}
	}
	return env
}

// runInstallPs1With runs the rendered script with -File, OVP_INSTALL_DIR set
// to installDir (a fresh "agent" path when empty) and env added to the
// environment, from which inherited OVP_ variables are removed.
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
	cmd.Env = append(cleanEnv(), "OVP_INSTALL_DIR="+r.installDir, "OVP_FAKE_LOG="+logPath)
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
	want := argv("version") + argv("install", "--hub", hub.URL, "--name", "win 1") + "env OVP_TOKEN=tok-123 OVP_ENROLL_TOKEN=\n"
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
		if want := argv("version") + argv("install", "--hub", hub) + c.want; r.log != want {
			t.Errorf("%v %v:\nwant:\n%s\ngot:\n%s", c.env, c.args, want, r.log)
		}
		if strings.Contains(r.out, "-env") || strings.Contains(r.out, "-flag") {
			t.Errorf("the token must not be echoed:\n%s", r.out)
		}
	}
}

// Run the documented ways, in the user's own session: through
// Invoke-Expression and as a script block. Neither leaves the script's
// preferences or TLS setting behind. The token variables are removed once
// the agent is installed and kept otherwise; the script-block form keeps
// the caller's variables that share a parameter's name.
func TestInstallPs1InSession(t *testing.T) {
	hub := hubWithAgent(t, fakeAgentExe(t))
	ps := findPowerShell(t)
	for _, c := range []struct {
		name, invoke string
		wantLog      string // the agent's log
		wantAfter    string // state of the session afterwards
	}{
		{"iex", `iex $text`,
			argv("version") + argv("install", "--hub", hub) + "env OVP_TOKEN= OVP_ENROLL_TOKEN=enr-env\n", "tokens=[] tls=192 "},
		{"scriptblock", `$Hub = 'keep'; & ([scriptblock]::Create($text)) -EnrollToken enr-param`,
			argv("version") + argv("install", "--hub", hub) + "env OVP_TOKEN= OVP_ENROLL_TOKEN=enr-param\n", "tokens=[] tls=192 hub=keep"},
		{"no service", `$Hub = 'keep'; & ([scriptblock]::Create($text)) -NoService`,
			argv("version"), "tokens=[enr-env] tls=192 hub=keep"},
	} {
		dir := t.TempDir()
		logPath := filepath.Join(dir, "agent.log")
		command := `$text = [IO.File]::ReadAllText($args[0]); $env:OVP_ENROLL_TOKEN = 'enr-env'; ` +
			`[Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls; ` + c.invoke + `; ` +
			`Write-Output ("after: EAP=" + $ErrorActionPreference + " tokens=[" + $env:OVP_TOKEN + $env:OVP_ENROLL_TOKEN + "] tls=" + ` +
			`[int][Net.ServicePointManager]::SecurityProtocol + " hub=" + $Hub)`
		cmd := exec.Command(ps, "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-Command",
			"& { "+command+" } '"+writePs1(t, hub)+"'")
		cmd.Env = append(cleanEnv(), "OVP_INSTALL_DIR="+filepath.Join(dir, "agent"), "OVP_FAKE_LOG="+logPath)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%s: %v\n%s", c.name, err, out)
		}
		if !strings.Contains(string(out), "after: EAP=Continue "+c.wantAfter) {
			t.Errorf("%s: want %q in:\n%s", c.name, c.wantAfter, out)
		}
		if b, _ := os.ReadFile(logPath); string(b) != c.wantLog {
			t.Errorf("%s: agent log:\n%s\nwant:\n%s", c.name, b, c.wantLog)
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
	// agent's leftovers, nothing else. It never runs the installed binary
	// (the service account may have replaced it) and asks the service
	// manager about the service instead; the name used here does not exist.
	for _, f := range []string{"ovp-agent.exe.bak", "ovp-agent.exe.failed", "ovp-agent.exe.123.new", ".ovp-agent-upgrade-1.exe",
		"ovp-agent.exe.managed-by", ".ovp-agent.exe.managed-by-123", "keep.txt", "ovp-agent.exe.keep"} {
		if err := os.WriteFile(filepath.Join(r.installDir, f), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	missing := "OvpAgentTest" + strconv.FormatInt(time.Now().UnixNano(), 36)
	u := runInstallPs1With(t, r.installDir, []string{"OVP_TOKEN=tok-env", "OVP_TEST_SERVICE_NAME=" + missing}, hub, "-Uninstall")
	if u.code != 0 {
		t.Fatalf("uninstall: exit %d\n%s", u.code, u.out)
	}
	if u.log != "" {
		t.Errorf("-Uninstall ran the installed binary: %q", u.log)
	}
	if !strings.Contains(u.out, "the "+missing+" service is not installed") {
		t.Errorf("-Uninstall did not look for the service:\n%s", u.out)
	}
	// The test hooks say what they change.
	for _, want := range []string{"test hook OVP_INSTALL_DIR", "test hook OVP_TEST_SERVICE_NAME: removing the " + missing + " service"} {
		if !strings.Contains(u.out, want) {
			t.Errorf("-Uninstall output lacks %q:\n%s", want, u.out)
		}
	}
	if u := runInstallPs1With(t, r.installDir, nil, hub, "-Uninstall"); u.code != 0 || !strings.Contains(u.out, "the service is left alone") {
		t.Errorf("-Uninstall without OVP_TEST_SERVICE_NAME: exit %d, want a note that the service is left alone\n%s", u.code, u.out)
	}
	for _, f := range []string{"ovp-agent.exe", "ovp-agent.exe.bak", "ovp-agent.exe.failed", "ovp-agent.exe.123.new", ".ovp-agent-upgrade-1.exe",
		"ovp-agent.exe.managed-by", ".ovp-agent.exe.managed-by-123"} {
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
	if strings.Contains(r.out, "trying GitHub") {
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

// runInstallPs1Block runs the rendered script the documented way, as a
// script block, with args (PowerShell source) after it; otherwise it is
// runInstallPs1With. Windows PowerShell 5.1 cannot bind "-Switch:$false"
// given to -File, so the three states of a switch are tested this way.
func runInstallPs1Block(t *testing.T, hubURL, args string) psRun {
	t.Helper()
	skipUnlessWindows(t)
	ps := findPowerShell(t)
	script := writePs1(t, hubURL)
	dir := t.TempDir()
	r := psRun{installDir: filepath.Join(dir, "agent")}
	logPath := filepath.Join(dir, "agent.log")
	cmd := exec.Command(ps, "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-Command",
		"& { & ([scriptblock]::Create([IO.File]::ReadAllText($args[0]))) "+args+" } '"+script+"'")
	cmd.Env = append(cleanEnv(), "OVP_INSTALL_DIR="+r.installDir, "OVP_FAKE_LOG="+logPath)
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

// -ProbeWrite has three states, as install.sh's --probe-write: left out,
// "ovp-agent install" gets nothing and keeps the stored choice; -ProbeWrite
// (or -ProbeWrite:$true) grants it; -ProbeWrite:$false takes it back.
func TestInstallPs1ProbeWrite(t *testing.T) {
	hub := hubWithAgent(t, fakeAgentExe(t))
	env := "env OVP_TOKEN= OVP_ENROLL_TOKEN=enr\n"
	for _, c := range []struct {
		args string
		want []string // extra arguments of "ovp-agent install"
	}{
		{"", nil},
		{"-ProbeWrite", []string{"--probe-write"}},
		{"-ProbeWrite:$true", []string{"--probe-write"}},
		{"-ProbeWrite:$false", []string{"--probe-write=false"}},
	} {
		r := runInstallPs1Block(t, hub, "-EnrollToken enr "+c.args)
		if r.code != 0 {
			t.Fatalf("%q: exit %d\n%s", c.args, r.code, r.out)
		}
		want := argv("version") + argv(append([]string{"install", "--hub", hub}, c.want...)...) + env
		if r.log != want {
			t.Errorf("%q:\nwant:\n%s\ngot:\n%s", c.args, want, r.log)
		}
	}

	// The switch given to -File works as well.
	r := runInstallPs1(t, hub, "-EnrollToken", "enr", "-ProbeWrite")
	if want := argv("version") + argv("install", "--hub", hub, "--probe-write") + env; r.code != 0 || r.log != want {
		t.Errorf("-File -ProbeWrite: exit %d\nwant:\n%s\ngot:\n%s\n%s", r.code, want, r.log, r.out)
	}
}

func TestInstallPs1ProbeWriteDryRun(t *testing.T) {
	const grant = "[dry-run] let multistep probes send write requests (-ProbeWrite)"
	const revoke = "[dry-run] limit multistep probes to GET and HEAD (-ProbeWrite:$false)"
	for _, c := range []struct {
		args       string
		want, lack []string
	}{
		{"", nil, []string{grant, revoke}},
		{"-ProbeWrite", []string{grant}, []string{revoke}},
		{"-ProbeWrite:$false", []string{revoke}, []string{grant}},
	} {
		r := runInstallPs1Block(t, "", "-Hub https://mon.example.com -EnrollToken enr -DryRun "+c.args)
		if r.code != 0 || r.log != "" {
			t.Fatalf("%q: exit %d, log %q\n%s", c.args, r.code, r.log, r.out)
		}
		for _, w := range c.want {
			if !strings.Contains(r.out, w) {
				t.Errorf("%q: output lacks %q:\n%s", c.args, w, r.out)
			}
		}
		for _, l := range c.lack {
			if strings.Contains(r.out, l) {
				t.Errorf("%q: output has %q:\n%s", c.args, l, r.out)
			}
		}
	}
}

// -NoService registers nothing, so -ProbeWrite (either way) cannot reach
// the agent's configuration: the script says so instead of ignoring it.
func TestInstallPs1ProbeWriteNoServiceWarns(t *testing.T) {
	hub := hubWithAgent(t, fakeAgentExe(t))
	const warning = "warning: -ProbeWrite has no effect with -NoService; set probe_write in config.yaml"
	for _, c := range []struct {
		args string
		warn bool
	}{
		{"-NoService", false},
		{"-NoService -ProbeWrite", true},
		{"-NoService -ProbeWrite:$false", true},
		{"-NoService -ProbeWrite -DryRun", true},
	} {
		r := runInstallPs1Block(t, hub, c.args)
		if r.code != 0 {
			t.Fatalf("%q: exit %d\n%s", c.args, r.code, r.out)
		}
		if got := strings.Contains(r.out, warning); got != c.warn {
			t.Errorf("%q: warning shown = %v, want %v:\n%s", c.args, got, c.warn, r.out)
		}
		if strings.Contains(r.log, "install") {
			t.Errorf("%q: -NoService ran install: %s", c.args, r.log)
		}
	}
}
