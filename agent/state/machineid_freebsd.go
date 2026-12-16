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
		id = strings.TrimSpace(id)
		if id != "" && id != "00000000-0000-0000-0000-000000000000" {
			return id
		}
	}
	b, err := os.ReadFile("/etc/hostid")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}
