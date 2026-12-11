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
