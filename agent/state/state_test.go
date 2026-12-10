package state

import (
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"testing"
)

func TestLoadMissingFile(t *testing.T) {
	s, err := Load(t.TempDir())
	if err != nil || s == nil || *s != (State{}) {
		t.Errorf("Load on an empty dir = %+v, %v; want an empty state and no error", s, err)
	}
}

func TestSaveLoadRoundTrip(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "nested", "state")
	in := &State{DeviceID: 12, Token: "ovp_dev_abc", Hub: "https://mon.example.com"}
	if err := Save(dir, in); err != nil {
		t.Fatal(err)
	}
	out, err := Load(dir)
	if err != nil || *out != *in {
		t.Fatalf("round trip: %+v, %v", out, err)
	}
	if runtime.GOOS != "windows" {
		fi, err := os.Stat(filepath.Join(dir, "state.json"))
		if err != nil || fi.Mode().Perm() != 0o600 {
			t.Errorf("state.json mode = %v, %v; want 0600", fi.Mode().Perm(), err)
		}
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 {
		t.Errorf("state dir has %d entries, want only state.json (no temp files left behind)", len(entries))
	}
}

func TestLoadCorruptFile(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "state.json"), []byte("{not json"), 0o600)
	if _, err := Load(dir); err == nil {
		t.Error("a corrupt state file must be reported")
	}
}

func TestTokenFor(t *testing.T) {
	s := &State{Token: "ovp_dev_abc", Hub: "https://mon.example.com"}
	if s.TokenFor("https://mon.example.com") != "ovp_dev_abc" || s.TokenFor("https://mon.example.com/") != "ovp_dev_abc" {
		t.Error("the token must be returned for the recorded hub (trailing slash ignored)")
	}
	if s.TokenFor("https://other.example.com") != "" {
		t.Error("the token must be ignored for a different hub")
	}
	if (&State{}).TokenFor("") != "" {
		t.Error("an empty state has no token")
	}
}

func TestFingerprint(t *testing.T) {
	hex64 := regexp.MustCompile(`^[0-9a-f]{64}$`)
	dir := t.TempDir()
	id := func() string { return "machine-a" }
	mac := func() string { return "aa:bb:cc:dd:ee:ff" }

	fp1, err := fingerprint(dir, id, mac)
	if err != nil || !hex64.MatchString(fp1) {
		t.Fatalf("fingerprint = %q, %v", fp1, err)
	}
	if fp2, _ := fingerprint(dir, id, mac); fp2 != fp1 {
		t.Error("the fingerprint must be stable")
	}
	if fp3, _ := fingerprint(dir, id, func() string { return "aa:bb:cc:dd:ee:00" }); fp3 == fp1 {
		t.Error("a different MAC must change the fingerprint")
	}
	if fp4, _ := fingerprint(dir, func() string { return "machine-b" }, mac); fp4 == fp1 {
		t.Error("a different machine id must change the fingerprint")
	}
	if _, err := os.Stat(filepath.Join(dir, "machine-id")); err == nil {
		t.Error("no fallback id may be written when the OS provides one")
	}
}

func TestFingerprintFallbackIDIsPersisted(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "state")
	none := func() string { return "" }
	mac := func() string { return "aa:bb:cc:dd:ee:ff" }
	fp1, err := fingerprint(dir, none, mac)
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(dir, "machine-id"))
	if err != nil || len(b) != 32 {
		t.Fatalf("fallback machine-id = %q, %v; want 32 hex characters", b, err)
	}
	if fp2, _ := fingerprint(dir, none, mac); fp2 != fp1 {
		t.Error("the fallback id must be reused, not regenerated")
	}
}

func TestParseIOPlatformUUID(t *testing.T) {
	out := `+-o J314sAP  <class IOPlatformExpertDevice>
    {
      "IOPlatformUUID" = "01234567-89AB-CDEF-0123-456789ABCDEF"
      "model" = <"MacBookPro18,3">
    }`
	if got := parseIOPlatformUUID(out); got != "01234567-89AB-CDEF-0123-456789ABCDEF" {
		t.Errorf("parseIOPlatformUUID = %q", got)
	}
	if parseIOPlatformUUID("nothing here") != "" {
		t.Error("missing key must yield an empty string")
	}
}

func TestFingerprintOnThisMachine(t *testing.T) {
	fp, err := Fingerprint(t.TempDir())
	if err != nil || len(fp) != 64 {
		t.Errorf("Fingerprint = %q, %v", fp, err)
	}
}

func TestSaveTightensExistingFileMode(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX file modes are not enforced on Windows")
	}
	dir := t.TempDir()
	p := filepath.Join(dir, "state.json")
	if err := os.WriteFile(p, []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Save(dir, &State{Token: "ovp_dev_abc", Hub: "https://mon.example.com"}); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(p)
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("state.json mode after Save = %v, %v; want 0600", fi.Mode().Perm(), err)
	}
}
