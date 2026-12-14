//go:build linux

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tsix2019/omniviewplus/agent/deep"
)

// systemd-analyze, where it exists, accepts the three units. ExecStart must
// name an existing executable, so the test copies point at a stand-in
// (review A7-9).
func TestSystemdUnitsVerify(t *testing.T) {
	analyze, err := exec.LookPath("systemd-analyze")
	if err != nil {
		t.Skip("systemd-analyze is not installed")
	}
	dir := t.TempDir()
	exe := filepath.Join(dir, "ovp-agent")
	if err := os.WriteFile(exe, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	units := map[string]string{
		"ovp-agent.service":         systemdUnitFile(exe, "/etc/ovp-agent/config.yaml", "/var/lib/ovp-agent", deep.Privileges{}, func(string) bool { return false }),
		"ovp-agent-upgrade.path":    helperPathUnit("/var/lib/ovp-agent"),
		"ovp-agent-upgrade.service": strings.ReplaceAll(helperServiceUnit("/var/lib/ovp-agent"), `"`+ownedBinPath+`"`, `"`+exe+`"`),
	}
	var paths []string
	for name, text := range units {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, p)
	}
	out, err := exec.Command(analyze, append([]string{"verify", "--man=no"}, paths...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("systemd-analyze verify: %v\n%s", err, out)
	}
	// verify also loads the host's own units and may warn about them (the
	// ubuntu-latest runner's xfs_scrub units use a removed option); only
	// what it says about other files is ignored.
	var ours []string
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if line == "" || strings.HasPrefix(line, "/") && !strings.HasPrefix(line, dir+"/") {
			continue
		}
		ours = append(ours, line)
	}
	if len(ours) != 0 {
		t.Errorf("systemd-analyze verify printed:\n%s", strings.Join(ours, "\n"))
	}
}
