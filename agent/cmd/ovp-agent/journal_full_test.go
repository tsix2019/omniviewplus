//go:build linux && !ovp_lite

package main

import (
	"strings"
	"testing"

	"github.com/tsix2019/omniviewplus/agent/execx/execxtest"
	"github.com/tsix2019/omniviewplus/agent/journal"
)

// The journal's remedy follows the install type like the docker and disk
// grants (review p5-01 T4 Minor 2), and the whole refusal of a log stream
// ("system logs are unavailable: " + ErrNoAccess + ": " + hint) fits the
// 200-byte error of a log chunk.
func TestJournalGrantHint(t *testing.T) {
	useManager(t, "")
	cases := []struct {
		name, env string
		systemd   bool
		want      string
	}{
		{"script install, systemd", "", true, "for the service, re-run the install script with --enable-journal"},
		{"other service manager", "", false, ""},
		{"package", "package", true, "the package decides"},
		{"container", "docker", true, "container's settings decide"},
	}
	for _, tc := range cases {
		fakeSystemd(t, tc.systemd)
		t.Setenv("OVP_INSTALL_TYPE", tc.env)
		got := journalHint()
		if tc.want == "" && got != "" || !strings.Contains(got, tc.want) {
			t.Errorf("%s: hint = %q, want %q", tc.name, got, tc.want)
		}
		if tc.env != "" && strings.Contains(got, "--enable") {
			t.Errorf("%s: hint %q names an install script option", tc.name, got)
		}
		// The reader the agent builds asks for the same hint.
		r := journalBackend().(*journal.Reader)
		r.Runner, r.CanRead = &execxtest.FakeStreamer{}, func() bool { return false }
		msg := "system logs are unavailable: " + r.Status()
		if len(msg) > 200 || !strings.HasSuffix(msg, journal.ErrNoAccess.Error()+map[bool]string{true: ": " + got}[got != ""]) {
			t.Errorf("%s: refusal %q (%d bytes) must end with the hint and fit 200 bytes", tc.name, msg, len(msg))
		}
	}
}
