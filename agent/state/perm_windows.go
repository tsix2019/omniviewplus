//go:build windows

package state

import "golang.org/x/sys/windows"

// DirSDDL grants full control, with object and container inheritance, only
// to SYSTEM, Administrators, LocalService (the agent service account) and the
// owner. The DACL is protected, so nothing is inherited from the parent
// (e.g. the Users read ACE of %ProgramData%). LocalService needs full control
// because Save reapplies the DACL, which takes WRITE_DAC.
const DirSDDL = "D:P(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)(A;OICI;FA;;;LS)(A;OICI;FA;;;OW)"

// RestrictDir applies the protected DACL of DirSDDL to dir. Files created in
// dir afterwards (and existing children) inherit it; rename keeps a file's
// DACL. The installer uses it too.
func RestrictDir(dir string) error {
	sd, err := windows.SecurityDescriptorFromString(DirSDDL)
	if err != nil {
		return err
	}
	dacl, _, err := sd.DACL()
	if err != nil {
		return err
	}
	return windows.SetNamedSecurityInfo(dir, windows.SE_FILE_OBJECT,
		windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION,
		nil, nil, dacl, nil)
}

// syncDir is a no-op: directories cannot be fsynced on Windows.
func syncDir(string) {}
