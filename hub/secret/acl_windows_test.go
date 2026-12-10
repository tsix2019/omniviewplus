//go:build windows

package secret

import (
	"path/filepath"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

func TestMasterKeyACLExcludesBroadGroups(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	if _, err := Open(dir, ""); err != nil {
		t.Fatal(err)
	}
	forbidden := map[string]string{"S-1-1-0": "Everyone", "S-1-5-11": "Authenticated Users", "S-1-5-32-545": "Users"}
	for _, p := range []string{dir, filepath.Join(dir, "master.key")} {
		sd, err := windows.GetNamedSecurityInfo(p, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
		if err != nil {
			t.Fatal(err)
		}
		dacl, _, err := sd.DACL()
		if err != nil || dacl == nil {
			t.Fatalf("%s: DACL = %v, %v", p, dacl, err)
		}
		if dacl.AceCount == 0 {
			t.Fatalf("%s: empty DACL", p)
		}
		for i := uint32(0); i < uint32(dacl.AceCount); i++ {
			var ace *windows.ACCESS_ALLOWED_ACE
			if err := windows.GetAce(dacl, i, &ace); err != nil {
				t.Fatal(err)
			}
			sid := (*windows.SID)(unsafe.Pointer(&ace.SidStart)).String()
			if n, bad := forbidden[sid]; bad {
				t.Errorf("%s has an ACE for %s", p, n)
			}
		}
	}
}
