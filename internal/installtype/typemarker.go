package installtype

import (
	"os"
	"path/filepath"
)

// TypeMarkerName is the file a platform package (the Synology spk, the QNAP
// QPKG, the Proxmox community container) installs next to the executable
// with the content "package" (decision P3-ac). The service those packages
// start also gets OVP_INSTALL_TYPE=package, but a command an administrator
// runs from a shell does not; the marker tells it too that the package owns
// the binary, so that "update" refuses to replace it.
const TypeMarkerName = ".install-type"

// DetectTypeMarker returns Package when a trusted marker lies next to the
// running binary (see ReadTypeMarker), otherwise Binary.
func DetectTypeMarker() string {
	exe, err := executable()
	if err != nil {
		return Binary
	}
	if ReadTypeMarker(exe) == Package {
		return Package
	}
	return Binary
}

// ReadTypeMarker returns Package when the directory of exe holds a marker
// that says "package" and can be trusted, otherwise "". The marker is read
// like the .managed-by record (ReadMarker): a regular file, no symbolic
// link, no blocking open, at most maxMarkerSize bytes. Only Unix packages
// install it, so elsewhere it is never read.
func ReadTypeMarker(exe string) string {
	dir := filepath.Dir(exe)
	content, marker := readRecord(filepath.Join(dir, TypeMarkerName))
	if marker == nil || FromEnv(content) != Package {
		return ""
	}
	exeInfo, err := os.Stat(exe)
	if err != nil {
		return ""
	}
	dirInfo, err := os.Stat(dir)
	if err != nil || !trustedMarker(dirInfo, exeInfo, marker) {
		return ""
	}
	return Package
}
