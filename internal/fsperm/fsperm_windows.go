//go:build windows

// Package fsperm restricts directory access on Windows, where POSIX modes
// have no effect.
package fsperm

import "golang.org/x/sys/windows"

// RestrictDir applies the protected DACL described by sddl to path. Children
// created afterwards (and existing ones) inherit it; the DACL is protected, so
// nothing is inherited from the parent.
func RestrictDir(path, sddl string) error {
	sd, err := windows.SecurityDescriptorFromString(sddl)
	if err != nil {
		return err
	}
	dacl, _, err := sd.DACL()
	if err != nil {
		return err
	}
	return windows.SetNamedSecurityInfo(path, windows.SE_FILE_OBJECT,
		windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION,
		nil, nil, dacl, nil)
}
