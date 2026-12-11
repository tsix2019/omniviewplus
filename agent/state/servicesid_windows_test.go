//go:build windows

package state

import (
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

// The derivation matches what Windows itself reports for an existing
// service account.
func TestServiceSIDMatchesWindows(t *testing.T) {
	sid, _, _, err := windows.LookupSID("", `NT SERVICE\TrustedInstaller`)
	if err != nil {
		t.Skip(err)
	}
	if got := ServiceSID("TrustedInstaller"); got != sid.String() {
		t.Errorf("ServiceSID = %s, Windows says %s", got, sid)
	}
}

// The agent keeps the account it runs as in the DACL it reapplies on every
// save: a service installed by an earlier version still runs as LocalService
// until it is reinstalled, and must not lock itself out after an upgrade.
// The virtual account and SYSTEM are named already.
func TestOwnDirSDDL(t *testing.T) {
	for _, self := range []string{"", "S-1-5-18", ServiceSID(WindowsServiceName)} {
		if got := ownDirSDDL(self); got != DirSDDL {
			t.Errorf("ownDirSDDL(%q) = %s, want DirSDDL", self, got)
		}
	}
	got := ownDirSDDL("S-1-5-19")
	if !strings.HasPrefix(got, DirSDDL) || !strings.HasSuffix(got, "(A;OICI;FA;;;S-1-5-19)") {
		t.Errorf("ownDirSDDL(LocalService) = %s", got)
	}
	if _, err := windows.SecurityDescriptorFromString(got); err != nil {
		t.Errorf("ownDirSDDL(LocalService) does not parse: %v", err)
	}
}

// The state directory's DACL names the agent's virtual service account,
// not the shared LocalService account.
func TestDirSDDLNamesTheServiceAccount(t *testing.T) {
	sd, err := windows.SecurityDescriptorFromString(DirSDDL)
	if err != nil {
		t.Fatal(err)
	}
	s := sd.String()
	if !strings.Contains(s, ServiceSID(WindowsServiceName)) || strings.Contains(s, ";LS)") || strings.Contains(s, "S-1-5-19") {
		t.Errorf("DirSDDL = %s", s)
	}
}
