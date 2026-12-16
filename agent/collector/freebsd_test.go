package collector

import "testing"

func TestFreeBSDPseudoFilesystems(t *testing.T) {
	for _, fs := range []string{"devfs", "fdescfs", "procfs", "linprocfs", "linsysfs", "nullfs", "mqueuefs", "tmpfs"} {
		if realFS(fs) {
			t.Errorf("realFS(%q) = true", fs)
		}
	}
	for _, fs := range []string{"ufs", "zfs", "msdosfs", "ext2fs"} {
		if !realFS(fs) {
			t.Errorf("realFS(%q) = false", fs)
		}
	}
}
