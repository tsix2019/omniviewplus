//go:build windows

package state

import (
	"path/filepath"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

// aclSIDs returns the trustee SID strings of every ACE in the DACL of path and
// whether the DACL is protected (does not inherit from the parent).
func aclSIDs(t *testing.T, path string) (sids []string, protected bool) {
	t.Helper()
	sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		t.Fatal(err)
	}
	ctrl, _, err := sd.Control()
	if err != nil {
		t.Fatal(err)
	}
	dacl, _, err := sd.DACL()
	if err != nil {
		t.Fatal(err)
	}
	if dacl == nil {
		t.Fatal("nil DACL (everyone has access)")
	}
	for i := uint32(0); i < uint32(dacl.AceCount); i++ {
		var ace *windows.ACCESS_ALLOWED_ACE
		if err := windows.GetAce(dacl, i, &ace); err != nil {
			t.Fatal(err)
		}
		sid := (*windows.SID)(unsafe.Pointer(&ace.SidStart))
		sids = append(sids, sid.String())
	}
	return sids, ctrl&windows.SE_DACL_PROTECTED != 0
}

func TestSaveRestrictsACL(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "agent")
	if err := Save(dir, &State{DeviceID: 1, Token: "secret", Hub: "https://hub"}); err != nil {
		t.Fatal(err)
	}
	// A second Save replaces the file through rename; the ACL must survive.
	if err := Save(dir, &State{DeviceID: 1, Token: "secret2", Hub: "https://hub"}); err != nil {
		t.Fatal(err)
	}

	dirSIDs, dirProtected := aclSIDs(t, dir)
	if !dirProtected {
		t.Error("state directory DACL is not protected")
	}
	allowed := map[string]bool{
		"S-1-5-18":                     true, // SYSTEM
		"S-1-5-32-544":                 true, // BUILTIN\Administrators
		ServiceSID(WindowsServiceName): true, // NT SERVICE\OmniViewPlusAgent
		"S-1-3-4":                      true, // OWNER RIGHTS
	}
	// Save also names the account running it (see ownDirSDDL).
	if user, err := windows.GetCurrentProcessToken().GetTokenUser(); err == nil {
		allowed[user.User.Sid.String()] = true
	}
	forbidden := map[string]string{"S-1-1-0": "Everyone", "S-1-5-11": "Authenticated Users", "S-1-5-32-545": "Users"}
	check := func(what string, sids []string) {
		for _, s := range sids {
			if n, bad := forbidden[s]; bad {
				t.Errorf("%s has an ACE for %s", what, n)
			}
			if !allowed[s] {
				t.Errorf("%s has unexpected ACE for %s", what, s)
			}
		}
	}
	check("directory", dirSIDs)
	fileSIDs, _ := aclSIDs(t, filepath.Join(dir, fileName))
	if len(fileSIDs) == 0 {
		t.Error("state file has an empty DACL")
	}
	check("state file", fileSIDs)
}
