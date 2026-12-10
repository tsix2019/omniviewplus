//go:build windows

package store

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/tsix2019/omniviewplus/internal/clock"
	"github.com/tsix2019/omniviewplus/internal/fsperm"
)

// The data directory may already exist (created by an installer or with
// OVP_MASTER_KEY set, so hub/secret never touched it): Open must still
// replace its DACL with the protected one.
func TestOpenProtectsExistingDataDir(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	// Pre-create dir with a DACL that lets the Users group read everything.
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := fsperm.RestrictDir(dir, "D:P(A;OICI;FA;;;OW)(A;OICI;FA;;;SY)(A;OICI;GR;;;BU)"); err != nil {
		t.Fatal(err)
	}

	path := filepath.Join(dir, "ovp.db")
	st, err := Open(context.Background(), path, clock.NewFake(time.UnixMilli(t0)))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	mustExec(t, st, `INSERT INTO settings(key, value) VALUES('k', 'v')`) // -wal and -shm exist now

	sd, err := windows.GetNamedSecurityInfo(dir, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		t.Fatal(err)
	}
	control, _, err := sd.Control()
	if err != nil {
		t.Fatal(err)
	}
	if control&windows.SE_DACL_PROTECTED == 0 {
		t.Errorf("%s: DACL is not protected", dir)
	}
	forbidden := map[string]string{"S-1-1-0": "Everyone", "S-1-5-11": "Authenticated Users", "S-1-5-32-545": "Users"}
	for _, p := range []string{dir, path, path + "-wal", path + "-shm"} {
		sd, err := windows.GetNamedSecurityInfo(p, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
		if err != nil {
			t.Fatal(err)
		}
		dacl, _, err := sd.DACL()
		if err != nil || dacl == nil {
			t.Fatalf("%s: DACL = %v, %v", p, dacl, err)
		}
		if dacl.AceCount == 0 {
			t.Fatalf("%s: empty DACL", p)
		}
		for i := uint32(0); i < uint32(dacl.AceCount); i++ {
			var ace *windows.ACCESS_ALLOWED_ACE
			if err := windows.GetAce(dacl, i, &ace); err != nil {
				t.Fatal(err)
			}
			sid := (*windows.SID)(unsafe.Pointer(&ace.SidStart)).String()
			if n, bad := forbidden[sid]; bad {
				t.Errorf("%s has an ACE for %s", p, n)
			}
		}
	}
}
