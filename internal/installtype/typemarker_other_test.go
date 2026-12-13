//go:build !unix

package installtype

import (
	"os"
	"path/filepath"
	"testing"
)

// The install-type marker exists only for the Unix platform packages
// (P3-ac); elsewhere it is ignored.
func TestReadTypeMarkerIsUnixOnly(t *testing.T) {
	exe := filepath.Join(t.TempDir(), "ovp-agent.exe")
	if err := os.WriteFile(filepath.Join(filepath.Dir(exe), TypeMarkerName), []byte("package\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := ReadTypeMarker(exe); got != "" {
		t.Errorf("ReadTypeMarker = %q, want empty outside Unix", got)
	}
	t.Setenv("OVP_INSTALL_TYPE", "")
	withExecutable(t, exe)
	if got := DetectTypeMarker(); got != Binary {
		t.Errorf("DetectTypeMarker() = %q, want binary outside Unix", got)
	}
}
