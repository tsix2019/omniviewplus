//go:build windows

package state

import "github.com/tsix2019/omniviewplus/internal/fsperm"

// DirSDDL grants full control, with object and container inheritance, only
// to SYSTEM, Administrators, the agent's virtual service account
// NT SERVICE\OmniViewPlusAgent and the owner. The DACL is protected, so
// nothing is inherited from the parent (e.g. the Users read ACE of
// %ProgramData%). The service account needs full control because Save
// reapplies the DACL, which takes WRITE_DAC.
var DirSDDL = "D:P(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)(A;OICI;FA;;;" + ServiceSID(WindowsServiceName) + ")(A;OICI;FA;;;OW)"

// RestrictDir applies the protected DACL of DirSDDL to dir. Files created in
// dir afterwards (and existing children) inherit it; rename keeps a file's
// DACL. The installer uses it too.
func RestrictDir(dir string) error { return fsperm.RestrictDir(dir, DirSDDL) }

// syncDir is a no-op: directories cannot be fsynced on Windows.
func syncDir(string) {}
