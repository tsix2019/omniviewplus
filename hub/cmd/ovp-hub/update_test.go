package main

import (
	"context"
	"io"
	"testing"
)

// With update checks disabled the command must stop before any network use.
func TestRunUpdateDisabled(t *testing.T) {
	t.Setenv("OVP_UPDATE_CHECK", "false")
	t.Setenv("OVP_DATA_DIR", t.TempDir())
	if code := runUpdate(context.Background(), []string{"--check"}, io.Discard, io.Discard); code != 1 {
		t.Fatalf("exit %d, want 1", code)
	}
}

func TestRunUpdateRejectsUnknownFlag(t *testing.T) {
	t.Setenv("OVP_UPDATE_CHECK", "false")
	t.Setenv("OVP_DATA_DIR", t.TempDir())
	if code := runUpdate(context.Background(), []string{"--frobnicate"}, io.Discard, io.Discard); code != 2 {
		t.Fatalf("exit %d, want 2", code)
	}
}
