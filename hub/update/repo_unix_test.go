//go:build unix

package update

import (
	"os"
	"testing"
)

// makeUnreadable removes all permissions from path. root ignores file
// permissions, so the test is skipped there.
func makeUnreadable(t *testing.T, path string) {
	t.Helper()
	if os.Geteuid() == 0 {
		t.Skip("running as root: permissions do not stop reads")
	}
	if err := os.Chmod(path, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(path, 0o644) })
}
