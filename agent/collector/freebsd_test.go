package collector

import "testing"

func TestFreeBSDWholeDisk(t *testing.T) {
	for _, n := range []string{"ada0", "ada12", "da1", "nvd0", "nda0", "vtbd0", "xbd0", "mmcsd0", "mfid0"} {
		if !freebsdWholeDisk(n) {
			t.Errorf("freebsdWholeDisk(%q) = false", n)
		}
	}
	for _, n := range []string{"cd0", "pass0", "pass3", "md0", "ada0p1", "da0s1", "nvd0p2", ""} {
		if freebsdWholeDisk(n) {
			t.Errorf("freebsdWholeDisk(%q) = true", n)
		}
	}
}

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
