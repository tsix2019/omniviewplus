package state

import (
	"strings"
	"testing"
)

// Windows derives the SID of NT SERVICE\<name> from the name alone; the
// TrustedInstaller service's SID is well known.
func TestServiceSID(t *testing.T) {
	const trustedInstaller = "S-1-5-80-956008885-3418522649-1831038044-1853292631-2271478464"
	for _, name := range []string{"TrustedInstaller", "trustedinstaller", "TRUSTEDINSTALLER"} {
		if got := ServiceSID(name); got != trustedInstaller {
			t.Errorf("ServiceSID(%q) = %s, want %s", name, got, trustedInstaller)
		}
	}
	sid := ServiceSID(WindowsServiceName)
	if parts := strings.Split(sid, "-"); !strings.HasPrefix(sid, "S-1-5-80-") || len(parts) != 9 {
		t.Errorf("ServiceSID(%q) = %s, want S-1-5-80- and five sub-authorities", WindowsServiceName, sid)
	}
	if sid == ServiceSID("OmniViewPlusAgent2") {
		t.Error("different names give the same SID")
	}
}
