package main

import "testing"

// With update checks disabled the command must stop before any network use.
func TestRunUpdateDisabled(t *testing.T) {
	t.Setenv("OVP_UPDATE_CHECK", "false")
	if code := runUpdate([]string{"--check"}); code != 1 {
		t.Fatalf("exit %d, want 1", code)
	}
}

func TestRunUpdateRejectsUnknownFlag(t *testing.T) {
	t.Setenv("OVP_UPDATE_CHECK", "false")
	if code := runUpdate([]string{"--frobnicate"}); code != 2 {
		t.Fatalf("exit %d, want 2", code)
	}
}
