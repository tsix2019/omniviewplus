//go:build windows

package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"

	"github.com/tsix2019/omniviewplus/agent/config"
	"github.com/tsix2019/omniviewplus/agent/state"
	"github.com/tsix2019/omniviewplus/internal/installtype"
)

type execResult struct {
	specific bool
	code     uint32
}

func startHandler(t *testing.T, fn func(ctx context.Context) int) (chan<- svc.ChangeRequest, <-chan svc.Status, <-chan execResult) {
	t.Helper()
	requests := make(chan svc.ChangeRequest)
	statuses := make(chan svc.Status, 16)
	done := make(chan execResult, 1)
	go func() {
		specific, code := (&serviceHandler{run: fn}).Execute(nil, requests, statuses)
		done <- execResult{specific, code}
	}()
	return requests, statuses, done
}

func next[T any](t *testing.T, ch <-chan T, what string) T {
	t.Helper()
	select {
	case v := <-ch:
		return v
	case <-time.After(5 * time.Second):
		t.Fatalf("timed out waiting for %s", what)
	}
	var zero T
	return zero
}

func TestServiceHandlerStopsOnRequest(t *testing.T) {
	stopped := make(chan struct{})
	requests, statuses, done := startHandler(t, func(ctx context.Context) int {
		<-ctx.Done()
		close(stopped)
		return 0
	})
	if s := next(t, statuses, "StartPending"); s.State != svc.StartPending {
		t.Errorf("first status = %v", s.State)
	}
	running := next(t, statuses, "Running")
	if running.State != svc.Running || running.Accepts&svc.AcceptStop == 0 || running.Accepts&svc.AcceptShutdown == 0 {
		t.Errorf("second status = %+v, want Running accepting stop and shutdown", running)
	}

	requests <- svc.ChangeRequest{Cmd: svc.Interrogate, CurrentStatus: running}
	if s := next(t, statuses, "the interrogate reply"); s.State != svc.Running {
		t.Errorf("interrogate reply = %v", s.State)
	}

	requests <- svc.ChangeRequest{Cmd: svc.Stop}
	if s := next(t, statuses, "StopPending"); s.State != svc.StopPending || s.WaitHint == 0 {
		t.Errorf("status after stop = %+v, want StopPending with a wait hint", s)
	}
	next(t, stopped, "the agent to stop")
	if r := next(t, done, "Execute to return"); r.specific || r.code != 0 {
		t.Errorf("Execute returned %+v, want a clean stop", r)
	}
}

func TestServiceHandlerReportsFailure(t *testing.T) {
	_, statuses, done := startHandler(t, func(context.Context) int { return 2 })
	next(t, statuses, "StartPending")
	next(t, statuses, "Running")
	if r := next(t, done, "Execute to return"); !r.specific || r.code != 2 {
		t.Errorf("Execute returned %+v, want service-specific exit code 2", r)
	}
}

func TestWindowsBinaryPath(t *testing.T) {
	if got := windowsBinaryPath(`D:\Program Files`); got != `D:\Program Files\OmniViewPlus\agent\ovp-agent.exe` {
		t.Errorf("windowsBinaryPath = %q", got)
	}
	if got := windowsBinaryPath(""); got != `C:\Program Files\OmniViewPlus\agent\ovp-agent.exe` {
		t.Errorf("fallback = %q", got)
	}
}

func TestPlaceBinary(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "download.exe")
	dst := filepath.Join(dir, "OmniViewPlus", "agent", "ovp-agent.exe")
	if err := os.WriteFile(src, []byte("agent binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := placeBinary(src, dst); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(dst); err != nil || string(b) != "agent binary" {
		t.Errorf("installed binary = %q, %v", b, err)
	}
	// Installing from the installed location (any letter case) is a no-op.
	if err := placeBinary(strings.ToUpper(dst), dst); err != nil {
		t.Errorf("placing a file onto itself: %v", err)
	}
	if b, _ := os.ReadFile(dst); string(b) != "agent binary" {
		t.Errorf("binary after the no-op = %q", b)
	}
	// The source is opened once and must be a regular file.
	if err := placeBinary(dir, filepath.Join(dir, "other", "ovp-agent.exe")); err == nil || !strings.Contains(err.Error(), "regular file") {
		t.Errorf("a directory as the source: err = %v", err)
	}
}

func TestRunAsServiceIsNotHandledInteractively(t *testing.T) {
	handled, _ := runAsService(func(context.Context) int {
		t.Error("the function must not run outside a service session")
		return 0
	})
	if handled {
		t.Error("a test process is not a Windows service")
	}
}

// ---------- installation helpers ----------

// The service runs as its own virtual account, not the shared LocalService,
// and every ACL names that account's SID.
func TestServiceAccount(t *testing.T) {
	if serviceAccount != `NT SERVICE\OmniViewPlusAgent` || serviceName != "OmniViewPlusAgent" {
		t.Errorf("service %q runs as %q", serviceName, serviceAccount)
	}
	if serviceSID != state.ServiceSID(serviceName) {
		t.Errorf("serviceSID = %s", serviceSID)
	}
	// What install sets on a new service and on an existing one, whatever
	// account and password the existing one had.
	c := withServiceAccount(mgr.Config{ServiceStartName: `NT AUTHORITY\LocalService`, Password: "secret", DisplayName: "keep"})
	if c.ServiceStartName != serviceAccount || c.Password != "" || c.SidType != windows.SERVICE_SID_TYPE_UNRESTRICTED || c.DisplayName != "keep" {
		t.Errorf("service config = %+v", c)
	}
	sd, err := windows.SecurityDescriptorFromString(configSDDL)
	if err != nil {
		t.Fatal(err)
	}
	if s := sd.String(); !strings.Contains(s, "(A;;FR;;;"+serviceSID+")") || strings.Contains(s, ";LS)") {
		t.Errorf("configSDDL = %s", s)
	}
}

// The program directory: the service account gets Modify, inherited by the
// files, so that the self-upgrade can rename and replace the binary; the
// LocalService grant of earlier versions is removed. Well-known SIDs keep
// icacls independent of the display language. A package manager's copy is
// upgraded by that package manager, never by the service, which may then
// only read and run it: the record next to the binary stays an
// administrator's.
func TestProgramDirACL(t *testing.T) {
	dir := `C:\Program Files\OmniViewPlus\agent`
	for _, c := range []struct {
		managed bool
		perm    string
	}{{false, "M"}, {true, "RX"}} {
		got := programDirACL(dir, c.managed)
		want := [][]string{
			{dir, "/grant:r", "*" + serviceSID + ":(OI)(CI)" + c.perm},
			{dir, "/remove:g", "*S-1-5-19"},
		}
		if len(got) != len(want) {
			t.Fatalf("managed %v: icacls calls = %q, want %q", c.managed, got, want)
		}
		for i := range want {
			if strings.Join(got[i], "|") != strings.Join(want[i], "|") {
				t.Errorf("managed %v: icacls call %d = %q, want %q", c.managed, i, got[i], want[i])
			}
		}
	}
}

// recordACLs replaces setACL with a recorder and returns the calls.
func recordACLs(t *testing.T) *[][]string {
	t.Helper()
	var calls [][]string
	orig := setACL
	setACL = func(path string, args ...string) error {
		calls = append(calls, append([]string{path}, args...))
		return nil
	}
	t.Cleanup(func() { setACL = orig })
	return &calls
}

// putBinary writes a fake agent binary at p.
func putBinary(t *testing.T, p string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("agent binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

// Installed from Scoop or WinGet, the service copy records the package
// manager next to it, so that the service reports a managed install and
// never replaces itself, and its directory is made read-only for the
// service. Reinstalling from the service copy keeps the record; installing a
// plain download removes it and gives the self-upgrade its Modify grant back.
func TestPlaceServiceBinaryRecordsThePackageManager(t *testing.T) {
	acls := recordACLs(t)
	owners := recordOwners(t)
	base := t.TempDir()
	bin := filepath.Join(base, "Program Files", "OmniViewPlus", "agent", "ovp-agent.exe")
	scoop := putBinary(t, filepath.Join(base, "Users", "me", "scoop", "apps", "ovp-agent", "1.2.3", "ovp-agent.exe"))
	winget := putBinary(t, filepath.Join(base, "Users", "me", "AppData", "Local", "Microsoft", "WinGet", "Packages",
		"tsix2019.OmniViewPlusAgent_Microsoft.Winget.Source_8wekyb3d8bbwe", "ovp-agent.exe"))
	plain := putBinary(t, filepath.Join(base, "Downloads", "ovp-agent.exe"))
	record := func() string {
		b, err := os.ReadFile(bin + installtype.MarkerSuffix)
		if errors.Is(err, os.ErrNotExist) {
			return "none"
		}
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}

	for _, c := range []struct{ name, exe, record, perm string }{
		{"from Scoop", scoop, "scoop\n", "RX"},
		{"again from the service copy", bin, "scoop\n", "RX"},
		{"from WinGet", winget, "winget\n", "RX"},
		{"from a plain download", plain, "none", "M"},
		{"again from the service copy without a record", bin, "none", "M"},
	} {
		*acls, *owners = nil, nil
		putBinary(t, bin+".bak")
		// A leftover of an upgrade the service made while it could
		// modify the directory: install removes it.
		leftover := putBinary(t, filepath.Join(filepath.Dir(bin), ".ovp-agent-upgrade-1.exe"))
		entries := []string{bin}
		if record() != "none" {
			entries = append(entries, bin+installtype.MarkerSuffix)
		}
		if err := placeServiceBinary(c.exe, bin); err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if b, err := os.ReadFile(bin); err != nil || string(b) != "agent binary" {
			t.Errorf("%s: service binary = %q, %v", c.name, b, err)
		}
		if got := record(); got != c.record {
			t.Errorf("%s: record = %q, want %q", c.name, got, c.record)
		}
		if len(*acls) == 0 || (*acls)[0][2] != "*"+serviceSID+":(OI)(CI)"+c.perm {
			t.Errorf("%s: icacls calls = %q, want the service granted %s", c.name, *acls, c.perm)
		}
		for _, p := range []string{bin + ".bak", leftover} {
			if _, err := os.Lstat(p); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("%s: %s was left: %v", c.name, filepath.Base(p), err)
			}
		}
		// In a managed install Administrators own every entry, so that the
		// service keeps no owner's right to change a DACL there.
		var want []string
		if c.perm == "RX" {
			want = []string{filepath.Dir(bin) + " S-1-5-32-544"}
			for _, p := range entries {
				want = append(want, p+" S-1-5-32-544")
			}
		}
		got := slices.Clone(*owners)
		slices.Sort(got)
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Errorf("%s: owner changes %q, want %q", c.name, got, want)
		}
	}
}

// Only regular files named like the self-upgrade's temporary files go;
// a directory or junction under that name stays, its contents untouched,
// and so does every other file. In a managed install Administrators take
// the entries over before icacls runs, so that icacls recomputes the
// inherited entries (CREATOR OWNER) for the new owner.
func TestPlaceServiceBinaryRemovesUpgradeLeftovers(t *testing.T) {
	var events []string
	origACL, origOwner := setACL, takeDirOwner
	setACL = func(path string, args ...string) error {
		events = append(events, "icacls")
		return nil
	}
	takeDirOwner = func(path string, owner *windows.SID) error {
		events = append(events, "owner "+filepath.Base(path))
		return nil
	}
	t.Cleanup(func() { setACL, takeDirOwner = origACL, origOwner })

	base := t.TempDir()
	bin := filepath.Join(base, "Program Files", "OmniViewPlus", "agent", "ovp-agent.exe")
	dir := filepath.Dir(bin)
	scoop := putBinary(t, filepath.Join(base, "Users", "me", "scoop", "apps", "ovp-agent", "1.2.3", "ovp-agent.exe"))
	leftover := putBinary(t, filepath.Join(dir, ".ovp-agent-upgrade-123.exe"))
	keep := putBinary(t, filepath.Join(dir, "notes.ovp-agent-upgrade-1.txt"))
	nested := putBinary(t, filepath.Join(dir, ".ovp-agent-upgrade-dir", "inner.exe"))
	outside := putBinary(t, filepath.Join(base, "outside", "keep.exe"))
	junction := filepath.Join(dir, ".ovp-agent-upgrade-junction")
	hasJunction := exec.Command("cmd", "/c", "mklink", "/J", junction, filepath.Dir(outside)).Run() == nil

	if err := placeServiceBinary(scoop, bin); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(leftover); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the upgrade leftover is still there: %v", err)
	}
	for _, p := range []string{keep, nested, outside} {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("%s was removed: %v", p, err)
		}
	}
	if hasJunction {
		if fi, err := os.Lstat(junction); err != nil || fi.Mode().IsRegular() {
			t.Errorf("the junction was removed or replaced: %v", err)
		}
	}
	firstACL := slices.Index(events, "icacls")
	if firstACL < 1 || !slices.Contains(events[:firstACL], "owner ovp-agent.exe") {
		t.Errorf("events %q: the owner change must come before icacls", events)
	}
}

// A failed icacls stops install before the record is written.
func TestPlaceServiceBinaryStopsWhenTheACLFails(t *testing.T) {
	orig := setACL
	setACL = func(string, ...string) error { return errors.New("icacls failed") }
	t.Cleanup(func() { setACL = orig })
	recordOwners(t)
	base := t.TempDir()
	bin := filepath.Join(base, "Program Files", "OmniViewPlus", "agent", "ovp-agent.exe")
	scoop := putBinary(t, filepath.Join(base, "Users", "me", "scoop", "apps", "ovp-agent", "1.2.3", "ovp-agent.exe"))
	if err := placeServiceBinary(scoop, bin); err == nil || !strings.Contains(err.Error(), "icacls failed") {
		t.Fatalf("err = %v, want the icacls error", err)
	}
	if _, err := os.Stat(bin + installtype.MarkerSuffix); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a record was written although the ACL was not set: %v", err)
	}
}

// A record next to any binary but the service's own copy is not trusted:
// whoever may write that directory could plant one and turn the
// self-upgrade off. The service copy's directory is the program directory,
// whose binary install runs only from an administrator's --force.
func TestPlaceServiceBinaryIgnoresOtherRecords(t *testing.T) {
	acls := recordACLs(t)
	base := t.TempDir()
	bin := filepath.Join(base, "Program Files", "OmniViewPlus", "agent", "ovp-agent.exe")
	plain := putBinary(t, filepath.Join(base, "Downloads", "ovp-agent.exe"))
	if err := os.WriteFile(plain+installtype.MarkerSuffix, []byte("winget\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := placeServiceBinary(plain, bin); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(bin + installtype.MarkerSuffix); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a record was written from an untrusted one: %v", err)
	}
	if len(*acls) == 0 || !strings.HasSuffix((*acls)[0][2], ":(OI)(CI)M") {
		t.Errorf("icacls calls = %q, want the self-upgrade's Modify grant", *acls)
	}
}

// The service account may modify the program directory, so an administrator
// running the binary from there is refused unless --force is given, like
// root on Unix. Without elevation install and uninstall stop, and update is
// not checked.
func TestWindowsPreflight(t *testing.T) {
	binDir := `C:\Program Files\OmniViewPlus\agent`
	install := privCheck{cmd: "install", needAdmin: true}
	if _, err := windowsPreflight(`C:\Temp\ovp-agent.exe`, binDir, false, install); err == nil || !strings.Contains(err.Error(), "elevated") {
		t.Errorf("not elevated: err = %v, want a hint to use an elevated prompt", err)
	}
	installed := `c:\program files\omniviewplus\AGENT\ovp-agent.exe`
	if w, err := windowsPreflight(installed, binDir, false, privCheck{cmd: "update"}); w != "" || err != nil {
		t.Errorf("update without elevation: %q, %v; want neither", w, err)
	}
	if w, err := windowsPreflight(`C:\Temp\ovp-agent.exe`, binDir, true, install); w != "" || err != nil {
		t.Errorf("fresh download: %q, %v; want no warning", w, err)
	}
	if w, err := windowsPreflight(installed, binDir, false, privCheck{cmd: "diagnose"}); w != "" || err != nil {
		t.Errorf("diagnose without elevation: %q, %v; want neither", w, err)
	}
	for cmd, advice := range map[string]string{"install": "install.ps1", "uninstall": "install.ps1 -Uninstall", "update": "install.ps1",
		"diagnose": "not elevated"} {
		_, err := windowsPreflight(installed, binDir, true, privCheck{cmd: cmd, needAdmin: cmd == "install" || cmd == "uninstall"})
		if err == nil {
			t.Errorf("%s: the installed binary was accepted", cmd)
			continue
		}
		for _, want := range []string{"refusing to run", serviceAccount, "--force", advice} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("%s: error %q lacks %q", cmd, err, want)
			}
		}
	}
	// Without elevation config.yaml cannot be read (only administrators and
	// the service may), so the advice points diagnose at an empty one.
	_, err := windowsPreflight(installed, binDir, true, privCheck{cmd: "diagnose"})
	if want := `"& '` + installed + `' diagnose --config NUL"`; err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("diagnose: err = %v, want the advice %s", err, want)
	}
	w, err := windowsPreflight(installed, binDir, true, privCheck{cmd: "uninstall", needAdmin: true, force: true})
	if err != nil || !strings.HasPrefix(w, "warning: --force: ") || !strings.Contains(w, serviceAccount) {
		t.Errorf("installed binary with --force: %q, %v; want a warning", w, err)
	}
}

func TestCheckWindowsPaths(t *testing.T) {
	const binDir = `C:\Program Files\OmniViewPlus\agent`
	ok := []struct{ cfg, state string }{
		{`C:\ProgramData\OmniViewPlus\agent\config.yaml`, `C:\ProgramData\OmniViewPlus\agent`},
		{`D:\ovp\config.yaml`, `D:\ovp\state`},
	}
	for _, c := range ok {
		if err := checkWindowsPaths(c.cfg, c.state, binDir, `C:\Windows`); err != nil {
			t.Errorf("%s, %s: %v", c.cfg, c.state, err)
		}
	}
	bad := []struct{ cfg, state, want string }{
		{`config.yaml`, `C:\ProgramData\OmniViewPlus\agent`, "absolute"},
		{`C:\ovp\config.yaml`, `C:\ovp\..\state`, "absolute"},
		{`C:\ovp\config.yaml`, `C:\`, "own"},
		{`C:\ovp\config.yaml`, `C:\Windows\System32`, "own"},
		{`C:\ovp\config.yaml`, `c:\windows`, "own"},
		{`C:\ovp\config.yaml`, binDir, "separate"},
		{`C:\ovp\config.yaml`, `C:\Program Files\OmniViewPlus`, "separate"},
		{binDir + `\config.yaml`, `C:\ovp`, "separate"},
	}
	for _, c := range bad {
		err := checkWindowsPaths(c.cfg, c.state, binDir, `C:\Windows`)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s, %s: err = %v, want one mentioning %q", c.cfg, c.state, err, c.want)
		}
	}
}

// Install makes the state directory private to the service; a directory that
// holds anything but the agent's own files is someone else's.
func TestCheckDedicated(t *testing.T) {
	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "config.yaml")
	if err := checkDedicated(filepath.Join(dir, "missing"), cfgPath); err != nil {
		t.Errorf("missing directory: %v", err)
	}
	for _, name := range []string{"state.json", "machine-id", "state.json.123.tmp", "config.yaml"} {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := checkDedicated(dir, cfgPath); err != nil {
		t.Errorf("agent files only: %v", err)
	}
	if err := checkDedicated(dir, filepath.Join(t.TempDir(), "config.yaml")); err == nil {
		t.Error("a config.yaml that is not the configuration file was accepted")
	}
	if err := os.WriteFile(filepath.Join(dir, "notes.txt"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := checkDedicated(dir, cfgPath); err == nil || !strings.Contains(err.Error(), "notes.txt") {
		t.Errorf("foreign file: err = %v", err)
	}
}

func TestTrustedOwner(t *testing.T) {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"S-1-5-18", "S-1-5-32-544", serviceSID, "S-1-5-80-956008885-3418522649-1831038044-1853292631-2271478464"} {
		if !trustedOwner(mustSID(t, s)) {
			t.Errorf("%s is not trusted", s)
		}
	}
	if !trustedOwner(user.User.Sid) {
		t.Error("the user running install is not trusted")
	}
	for _, s := range []string{"S-1-5-32-545", "S-1-1-0", "S-1-5-11", "S-1-5-21-1-2-3-1001", "S-1-5-19"} {
		if trustedOwner(mustSID(t, s)) {
			t.Errorf("%s is trusted", s)
		}
	}
}

// A directory that an ordinary user created first (anyone may create folders
// in %ProgramData%) is refused, wherever it is on the path.
func TestCheckOwners(t *testing.T) {
	users := mustSID(t, "S-1-5-32-545")
	system := mustSID(t, "S-1-5-18")
	var asked []string
	owner := func(p string) (*windows.SID, error) {
		asked = append(asked, p)
		switch p {
		case `C:\ProgramData\OmniViewPlus\agent`:
			return nil, windows.ERROR_FILE_NOT_FOUND
		case `C:\ProgramData\OmniViewPlus`:
			return users, nil
		}
		return system, nil
	}
	err := checkOwners(`C:\ProgramData\OmniViewPlus\agent`, owner)
	if err == nil || !strings.Contains(err.Error(), `C:\ProgramData\OmniViewPlus`) {
		t.Errorf("err = %v, want the squatted directory named", err)
	}
	asked = nil
	if err := checkOwners(`C:\ProgramData\Other\agent`, owner); err != nil {
		t.Errorf("trusted owners: %v", err)
	}
	if want := []string{`C:\ProgramData\Other\agent`, `C:\ProgramData\Other`, `C:\ProgramData`}; strings.Join(asked, "|") != strings.Join(want, "|") {
		t.Errorf("checked %q, want %q (the volume root is not checked)", asked, want)
	}
	if err := checkOwners(t.TempDir(), ownerOf); err != nil {
		t.Errorf("the test's own temporary directory: %v", err)
	}
}

// A reinstall that the checks refuse must not stop the running service, so
// install validates everything before it connects to the service manager.
func TestInstallValidatesBeforeTouchingTheService(t *testing.T) {
	t.Setenv("ProgramFiles", t.TempDir())
	connected := 0
	origConnect, origOwner := connectSCM, fileOwner
	t.Cleanup(func() { connectSCM, fileOwner = origConnect, origOwner })
	connectSCM = func() (*mgr.Mgr, error) {
		connected++
		return nil, errors.New("fake service manager")
	}
	users := mustSID(t, "S-1-5-32-545")
	var squatted string // fileOwner reports this directory as owned by Users
	fileOwner = func(p string) (*windows.SID, error) {
		if strings.EqualFold(p, squatted) {
			return users, nil
		}
		return ownerOf(p)
	}

	base := t.TempDir()
	stateDir := filepath.Join(base, "state")
	confDir := filepath.Join(base, "conf")
	cases := []struct {
		name, squat, foreign, want string
	}{
		{"squatted state directory", stateDir, "", "belongs to"},
		{"squatted configuration directory", confDir, "", "belongs to"},
		{"shared state directory", "", "notes.txt", "contains notes.txt"},
	}
	for _, c := range cases {
		for _, d := range []string{stateDir, confDir} {
			if err := os.RemoveAll(d); err != nil {
				t.Fatal(err)
			}
			if err := os.MkdirAll(d, 0o755); err != nil {
				t.Fatal(err)
			}
		}
		if c.foreign != "" {
			if err := os.WriteFile(filepath.Join(stateDir, c.foreign), nil, 0o600); err != nil {
				t.Fatal(err)
			}
		}
		squatted = c.squat
		cfg := &config.Config{Path: filepath.Join(confDir, "config.yaml"), StateDir: stateDir, Hub: "https://mon.example.com", Token: "ovp_dev_x"}
		_, err := installWindowsService(cfg, os.Args[0])
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err = %v, want one mentioning %q", c.name, err, c.want)
		}
		if connected != 0 {
			t.Fatalf("%s: install connected to the service manager before its checks passed", c.name)
		}
	}

	// Once the checks pass, install goes on to the service manager.
	os.Remove(filepath.Join(stateDir, "notes.txt"))
	squatted = ""
	cfg := &config.Config{Path: filepath.Join(confDir, "config.yaml"), StateDir: stateDir, Hub: "https://mon.example.com", Token: "ovp_dev_x"}
	if _, err := installWindowsService(cfg, os.Args[0]); err == nil || !strings.Contains(err.Error(), "fake service manager") || connected != 1 {
		t.Errorf("valid paths: err = %v after %d connections, want the fake service manager's error", err, connected)
	}
}

// recordOwners replaces handOver with a recorder: only an elevated process
// may make Administrators the owner. It returns the calls as "path owner".
func recordOwners(t *testing.T) *[]string {
	t.Helper()
	var calls []string
	orig, origDir := handOver, takeDirOwner
	handOver = func(path string, owner *windows.SID) error {
		calls = append(calls, path+" "+owner.String())
		return nil
	}
	takeDirOwner = func(path string, owner *windows.SID) error {
		calls = append(calls, path+" "+owner.String())
		return nil
	}
	t.Cleanup(func() { handOver, takeDirOwner = orig, origDir })
	return &calls
}

func TestSecureStateDir(t *testing.T) {
	calls := recordOwners(t)
	base := t.TempDir()
	for _, dir := range []string{filepath.Join(base, "new", "agent"), base} { // created, and existing
		if err := secureStateDir(dir); err != nil {
			t.Fatalf("%s: %v", dir, err)
		}
		if !slices.Contains(*calls, dir+" S-1-5-32-544") {
			t.Errorf("%s: owner calls %q, want the directory given to Administrators", dir, *calls)
		}
		aces, protected := dacl(t, dir)
		if !protected {
			t.Errorf("%s: DACL is not protected", dir)
		}
		want := map[string]uint32{"S-1-5-18": fileAllAccess, "S-1-5-32-544": fileAllAccess,
			serviceSID: fileAllAccess, "S-1-3-4": fileAllAccess}
		if !sameACEs(aces, want) {
			t.Errorf("%s: ACEs = %v, want %v", dir, aces, want)
		}
	}
	file := filepath.Join(base, "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := secureStateDir(file); err == nil {
		t.Error("a regular file was accepted as the state directory")
	}
}

// The configuration holds tokens: only SYSTEM, Administrators and the
// installing administrator may read it, the service account only reads it.
// An existing file is replaced, not rewritten in place: a planted hard link
// keeps its old content.
func TestWriteConfig(t *testing.T) {
	recordOwners(t)
	base := t.TempDir()
	stateDir := filepath.Join(base, "state")
	if err := secureStateDir(stateDir); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{filepath.Join(base, "conf"), stateDir} {
		path := filepath.Join(dir, "config.yaml")
		planted := filepath.Join(base, filepath.Base(dir)+"-planted")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(planted, []byte("old"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Link(planted, path); err != nil {
			t.Fatal(err)
		}
		cfg := &config.Config{Path: path, Hub: "https://mon.example.com", EnrollToken: "ovp_enr_secret"}
		if err := writeConfig(cfg); err != nil {
			t.Fatalf("%s: %v", dir, err)
		}
		if b, err := os.ReadFile(path); err != nil || !strings.Contains(string(b), "ovp_enr_secret") {
			t.Errorf("%s: config file = %q, %v", dir, b, err)
		}
		if b, err := os.ReadFile(planted); err != nil || string(b) != "old" {
			t.Errorf("%s: the hard-linked file now holds %q, %v", dir, b, err)
		}
		aces, protected := dacl(t, path)
		if !protected {
			t.Errorf("%s: config DACL is not protected", dir)
		}
		want := map[string]uint32{"S-1-5-18": fileAllAccess, "S-1-5-32-544": fileAllAccess,
			serviceSID: windows.FILE_GENERIC_READ, "S-1-3-4": fileAllAccess}
		if !sameACEs(aces, want) {
			t.Errorf("%s: config ACEs = %v, want %v", dir, aces, want)
		}
	}
}

func mustSID(t *testing.T, s string) *windows.SID {
	t.Helper()
	sid, err := windows.StringToSid(s)
	if err != nil {
		t.Fatal(err)
	}
	return sid
}

// fileAllAccess is FILE_ALL_ACCESS, the mask of the SDDL right FA.
const fileAllAccess = windows.STANDARD_RIGHTS_REQUIRED | windows.SYNCHRONIZE | 0x1ff

// dacl returns the access mask of every allow ACE in the DACL of path by
// trustee SID, and whether the DACL is protected from inheritance.
func dacl(t *testing.T, path string) (map[string]uint32, bool) {
	t.Helper()
	sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		t.Fatal(err)
	}
	ctrl, _, err := sd.Control()
	if err != nil {
		t.Fatal(err)
	}
	acl, _, err := sd.DACL()
	if err != nil || acl == nil {
		t.Fatalf("DACL: %v, %v", acl, err)
	}
	aces := map[string]uint32{}
	for i := uint32(0); i < uint32(acl.AceCount); i++ {
		var ace *windows.ACCESS_ALLOWED_ACE
		if err := windows.GetAce(acl, i, &ace); err != nil {
			t.Fatal(err)
		}
		if ace.Header.AceType != windows.ACCESS_ALLOWED_ACE_TYPE {
			t.Fatalf("%s: ACE %d has type %d", path, i, ace.Header.AceType)
		}
		sid := (*windows.SID)(unsafe.Pointer(&ace.SidStart))
		aces[sid.String()] |= uint32(ace.Mask)
	}
	return aces, ctrl&windows.SE_DACL_PROTECTED != 0
}

func sameACEs(got, want map[string]uint32) bool {
	if len(got) != len(want) {
		return false
	}
	for k, v := range want {
		if got[k] != v {
			return false
		}
	}
	return true
}

// An earlier version ran the service as LocalService, which owns the state
// files it wrote, the token included; the OWNER RIGHTS entry of the DACL
// would give every LocalService service full control of them. install
// makes Administrators the owner of the directory and of everything in it.
func TestSecureStateDirGivesTheStateToAdministrators(t *testing.T) {
	calls := recordOwners(t)
	dir := filepath.Join(t.TempDir(), "state")
	for _, rel := range []string{"state.json", "machine-id", `sub\left.tmp`} {
		p := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := secureStateDir(dir); err != nil {
		t.Fatal(err)
	}
	// Only the directory and its direct children: the agent writes nothing
	// deeper, and a subdirectory that LocalService controlled could be
	// rearranged while it is walked.
	var want []string
	for _, rel := range []string{"", "machine-id", "state.json", "sub"} {
		want = append(want, filepath.Join(dir, rel)+" S-1-5-32-544")
	}
	slices.Sort(*calls)
	if !slices.Equal(*calls, want) {
		t.Errorf("owner calls = %q, want %q", *calls, want)
	}

	// A child that disappears meanwhile (its owner may delete it) is skipped.
	handOver = func(p string, _ *windows.SID) error {
		if filepath.Base(p) == "machine-id" {
			return windows.ERROR_FILE_NOT_FOUND
		}
		return nil
	}
	if err := secureStateDir(dir); err != nil {
		t.Errorf("a vanished child: %v; want it skipped", err)
	}

	// A failure stops install.
	handOver = func(string, *windows.SID) error { return windows.ERROR_INVALID_OWNER }
	if err := secureStateDir(dir); err == nil || !strings.Contains(err.Error(), "over to Administrators") {
		t.Errorf("err = %v, want the failure to set the owner", err)
	}
}

// The state directory gets its DACL before any owner is changed, so that
// LocalService can no longer add, rename or link entries in it while the
// owners change; the owner change runs with the take-ownership, backup
// and restore privileges; and the DACL is applied again afterwards, when
// Administrators own the children and the inherited entries reach them all.
func TestSecureStateDirOrder(t *testing.T) {
	var events []string
	origRestrict, origPriv, origOwner, origDir := restrictStateDir, enableOwnerPrivileges, handOver, takeDirOwner
	t.Cleanup(func() {
		restrictStateDir, enableOwnerPrivileges, handOver, takeDirOwner = origRestrict, origPriv, origOwner, origDir
	})
	restrictStateDir = func(dir string) error {
		events = append(events, "dacl "+filepath.Base(dir))
		return origRestrict(dir)
	}
	enableOwnerPrivileges = func() (func(), error) {
		events = append(events, "privileges on")
		return func() { events = append(events, "privileges off") }, nil
	}
	handOver = func(p string, _ *windows.SID) error {
		events = append(events, "owner "+filepath.Base(p))
		return nil
	}
	// The directory itself keeps the DACL restrictStateDir just set: only
	// its owner changes (an empty, unprotected DACL there would let it
	// inherit from ProgramData, which grants Users read and create access).
	takeDirOwner = func(p string, _ *windows.SID) error {
		events = append(events, "owner-only "+filepath.Base(p))
		return nil
	}
	dir := filepath.Join(t.TempDir(), "state")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "state.json"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := secureStateDir(dir); err != nil {
		t.Fatal(err)
	}
	want := []string{"dacl state", "privileges on", "owner-only state", "owner state.json", "privileges off", "dacl state"}
	if !slices.Equal(events, want) {
		t.Errorf("events = %q, want %q", events, want)
	}

	// Without the first DACL nothing is handed over.
	events = nil
	restrictStateDir = func(string) error { return windows.ERROR_ACCESS_DENIED }
	if err := secureStateDir(dir); err == nil || slices.ContainsFunc(events, func(e string) bool { return strings.HasPrefix(e, "owner") }) {
		t.Errorf("err = %v, events %q; want a failure before any owner change", err, events)
	}
}

// A junction (or symlink) in the state directory is handed over itself, not
// followed: what it points to keeps its owner and is never walked.
func TestGiveToAdministratorsDoesNotFollowLinks(t *testing.T) {
	calls := recordOwners(t)
	base := t.TempDir()
	dir, target := filepath.Join(base, "state"), filepath.Join(base, "elsewhere")
	for _, d := range []string{dir, target} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(target, "secret"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link")
	if out, err := exec.Command("cmd", "/c", "mklink", "/J", link, target).CombinedOutput(); err != nil {
		t.Skipf("mklink /J: %v: %s", err, out)
	}
	if err := giveToAdministrators(dir, false); err != nil {
		t.Fatal(err)
	}
	want := []string{dir + " S-1-5-32-544", link + " S-1-5-32-544"}
	if !slices.Equal(*calls, want) {
		t.Errorf("owner calls = %q, want %q (the junction itself, nothing behind it)", *calls, want)
	}
}

// handOverNoFollow opens the entry itself (no reparse point followed, with
// backup semantics) for READ_CONTROL, WRITE_DAC and WRITE_OWNER, and sets
// the owner and an empty, unprotected DACL in one call: the entry then
// carries only what it inherits, and no ACE its former owner wrote stays.
func TestHandOverCall(t *testing.T) {
	file := filepath.Join(t.TempDir(), "state.json")
	if err := os.WriteFile(file, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	origCreate, origSet := createEntryHandle, setEntrySecurity
	t.Cleanup(func() { createEntryHandle, setEntrySecurity = origCreate, origSet })
	var access, flags, disposition uint32
	createEntryHandle = func(name *uint16, acc, mode uint32, sa *windows.SecurityAttributes, disp, attrs uint32, tmpl windows.Handle) (windows.Handle, error) {
		access, disposition, flags = acc, disp, attrs
		return origCreate(name, acc, mode, sa, disp, attrs, tmpl)
	}
	var info windows.SECURITY_INFORMATION
	var gotOwner, gotGroup *windows.SID
	var gotDACL, gotSACL *windows.ACL
	setEntrySecurity = func(h windows.Handle, ot windows.SE_OBJECT_TYPE, si windows.SECURITY_INFORMATION, owner, group *windows.SID, dacl, sacl *windows.ACL) error {
		if ot != windows.SE_FILE_OBJECT {
			t.Errorf("object type %d, want SE_FILE_OBJECT", ot)
		}
		info, gotOwner, gotGroup, gotDACL, gotSACL = si, owner, group, dacl, sacl
		return nil
	}
	admins, err := windows.StringToSid(administratorsSID)
	if err != nil {
		t.Fatal(err)
	}
	if err := handOverNoFollow(file, admins); err != nil {
		t.Fatal(err)
	}
	if want := uint32(windows.READ_CONTROL | windows.WRITE_DAC | windows.WRITE_OWNER); access != want {
		t.Errorf("access %#x, want %#x", access, want)
	}
	if want := uint32(windows.FILE_FLAG_BACKUP_SEMANTICS | windows.FILE_FLAG_OPEN_REPARSE_POINT); flags != want || disposition != windows.OPEN_EXISTING {
		t.Errorf("flags %#x, disposition %d; want %#x, OPEN_EXISTING", flags, disposition, want)
	}
	if want := windows.SECURITY_INFORMATION(windows.OWNER_SECURITY_INFORMATION | windows.DACL_SECURITY_INFORMATION | windows.UNPROTECTED_DACL_SECURITY_INFORMATION); info != want {
		t.Errorf("security information %#x, want %#x", info, want)
	}
	if gotOwner == nil || !gotOwner.Equals(admins) || gotGroup != nil || gotSACL != nil {
		t.Errorf("owner %v, group %v, SACL %v; want Administrators and neither", gotOwner, gotGroup, gotSACL)
	}
	if gotDACL == nil || gotDACL.AceCount != 0 {
		t.Errorf("DACL %+v, want an empty one (not a NULL DACL)", gotDACL)
	}
}

// handOverNoFollow really sets the owner and drops the entries a former
// owner wrote into the DACL, protected or explicit: what is left is
// inherited. The account running the test may make itself the owner, but
// not SYSTEM, which needs a privilege.
func TestHandOverNoFollow(t *testing.T) {
	file := filepath.Join(t.TempDir(), "state.json")
	if err := os.WriteFile(file, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	// As LocalService could have left it: protected, with explicit entries.
	planted, err := windows.SecurityDescriptorFromString("D:P(A;;FA;;;WD)(A;;FA;;;" + user.User.Sid.String() + ")")
	if err != nil {
		t.Fatal(err)
	}
	pd, _, err := planted.DACL()
	if err != nil {
		t.Fatal(err)
	}
	if err := windows.SetNamedSecurityInfo(file, windows.SE_FILE_OBJECT,
		windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, nil, nil, pd, nil); err != nil {
		t.Fatal(err)
	}
	if err := handOverNoFollow(file, user.User.Sid); err != nil {
		t.Fatalf("own account: %v", err)
	}
	if got, err := ownerOf(file); err != nil || !got.Equals(user.User.Sid) {
		t.Errorf("owner = %v, %v; want %v", got, err, user.User.Sid)
	}
	sd, err := windows.GetNamedSecurityInfo(file, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		t.Fatal(err)
	}
	if ctrl, _, err := sd.Control(); err != nil || ctrl&windows.SE_DACL_PROTECTED != 0 {
		t.Errorf("DACL control %#x, %v; want it no longer protected", ctrl, err)
	}
	acl, _, err := sd.DACL()
	if err != nil || acl == nil || acl.AceCount == 0 {
		t.Fatalf("DACL: %+v, %v; want the entries inherited from the directory", acl, err)
	}
	for i := uint32(0); i < uint32(acl.AceCount); i++ {
		var ace *windows.ACCESS_ALLOWED_ACE
		if err := windows.GetAce(acl, i, &ace); err != nil {
			t.Fatal(err)
		}
		sid := (*windows.SID)(unsafe.Pointer(&ace.SidStart))
		if ace.Header.AceFlags&windows.INHERITED_ACE == 0 || sid.String() == "S-1-1-0" {
			t.Errorf("ACE %d for %s (flags %#x) survived the hand-over; want inherited entries only", i, sid, ace.Header.AceFlags)
		}
	}
	system, err := windows.StringToSid("S-1-5-18")
	if err != nil {
		t.Fatal(err)
	}
	if err := handOverNoFollow(file, system); err == nil {
		t.Error("SYSTEM was accepted as the owner without the restore privilege")
	}
	if err := handOverNoFollow(filepath.Join(t.TempDir(), "missing"), user.User.Sid); err == nil {
		t.Error("a missing file was accepted")
	}
}

// PowerShell ends a single-quoted string at any of ' and U+2018 to U+201B,
// so each of them is doubled inside one.
func TestPSQuote(t *testing.T) {
	for in, want := range map[string]string{
		`C:\Program Files\OmniViewPlus\agent\ovp-agent.exe`: `'C:\Program Files\OmniViewPlus\agent\ovp-agent.exe'`,
		`C:\it's`:         `'C:\it''s'`,
		"a\u2018b\u2019c": "'a\u2018\u2018b\u2019\u2019c'",
		"\u201Ax\u201By":  "'\u201A\u201Ax\u201B\u201By'",
	} {
		if got := psQuote(in); got != want {
			t.Errorf("psQuote(%q) = %q, want %q", in, got, want)
		}
	}
}

// The state directory's owner changes without touching its DACL: the call
// carries only OWNER_SECURITY_INFORMATION, on a handle on the directory
// itself (no reparse point followed).
func TestTakeDirOwnerCall(t *testing.T) {
	dir := t.TempDir()
	origCreate, origSet := createEntryHandle, setEntrySecurity
	t.Cleanup(func() { createEntryHandle, setEntrySecurity = origCreate, origSet })
	var access, flags uint32
	createEntryHandle = func(name *uint16, acc, mode uint32, sa *windows.SecurityAttributes, disp, attrs uint32, tmpl windows.Handle) (windows.Handle, error) {
		access, flags = acc, attrs
		return origCreate(name, acc, mode, sa, disp, attrs, tmpl)
	}
	var info windows.SECURITY_INFORMATION
	var gotOwner *windows.SID
	var gotDACL *windows.ACL
	setEntrySecurity = func(h windows.Handle, ot windows.SE_OBJECT_TYPE, si windows.SECURITY_INFORMATION, owner, group *windows.SID, dacl, sacl *windows.ACL) error {
		info, gotOwner, gotDACL = si, owner, dacl
		return nil
	}
	admins, err := windows.StringToSid(administratorsSID)
	if err != nil {
		t.Fatal(err)
	}
	if err := takeDirOwnerNoFollow(dir, admins); err != nil {
		t.Fatal(err)
	}
	if access != windows.WRITE_OWNER {
		t.Errorf("access %#x, want WRITE_OWNER only", access)
	}
	if want := uint32(windows.FILE_FLAG_BACKUP_SEMANTICS | windows.FILE_FLAG_OPEN_REPARSE_POINT); flags != want {
		t.Errorf("flags %#x, want %#x", flags, want)
	}
	if info != windows.OWNER_SECURITY_INFORMATION || gotDACL != nil {
		t.Errorf("security information %#x, DACL %v; want the owner only and no DACL", info, gotDACL)
	}
	if gotOwner == nil || !gotOwner.Equals(admins) {
		t.Errorf("owner %v, want Administrators", gotOwner)
	}
}
