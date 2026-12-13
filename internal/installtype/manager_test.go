package installtype

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func withExecutable(t *testing.T, path string) {
	t.Helper()
	old := executable
	executable = func() (string, error) { return path, nil }
	t.Cleanup(func() { executable = old })
}

// managedPath is a path a package manager of this system installs to.
func managedPath() (exe, manager string) {
	if runtime.GOOS == "windows" {
		return `C:\Users\me\scoop\apps\ovp-agent\1.2.3\ovp-agent.exe`, ManagerScoop
	}
	return "/opt/homebrew/Caskroom/ovp-agent/1.2.3/ovp-agent", ManagerHomebrew
}

// Homebrew is recognised only outside Windows, Scoop and WinGet only on
// Windows.
func TestManagerFromPath(t *testing.T) {
	for _, c := range []struct{ exe, unix, windows string }{
		{"/opt/homebrew/Caskroom/ovp-agent/1.2.3/ovp-agent", ManagerHomebrew, ""},
		{"/usr/local/Caskroom/ovp-agent/1.2.3/ovp-agent", ManagerHomebrew, ""},
		{"/home/linuxbrew/.linuxbrew/Caskroom/ovp-agent/1.2.3/ovp-agent", ManagerHomebrew, ""},
		{"/opt/homebrew/Cellar/ovp-agent/1.2.3/bin/ovp-agent", ManagerHomebrewFormula, ""},
		{`C:\Users\me\Caskroom\ovp-agent\1.2.3\ovp-agent.exe`, "", ""},
		{`C:\Users\me\scoop\apps\ovp-agent\1.2.3\ovp-agent.exe`, "", ManagerScoop},
		{`D:\Scoop\Apps\ovp-agent\current\ovp-agent.exe`, "", ManagerScoop},
		{`C:\ProgramData\scoop\apps\ovp-agent\current\ovp-agent.exe`, "", ManagerScoopGlobal},
		{`C:\Users\me\AppData\Local\Microsoft\WinGet\Packages\tsix2019.OmniViewPlusAgent_Microsoft.Winget.Source_8wekyb3d8bbwe\ovp-agent.exe`, "", ManagerWinGet},
		{`C:\Program Files\WinGet\Packages\tsix2019.OmniViewPlusAgent_Microsoft.Winget.Source_8wekyb3d8bbwe\ovp-agent.exe`, "", ManagerWinGet},
		{`C:\Users\me\AppData\Local\Microsoft\WinGet\Links\ovp-agent.exe`, "", ManagerWinGet},
		{"/home/me/scoop/apps/ovp-agent/current/ovp-agent", "", ManagerScoop}, // Windows accepts "/" too

		{"/opt/ovp-agent/ovp-agent", "", ""},
		{"/usr/local/bin/ovp-agent", "", ""},
		{"/usr/bin/ovp-agent", "", ""},
		{`C:\Program Files\OmniViewPlus\agent\ovp-agent.exe`, "", ""},
		{"/home/me/cellar/ovp-agent", "", ""}, // Homebrew directories are matched case-sensitively
		{"", "", ""},
	} {
		want := c.unix
		if runtime.GOOS == "windows" {
			want = c.windows
		}
		if got := ManagerFromPath(c.exe); got != want {
			t.Errorf("ManagerFromPath(%q) = %q, want %q", c.exe, got, want)
		}
	}
}

func TestMarkerRoundTrip(t *testing.T) {
	exe := filepath.Join(t.TempDir(), "ovp-agent")
	if got := ReadMarker(exe); got != "" {
		t.Errorf("no marker yet, ReadMarker = %q", got)
	}
	if err := WriteMarker(exe, ManagerScoop); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(exe + MarkerSuffix)
	if err != nil || string(b) != "scoop\n" {
		t.Fatalf("marker file = %q, %v", b, err)
	}
	if got := ReadMarker(exe); got != ManagerScoop {
		t.Errorf("ReadMarker = %q, want scoop", got)
	}
	// Writing again replaces the record.
	if err := WriteMarker(exe, ManagerWinGet); err != nil {
		t.Fatal(err)
	}
	if got := ReadMarker(exe); got != ManagerWinGet {
		t.Errorf("ReadMarker = %q after rewriting, want winget", got)
	}
	// An empty manager removes the record; doing it twice is not an error.
	for range 2 {
		if err := WriteMarker(exe, ""); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := os.Stat(exe + MarkerSuffix); !os.IsNotExist(err) {
		t.Errorf("marker file should be gone: %v", err)
	}
	// No temporary file is left behind.
	if entries, _ := os.ReadDir(filepath.Dir(exe)); len(entries) != 0 {
		t.Errorf("directory not empty: %v", entries)
	}
}

func TestMarkerRejectsUnknownManagers(t *testing.T) {
	exe := filepath.Join(t.TempDir(), "ovp-agent")
	if err := WriteMarker(exe, "apt"); err == nil {
		t.Error("WriteMarker must reject a manager it does not know")
	}
	if err := os.WriteFile(exe+MarkerSuffix, []byte("apt\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := ReadMarker(exe); got != "" {
		t.Errorf("ReadMarker = %q for an unknown manager, want empty", got)
	}
}

// Only a small regular file counts (p3-04 preflight C2): a directory or an
// oversized file is no record.
func TestReadMarkerNeedsASmallRegularFile(t *testing.T) {
	exe := filepath.Join(t.TempDir(), "ovp-agent")
	if err := os.Mkdir(exe+MarkerSuffix, 0o755); err != nil {
		t.Fatal(err)
	}
	if got := ReadMarker(exe); got != "" {
		t.Errorf("ReadMarker = %q for a directory, want empty", got)
	}
	if err := os.Remove(exe + MarkerSuffix); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(exe+MarkerSuffix, []byte("scoop"+strings.Repeat(" ", maxMarkerSize)+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := ReadMarker(exe); got != ManagerScoop {
		t.Errorf("ReadMarker = %q, want scoop from the first %d bytes", got, maxMarkerSize)
	}
	if err := os.WriteFile(exe+MarkerSuffix, []byte(strings.Repeat(" ", maxMarkerSize)+"scoop\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := ReadMarker(exe); got != "" {
		t.Errorf("ReadMarker = %q, want empty: only the first %d bytes are read", got, maxMarkerSize)
	}
}

// symlinkOrSkip creates a symbolic link, skipping the test where the account
// may not (Windows without Developer Mode).
func symlinkOrSkip(t *testing.T, target, link string) {
	t.Helper()
	if err := os.Symlink(target, link); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("cannot create a symbolic link: %v", err)
		}
		t.Fatal(err)
	}
}

// A symbolic link in place of the marker is no record, and writing the marker
// replaces the link instead of writing through it (p3-04 preflight C1, C2).
func TestMarkerSymlinksAreNotFollowed(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "ovp-agent")
	victim := filepath.Join(dir, "victim")
	if err := os.WriteFile(victim, []byte("scoop\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	symlinkOrSkip(t, victim, exe+MarkerSuffix)
	if got := ReadMarker(exe); got != "" {
		t.Errorf("ReadMarker = %q through a symbolic link, want empty", got)
	}
	if err := WriteMarker(exe, ManagerWinGet); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(victim); string(b) != "scoop\n" {
		t.Errorf("WriteMarker wrote through the link: victim = %q", b)
	}
	if fi, err := os.Lstat(exe + MarkerSuffix); err != nil || !fi.Mode().IsRegular() {
		t.Fatalf("marker should now be a regular file: %v, %v", fi, err)
	}
	if got := ReadMarker(exe); got != ManagerWinGet {
		t.Errorf("ReadMarker = %q, want winget", got)
	}
	// Removing the record removes a link, never its target.
	if err := os.Remove(exe + MarkerSuffix); err != nil {
		t.Fatal(err)
	}
	symlinkOrSkip(t, victim, exe+MarkerSuffix)
	if err := WriteMarker(exe, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(victim); err != nil {
		t.Errorf("removing the marker removed the link's target: %v", err)
	}
}

// Only Windows keeps a package-manager marker (P3-k): there it wins over the
// path, elsewhere it is ignored and only the path counts.
func TestManagerOfReadsTheMarkerOnlyOnWindows(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "Caskroom", "ovp-agent", "1.2.3")
	want := ManagerHomebrew
	if runtime.GOOS == "windows" {
		dir = filepath.Join(t.TempDir(), "scoop", "apps", "ovp-agent", "1.2.3")
		want = ManagerScoop
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(dir, "ovp-agent")
	if got := ManagerOf(exe); got != want {
		t.Errorf("ManagerOf = %q, want %s (the path)", got, want)
	}
	if err := WriteMarker(exe, ManagerWinGet); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS == "windows" {
		want = ManagerWinGet
	}
	if got := ManagerOf(exe); got != want {
		t.Errorf("ManagerOf = %q, want %s", got, want)
	}
}

func TestDetectFallsBackToThePackageManager(t *testing.T) {
	t.Setenv("OVP_INSTALL_TYPE", "")

	exe, manager := managedPath()
	withExecutable(t, exe)
	if got := Detect(); got != Package {
		t.Errorf("Detect() = %q for %s, want package", got, exe)
	}
	if got := DetectManager(); got != manager {
		t.Errorf("DetectManager() = %q, want %s", got, manager)
	}

	plain := filepath.Join(t.TempDir(), "ovp-agent")
	withExecutable(t, plain)
	if got := Detect(); got != Binary {
		t.Errorf("Detect() = %q for a plain path, want binary", got)
	}
	if got := DetectManager(); got != "" {
		t.Errorf("DetectManager() = %q, want empty", got)
	}

	// On Windows the copy that "ovp-agent install" makes for the service
	// carries a marker.
	if err := WriteMarker(plain, ManagerScoop); err != nil {
		t.Fatal(err)
	}
	want := Binary
	if runtime.GOOS == "windows" {
		want = Package
	}
	if got := Detect(); got != want {
		t.Errorf("Detect() = %q with a marker next to the executable, want %s", got, want)
	}
}

func TestEnvironmentWinsOverThePackageManager(t *testing.T) {
	exe, _ := managedPath()
	withExecutable(t, exe)
	t.Setenv("OVP_INSTALL_TYPE", "docker")
	if got := Detect(); got != Docker {
		t.Errorf("Detect() = %q, want docker", got)
	}
}

func TestUpgradeCommand(t *testing.T) {
	for _, c := range []struct{ manager, binary, unix, windows string }{
		{ManagerHomebrew, "ovp-agent", "brew upgrade --cask ovp-agent", ""},
		{ManagerHomebrewFormula, "ovp-agent", "", ""}, // not published by this project
		{ManagerScoop, "ovp-agent", "", "scoop update ovp-agent"},
		{ManagerScoopGlobal, "ovp-agent", "", "scoop update -g ovp-agent"},
		{ManagerWinGet, "ovp-agent", "", "winget upgrade --id tsix2019.OmniViewPlusAgent"},
		{ManagerWinGet, "ovp-hub", "", ""}, // the hub is not published to WinGet
		{"", "ovp-agent", "", ""},
		{"apt", "ovp-agent", "", ""},
	} {
		want := c.unix
		if runtime.GOOS == "windows" {
			want = c.windows
		}
		if got := UpgradeCommand(c.manager, c.binary); got != want {
			t.Errorf("UpgradeCommand(%q, %q) = %q, want %q", c.manager, c.binary, got, want)
		}
	}
}
