//go:build windows

package probe

import (
	"syscall"
	"testing"
)

func TestEchoFailure(t *testing.T) {
	tests := []struct {
		name    string
		n       uintptr
		callErr error
		status  uint32
		want    string // "" means no cause
	}{
		{"timeout via GetLastError", 0, syscall.Errno(11010), 0, ""},
		{"timeout in the reply", 1, nil, 11010, ""},
		{"no error code", 0, syscall.Errno(0), 0, ""},
		{"host unreachable in the reply", 1, nil, 11003, "destination host unreachable"},
		{"network unreachable via GetLastError", 0, syscall.Errno(11002), 0, "destination network unreachable"},
		{"TTL expired", 1, nil, 11013, "TTL expired in transit"},
		{"unknown IP status", 1, nil, 11042, "IP status 11042"},
		{"Windows error", 0, syscall.Errno(87), 0, syscall.Errno(87).Error()},
	}
	for _, tt := range tests {
		got := echoFailure(tt.n, tt.callErr, tt.status)
		if (got == nil) != (tt.want == "") || (got != nil && got.Error() != tt.want) {
			t.Errorf("%s: echoFailure() = %v, want %q", tt.name, got, tt.want)
		}
	}
}
