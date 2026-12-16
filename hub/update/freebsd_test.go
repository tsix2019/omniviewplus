package update

import (
	"context"
	"testing"

	"github.com/tsix2019/omniviewplus/internal/ghrelease/ghtest"
)

func TestFreeBSDAgentFileName(t *testing.T) {
	name := AgentFileName("0.5.0", "freebsd", "amd64")
	if name != "ovp-agent_0.5.0_freebsd_amd64" {
		t.Fatalf("AgentFileName = %q", name)
	}
	v, goos, arch, ok := ParseAgentFileName(name)
	if !ok || v != "0.5.0" || goos != "freebsd" || arch != "amd64" {
		t.Errorf("ParseAgentFileName(%q) = %q %q %q %v", name, v, goos, arch, ok)
	}
	if _, _, _, ok := ParseAgentFileName("ovp-agent_0.5.0_freebsd_amd64.exe"); ok {
		t.Error(".exe accepted outside windows")
	}
	if _, _, _, ok := ParseAgentFileName("ovp-agent_0.5.0_netbsd_amd64"); ok {
		t.Error("an unsupported OS was accepted")
	}
	if _, _, _, ok := ParseAgentFileName("ovp-agent_0.5.0_freebsd_arm64"); ok {
		t.Error("freebsd/arm64 is not released but was accepted")
	}
}

// A FreeBSD device is upgraded like any other: the hub fetches the release's
// freebsd_amd64 archive on demand and sends the agent the /dl/ file of that
// platform. FreeBSD has no root upgrade helper (rc.d): the agent replaces its
// own binary in the directory its service user owns.
func TestUpgradeFreeBSDDevice(t *testing.T) {
	e := newUpgradeEnv(t, true, "")
	e.dev.OS, e.dev.Arch = "freebsd", "amd64"
	e.gh.PublishListed("0.3.0",
		map[string][]byte{
			"ovp-agent_0.3.0_freebsd_amd64.tar.gz": ghtest.TarGz(map[string][]byte{"ovp-agent": []byte("agent-0.3.0-freebsd")}),
		},
		map[string][]byte{"ovp-agent_0.3.0_freebsd_amd64": []byte("agent-0.3.0-freebsd")},
	)
	out, err := e.svc.Upgrade(context.Background(), 7, "0.3.0")
	if err != nil || out.Version != "0.3.0" {
		t.Fatalf("outcome = %+v, %v", out, err)
	}
	f, ok := e.svc.repo.Lookup("0.3.0", "freebsd", "amd64")
	if !ok || e.agents.sent[0].GetSha256() != f.SHA256 {
		t.Fatalf("fetched file not stored or wrong hash sent: %+v", f)
	}
	if got := e.agents.sent[0].GetUrl(); got != "/dl/ovp-agent_0.3.0_freebsd_amd64" {
		t.Errorf("url = %q", got)
	}
}
