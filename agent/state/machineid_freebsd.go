//go:build freebsd

package state

import (
	"os"
	"strings"

	"golang.org/x/sys/unix"
)

// machineID reads kern.hostuuid, which rc.d/hostid sets at boot from the
// SMBIOS UUID (or a generated UUID kept in /etc/hostid).
func machineID() string {
	if id, err := unix.Sysctl("kern.hostuuid"); err == nil {
		if id = strings.TrimSpace(id); usableID(id) {
			return id
		}
	}
	if b, err := os.ReadFile("/etc/hostid"); err == nil {
		if id := strings.TrimSpace(string(b)); usableID(id) {
			return id
		}
	}
	return ""
}

// usableID rejects empty and all-zero UUIDs (the unset kern.hostuuid).
func usableID(id string) bool {
	return id != "" && id != "00000000-0000-0000-0000-000000000000"
}
