package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestParseTargetFreeBSD(t *testing.T) {
	goos, arch, err := parseTarget("freebsd_amd64_v1")
	if err != nil || goos != "freebsd" || arch != "amd64" {
		t.Errorf("parseTarget(freebsd_amd64_v1) = %q, %q, %v", goos, arch, err)
	}
}

// The agent-freebsd build's post hook (.goreleaser.yaml) runs "add" with
// GoReleaser's target freebsd_amd64_v1; only that FreeBSD target is released.
func TestAddFreeBSD(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "build", "agents")
	bin := filepath.Join(dir, "ovp-agent")
	if err := os.WriteFile(bin, []byte("binary"), 0o755); err != nil {
		t.Fatal(err)
	}
	var stderr bytes.Buffer
	if code := run([]string{"add", "-path", bin, "-target", "freebsd_amd64_v1", "-version", "0.7.0", "-out", out}, &stderr); code != 0 {
		t.Fatalf("add freebsd: exit %d: %s", code, stderr.String())
	}
	if b, err := os.ReadFile(filepath.Join(out, "ovp-agent_0.7.0_freebsd_amd64")); err != nil || string(b) != "binary" {
		t.Errorf("ovp-agent_0.7.0_freebsd_amd64: %q, %v", b, err)
	}
	if code := run([]string{"add", "-path", bin, "-target", "freebsd_arm64_v8.0", "-version", "0.7.0", "-out", out}, &stderr); code == 0 {
		t.Error("freebsd/arm64 is not released and must be rejected")
	}
}
