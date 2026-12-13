//go:build unix

package installtype

import (
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// A FIFO planted next to the executable must not block ReadMarker (p3-04
// preflight C2): it is not a regular file, so it is never opened.
func TestReadMarkerDoesNotHangOnAFIFO(t *testing.T) {
	exe := filepath.Join(t.TempDir(), "ovp-agent")
	if err := syscall.Mkfifo(exe+MarkerSuffix, 0o644); err != nil {
		t.Fatal(err)
	}
	done := make(chan string, 1)
	go func() { done <- ReadMarker(exe) }()
	select {
	case got := <-done:
		if got != "" {
			t.Errorf("ReadMarker = %q for a FIFO, want empty", got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("ReadMarker blocked on a FIFO")
	}
}
