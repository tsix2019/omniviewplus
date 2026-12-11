//go:build windows

package state

import (
	"golang.org/x/sys/windows"

	"github.com/tsix2019/omniviewplus/internal/fsperm"
)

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

// restrictOwnDir is RestrictDir for the agent itself (Save): the DACL also
// grants full control to the account the process runs as, see ownDirSDDL.
func restrictOwnDir(dir string) error {
	self := ""
	if user, err := windows.GetCurrentProcessToken().GetTokenUser(); err == nil {
		self = user.User.Sid.String()
	}
	return fsperm.RestrictDir(dir, ownDirSDDL(self))
}

// ownDirSDDL is DirSDDL plus full control for the account self when DirSDDL
// does not name it already. A service installed by an earlier version runs
// as LocalService until it is reinstalled; after an upgrade pushed from the
// hub it must still be able to write its state, so it keeps its own access.
func ownDirSDDL(self string) string {
	switch self {
	case "", "S-1-5-18", ServiceSID(WindowsServiceName):
		return DirSDDL
	}
	return DirSDDL + "(A;OICI;FA;;;" + self + ")"
}

// syncDir is a no-op: directories cannot be fsynced on Windows.
func syncDir(string) {}
